package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sandlayth/uvsh/internal/catalog"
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
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT n.id FROM trees t JOIN nodes n ON n.tree_id = t.id
		WHERE t.name = ? AND n.parent_id IS NULL`, tree).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("tree %s: %w", tree, catalog.ErrNotFound)
	} else if err != nil {
		return err
	}
	if len(names) == 0 && !parents {
		return fmt.Errorf("%s:/: %w", tree, catalog.ErrExists)
	}

	// One lookup per level, on the (parent_id, name) index. A lookup that
	// finds nothing leaves id at the parent, where the folder goes.
	now := time.Now().UnixNano()
	for i, name := range names {
		last := i == len(names)-1
		err := tx.QueryRowContext(ctx, `SELECT id FROM nodes WHERE parent_id = ? AND name = ?`, id, name).Scan(&id)
		switch {
		case err == nil && last && !parents:
			return fmt.Errorf("%s:/%s: %w", tree, p, catalog.ErrExists)
		case err == nil:
			continue
		case !errors.Is(err, sql.ErrNoRows):
			return err
		case !last && !parents:
			return fmt.Errorf("%s:/%s: %w", tree, strings.Join(names[:i+1], "/"), catalog.ErrNotFound)
		}
		if err := tx.QueryRowContext(ctx, `INSERT INTO nodes (tree_id, parent_id, name, added_ns)
			SELECT tree_id, id, ?, ? FROM nodes WHERE id = ? RETURNING id`, name, now, id).Scan(&id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
