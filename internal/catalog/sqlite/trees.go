package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/uvsh"
)

func (c *Catalog) CreateTree(ctx context.Context, name string) error {
	if err := catalog.CheckTreeName(name); err != nil {
		return err
	}
	tx, err := c.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM trees WHERE name = ?)`, name).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("tree %s: %w", name, catalog.ErrExists)
	}
	now := time.Now().UnixNano()
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO trees (name, created_ns) VALUES (?, ?) RETURNING id`, name, now).Scan(&id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO nodes (tree_id, name, added_ns) VALUES (?, '', ?)`, id, now); err != nil {
		return err
	}
	return tx.Commit()
}

func (c *Catalog) DeleteTree(ctx context.Context, name string, force bool) error {
	tx, err := c.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	var empty bool
	err = tx.QueryRowContext(ctx, `SELECT t.id, NOT EXISTS (SELECT 1 FROM nodes c WHERE c.parent_id = top.id)
		FROM trees t JOIN nodes top ON top.tree_id = t.id AND top.parent_id IS NULL
		WHERE t.name = ?`, name).Scan(&id, &empty)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("tree %s: %w", name, catalog.ErrNotFound)
	} else if err != nil {
		return err
	}
	if !empty && !force {
		return fmt.Errorf("tree %s: %w", name, catalog.ErrNotEmpty)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM trees WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (c *Catalog) Trees(ctx context.Context) ([]catalog.Tree, error) {
	rows, err := c.reader.QueryContext(ctx, `SELECT name, created_ns FROM trees ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var trees []catalog.Tree
	for rows.Next() {
		var t catalog.Tree
		var created int64
		if err := rows.Scan(&t.Name, &created); err != nil {
			return nil, err
		}
		t.Created = time.Unix(0, created)
		trees = append(trees, t)
	}
	return trees, rows.Err()
}

