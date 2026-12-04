package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"path"
	"path/filepath"

	"github.com/sandlayth/uvsh/internal/catalog"
	sqlite "modernc.org/sqlite"
)

// path_match(pattern, name) is path.Match in SQL, so names match exactly as
// scan excludes do. A bad pattern matches nothing: FindName rejects it first.
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("path_match", 2, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		pattern, _ := args[0].(string)
		name, _ := args[1].(string)
		ok, _ := path.Match(pattern, name)
		return ok, nil
	})
}

// sqlFindName walks entries in id order, keeping those whose name matches,
// then climbs each up to its root's top dir to build its path. Roots' top
// dirs have no name and are left out.
const sqlFindName = `WITH RECURSIVE
	page(id, parent_id, path, root_id, kind) AS (
		SELECT id, parent_id, name, root_id, kind FROM entries
		WHERE id > :after AND parent_id IS NOT NULL AND missing_since IS NULL AND path_match(:pattern, name)
		ORDER BY id LIMIT :n),
	up(id, parent_id, path, root_id, kind) AS (
		SELECT * FROM page
		UNION ALL
		SELECT up.id, p.parent_id, p.name || '/' || up.path, up.root_id, up.kind
		FROM up JOIN entries p ON p.id = up.parent_id
		WHERE p.parent_id IS NOT NULL)
	SELECT up.id, r.path, up.path, up.kind FROM up
		JOIN entries top ON top.id = up.parent_id AND top.parent_id IS NULL
		JOIN roots r ON r.id = up.root_id
	ORDER BY up.id`

func (c *Catalog) FindName(ctx context.Context, pattern string, after int64, limit int) ([]catalog.Found, error) {
	if limit < 1 {
		return nil, fmt.Errorf("limit %d: must be at least 1", limit)
	}
	if _, err := path.Match(pattern, ""); err != nil {
		return nil, fmt.Errorf("name pattern %q: %w", pattern, err)
	}
	rows, err := c.reader.QueryContext(ctx, sqlFindName, sql.Named("pattern", pattern), sql.Named("after", after), sql.Named("n", limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []catalog.Found
	for rows.Next() {
		var f catalog.Found
		var root, rel string
		if err := rows.Scan(&f.ID, &root, &rel, &f.Kind); err != nil {
			return nil, err
		}
		f.Path = filepath.Join(root, filepath.FromSlash(rel))
		found = append(found, f)
	}
	return found, rows.Err()
}
