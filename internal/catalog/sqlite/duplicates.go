package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/uvsh"
)

// sqlDuplicates pages through one digest's run of a content index, in
// entry_id order, then climbs each match up to its root's top dir to build
// its path; %s is the digest match.
const sqlDuplicates = `WITH RECURSIVE
	page(id, parent_id, path, root_id) AS (
		SELECT e.id, e.parent_id, e.name, e.root_id FROM hashes h JOIN entries e ON e.id = h.entry_id
		WHERE h.algo = :algo AND %s AND h.entry_id > :after AND h.entry_id != :self
			AND e.missing_since IS NULL AND h.size = e.size AND h.mtime_ns = e.mtime_ns
			AND (:name IS NULL OR e.name = :name)
		ORDER BY h.entry_id LIMIT :n),
	up(id, parent_id, path, root_id) AS (
		SELECT * FROM page
		UNION ALL
		SELECT up.id, p.parent_id, p.name || '/' || up.path, up.root_id
		FROM up JOIN entries p ON p.id = up.parent_id
		WHERE p.parent_id IS NOT NULL)
	SELECT up.id, r.path, up.path, up.root_id = :root FROM up
		JOIN entries top ON top.id = up.parent_id AND top.parent_id IS NULL
		JOIN roots r ON r.id = up.root_id
	ORDER BY up.id`

var (
	sqlDuplicatesFull    = fmt.Sprintf(sqlDuplicates, `h.full_digest = :digest`)
	sqlDuplicatesPartial = fmt.Sprintf(sqlDuplicates, `h.size = :size AND h.partial_digest = :digest`)
)

func (c *Catalog) FindDuplicates(ctx context.Context, path string, spec catalog.DuplicateSpec, after int64, limit int) ([]catalog.Duplicate, error) {
	if limit < 1 {
		return nil, fmt.Errorf("limit %d: must be at least 1", limit)
	}
	tx, err := c.reader.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	n, err := catalog.Resolve(ctx, txLookup{tx}, path)
	if err != nil {
		return nil, err
	}
	if n.Kind != uvsh.File {
		return nil, fmt.Errorf("%s: %w", path, catalog.ErrNotFile)
	}
	var partial, full []byte
	var rootID int64
	err = tx.QueryRowContext(ctx, sqlHashOf, n.ID, spec.Algo).Scan(&partial, &full, new(int64), new(int64))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%s: %s: %w", path, spec.Algo, catalog.ErrNotHashed)
	}
	if err == nil {
		err = tx.QueryRowContext(ctx, `SELECT root_id FROM entries WHERE id = ?`, n.ID).Scan(&rootID)
	}
	if err != nil {
		return nil, err
	}
	if n.Size == 0 {
		return nil, nil
	}

	query, digest := sqlDuplicatesPartial, partial
	if full != nil {
		query, digest = sqlDuplicatesFull, full
	}
	var name any
	if spec.SameName {
		name = n.Path
	}
	rows, err := tx.QueryContext(ctx, query, sql.Named("algo", spec.Algo), sql.Named("digest", digest),
		sql.Named("size", n.Size), sql.Named("after", after), sql.Named("self", n.ID),
		sql.Named("name", name), sql.Named("root", rootID), sql.Named("n", limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var dups []catalog.Duplicate
	for rows.Next() {
		d := catalog.Duplicate{Same: full != nil}
		var root, rel string
		if err := rows.Scan(&d.ID, &root, &rel, &d.Internal); err != nil {
			return nil, err
		}
		d.Path = filepath.Join(root, filepath.FromSlash(rel))
		dups = append(dups, d)
	}
	return dups, rows.Err()
}