func (c *Catalog) MakeDir(ctx context.Context, tree, p string, parents bool) error {
	names, err := catalog.SplitTreePath(p)
	if err != nil {
		return err
	}
	tx, err := c.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id, err := treeTop(ctx, tx, tree)
	if err != nil {
		return err
	}
	if len(names) == 0 && !parents {
		return fmt.Errorf("%s:/: %w", tree, catalog.ErrExists)
	}

	now := time.Now().UnixNano()
	for i, name := range names {
		last := i == len(names)-1
		at := fmt.Sprintf("%s:/%s", tree, strings.Join(names[:i+1], "/"))
		child, ok, err := folderChild(ctx, tx, id, name)
		switch {
		case err != nil:
			return err
		case ok && last && !parents:
			return fmt.Errorf("%s: %w", at, catalog.ErrExists)
		case ok:
			id = child
		case !last && !parents:
			return fmt.Errorf("%s: %w", at, catalog.ErrNotFound)
		default:
			if id, err = makeFolder(ctx, tx, id, name, now); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (c *Catalog) AddToTree(ctx context.Context, tree, dir, path string, merge bool) (catalog.AddStats, error) {
	names, err := catalog.SplitTreePath(dir)
	if err != nil {
		return catalog.AddStats{}, err
	}
	tx, err := c.writer.BeginTx(ctx, nil)
	if err != nil {
		return catalog.AddStats{}, err
	}
	defer tx.Rollback()
	id, err := folderAt(ctx, tx, tree, names)
	if err != nil {
		return catalog.AddStats{}, err
	}
	n, err := catalog.Resolve(ctx, txLookup{tx}, path)
	if err != nil {
		return catalog.AddStats{}, err
	}
	a := adder{ctx: ctx, tx: tx, merge: merge, now: time.Now().UnixNano()}
	at := fmt.Sprintf("%s:/%s", tree, joinTree(dir, n.Path))
	switch {
	case n.Kind == uvsh.Link:
		return catalog.AddStats{}, fmt.Errorf("%s: %w", path, catalog.ErrIsLink)
	case strings.Contains(n.Path, "/"):
		return catalog.AddStats{}, fmt.Errorf("%s: %w", path, catalog.ErrInvalidName) // the root "/"
	case n.Kind == uvsh.File:
		err = a.file(id, n, at)
	default:
		err = a.dir(id, n, at)
	}
	if err != nil {
		return catalog.AddStats{}, err
	}
	return a.stats, tx.Commit()
}

// addPage is how many entries of a disk folder AddToTree reads at a time:
// it holds one page per level of the folder. Tests make it small.
var addPage = 1000

// adder copies entries into a tree, in one transaction.
type adder struct {
	ctx   context.Context
	tx    *sql.Tx
	merge bool
	now   int64
	stats catalog.AddStats
}

func (a *adder) file(parent int64, n catalog.Node, at string) error {
	res, err := a.tx.ExecContext(a.ctx, `INSERT INTO nodes (tree_id, parent_id, name, entry_id, added_ns)
		SELECT tree_id, id, ?, ?, ? FROM nodes WHERE id = ? ON CONFLICT DO NOTHING`, n.Path, n.ID, a.now, parent)
	if err != nil {
		return err
	}
	added, err := res.RowsAffected()
	switch {
	case err != nil:
		return err
	case added == 1:
		a.stats.Files++
	case !a.merge:
		return fmt.Errorf("%s: %w", at, catalog.ErrExists)
	default:
		a.stats.Skipped++
	}
	return nil
}

func (a *adder) dir(parent int64, n catalog.Node, at string) error {
	id, ok, err := folderChild(a.ctx, a.tx, parent, n.Path)
	switch {
	case err != nil:
		return err
	case ok && !a.merge:
		return fmt.Errorf("%s: %w", at, catalog.ErrExists)
	case !ok:
		if id, err = makeFolder(a.ctx, a.tx, parent, n.Path, a.now); err != nil {
			return err
		}
		a.stats.Folders++
	}
	for after := ""; ; {
		page, err := a.list(n.ID, after)
		if err != nil {
			return err
		}
		for _, child := range page {
			switch child.Kind {
			case uvsh.File:
				err = a.file(id, child, at+"/"+child.Path)
			case uvsh.Dir:
				err = a.dir(id, child, at+"/"+child.Path)
			default:
				a.stats.Links++
			}
			if err != nil {
				return err
			}
		}
		if len(page) < addPage {
			return nil
		}
		after = page[len(page)-1].Path
	}
}

// list reads a page of the present entries of the dir with id dir.
func (a *adder) list(dir int64, after string) ([]catalog.Node, error) {
	rows, err := a.tx.QueryContext(a.ctx, sqlList, sql.Named("dir", dir), sql.Named("name", after), sql.Named("n", addPage))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var page []catalog.Node
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		page = append(page, n)
	}
	return page, rows.Err()
}

const nodeCols = `n.id, n.name, coalesce(n.entry_id, 0), coalesce(e.kind, 'dir'), coalesce(e.size, 0),
	coalesce(e.mtime_ns, n.added_ns), coalesce(e.target, ''), e.missing_since IS NOT NULL`

// sqlListNodes lists a folder like sqlList a dir, after a (name, id) cursor
// since names repeat. Missing files are listed: a node stays until removed.
const sqlListNodes = `SELECT ` + nodeCols + ` FROM nodes n LEFT JOIN entries e ON e.id = n.entry_id
	WHERE n.parent_id = :dir AND (n.name, n.id) > (:name, :id) ORDER BY n.name, n.id LIMIT :n`

func (c *Catalog) StatTree(ctx context.Context, tree, p string) ([]catalog.TreeEntry, error) {
	names, err := catalog.SplitTreePath(p)
	if err != nil {
		return nil, err
	}
	tx, err := c.reader.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if len(names) == 0 {
		top, err := scanTreeNode(tx.QueryRowContext(ctx, `SELECT `+nodeCols+` FROM trees t
			JOIN nodes n ON n.tree_id = t.id AND n.parent_id IS NULL
			LEFT JOIN entries e ON e.id = n.entry_id
			WHERE t.name = ?`, tree))
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("tree %s: %w", tree, catalog.ErrNotFound)
		}
		top.Path = "."
		return []catalog.TreeEntry{top.TreeEntry}, err
	}
	parent, err := folderAt(ctx, tx, tree, names[:len(names)-1])
	if err != nil {
		return nil, err
	}
	// The folder first, if there is one: it alone is what p names.
	found, err := treeNodes(ctx, tx, `SELECT `+nodeCols+` FROM nodes n LEFT JOIN entries e ON e.id = n.entry_id
		WHERE n.parent_id = ? AND n.name = ? ORDER BY n.entry_id IS NOT NULL, n.id`, parent, names[len(names)-1])
	switch {
	case err != nil:
		return nil, err
	case len(found) == 0:
		return nil, fmt.Errorf("%s:/%s: %w", tree, p, catalog.ErrNotFound)
	case found[0].Kind == uvsh.Dir:
		return found[:1], nil
	}
	return found, nil
}

func (c *Catalog) ListTree(ctx context.Context, tree, p string, after catalog.TreeCursor, limit int) ([]catalog.TreeEntry, error) {
	if limit < 1 {
		return nil, fmt.Errorf("limit %d: must be at least 1", limit)
	}
	names, err := catalog.SplitTreePath(p)
	if err != nil {
		return nil, err
	}
	tx, err := c.reader.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	dir, err := folderAt(ctx, tx, tree, names)
	if err != nil {
		return nil, err
	}
	return treeNodes(ctx, tx, sqlListNodes, sql.Named("dir", dir), sql.Named("name", after.Name),
		sql.Named("id", after.ID), sql.Named("n", limit))
}

// treeNode is a TreeEntry and the id of the entry it shows: 0 for a folder.
type treeNode struct {
	catalog.TreeEntry
	entry int64
}

func scanTreeNode(r interface{ Scan(...any) error }) (treeNode, error) {
	var n treeNode
	var mtime int64
	if err := r.Scan(&n.ID, &n.Path, &n.entry, &n.Kind, &n.Size, &mtime, &n.Target, &n.Missing); err != nil {
		return treeNode{}, err
	}
	n.ModTime = time.Unix(0, mtime)
	return n, nil
}

// treeNodes runs query, which selects nodeCols, and gives each file its
// disk path.
func treeNodes(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]catalog.TreeEntry, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.TreeEntry
	var entries []int64
	for rows.Next() {
		n, err := scanTreeNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n.TreeEntry)
		entries = append(entries, n.entry)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close() // done with it before the lookups below
	for i, id := range entries {
		if id != 0 {
			if out[i].Source, err = entryPath(ctx, tx, id); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// entryPath climbs from an entry to its root's top dir to build its absolute
// path. The top dir has no name, so the climb ends on a leading "/".
func entryPath(ctx context.Context, tx *sql.Tx, id int64) (string, error) {
	var root, rel string
	err := tx.QueryRowContext(ctx, `WITH RECURSIVE up(parent_id, path, root_id) AS (
			SELECT parent_id, name, root_id FROM entries WHERE id = ?
			UNION ALL
			SELECT p.parent_id, p.name || '/' || up.path, up.root_id FROM up JOIN entries p ON p.id = up.parent_id)
		SELECT r.path, up.path FROM up JOIN roots r ON r.id = up.root_id WHERE up.parent_id IS NULL`, id).Scan(&root, &rel)
	return filepath.Join(root, filepath.FromSlash(rel)), err
}

// treeTop returns the id of tree's top folder.
func treeTop(ctx context.Context, tx *sql.Tx, tree string) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT n.id FROM trees t JOIN nodes n ON n.tree_id = t.id
		WHERE t.name = ? AND n.parent_id IS NULL`, tree).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("tree %s: %w", tree, catalog.ErrNotFound)
	}
	return id, err
}

// folderChild looks up the folder named name in the folder parent.
func folderChild(ctx context.Context, tx *sql.Tx, parent int64, name string) (id int64, ok bool, err error) {
	err = tx.QueryRowContext(ctx, `SELECT id FROM nodes WHERE parent_id = ? AND name = ? AND entry_id IS NULL`,
		parent, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

// folderAt returns the id of the folder at names in tree. Where there is no
// folder, a file of that name makes it ErrNotDir rather than ErrNotFound.
func folderAt(ctx context.Context, tx *sql.Tx, tree string, names []string) (int64, error) {
	id, err := treeTop(ctx, tx, tree)
	if err != nil {
		return 0, err
	}
	for i, name := range names {
		child, ok, err := folderChild(ctx, tx, id, name)
		if err != nil {
			return 0, err
		}
		if ok {
			id = child
			continue
		}
		var file bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM nodes WHERE parent_id = ? AND name = ?)`,
			id, name).Scan(&file); err != nil {
			return 0, err
		}
		at := fmt.Sprintf("%s:/%s", tree, strings.Join(names[:i+1], "/"))
		if file {
			return 0, fmt.Errorf("%s: %w", at, catalog.ErrNotDir)
		}
		return 0, fmt.Errorf("%s: %w", at, catalog.ErrNotFound)
	}
	return id, nil
}

// makeFolder makes the folder name in the folder parent and returns its id.
func makeFolder(ctx context.Context, tx *sql.Tx, parent int64, name string, now int64) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `INSERT INTO nodes (tree_id, parent_id, name, added_ns)
		SELECT tree_id, id, ?, ? FROM nodes WHERE id = ? RETURNING id`, name, now, parent).Scan(&id)
	return id, err
}

// joinTree joins name to dir, a path as SplitTreePath takes it.
func joinTree(dir, name string) string {
	if dir == "." {
		return name
	}
	return dir + "/" + name
}
