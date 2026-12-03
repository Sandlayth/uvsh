package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/sandlayth/uvsh/internal/catalog"
)

const (
	// sqlPathOf climbs from an entry, missing or not, to its root's top dir.
	sqlPathOf = `WITH RECURSIVE up(parent_id, path) AS (
		SELECT parent_id, name FROM entries WHERE id = ?
		UNION ALL
		SELECT p.parent_id, p.name || '/' || up.path FROM up JOIN entries p ON p.id = up.parent_id
		WHERE p.parent_id IS NOT NULL)
	SELECT r.path, up.path FROM up
		JOIN entries top ON top.id = up.parent_id AND top.parent_id IS NULL
		JOIN roots r ON r.id = top.root_id`

	// sqlHolder finds a present file with a given content, preferring one
	// that appeared in :scan; %s is the digest match.
	sqlHolder = `SELECT c.id, c.seen_since = :scan FROM hashes h JOIN entries c ON c.id = h.entry_id
		WHERE h.algo = :algo AND %s AND c.missing_since IS NULL
			AND h.size = c.size AND h.mtime_ns = c.mtime_ns AND (:name IS NULL OR c.name = :name)
		ORDER BY c.seen_since = :scan DESC, c.id LIMIT 1`
)

var (
	sqlHolderFull    = fmt.Sprintf(sqlHolder, `h.full_digest = :digest`)
	sqlHolderPartial = fmt.Sprintf(sqlHolder, `h.size = :size AND h.partial_digest = :digest`)
)

func (c *Catalog) ListMissing(ctx context.Context, root string, scan int64, spec catalog.DuplicateSpec, after int64, limit int) ([]catalog.Missing, error) {
	if limit < 1 {
		return nil, fmt.Errorf("limit %d: must be at least 1", limit)
	}
	if spec.Algo == "" {
		return nil, errors.New("no hash algorithm")
	}
	tx, err := c.reader.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var rootID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM roots WHERE path = ?`, root).Scan(&rootID); errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("root %s: %w", root, catalog.ErrNotFound)
	} else if err != nil {
		return nil, err
	}
	var complete bool
	err = tx.QueryRowContext(ctx, `SELECT complete FROM scans WHERE id = ? AND root_id = ?`, scan, rootID).Scan(&complete)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, fmt.Errorf("scan %d of %s: %w", scan, root, catalog.ErrNotFound)
	case err != nil:
		return nil, err
	case !complete:
		return nil, fmt.Errorf("scan %d of %s is incomplete: it marked nothing missing", scan, root)
	}

	// Read the page before querying further for each of its files.
	type row struct {
		id int64
		e  catalog.DupEntry
	}
	rows, err := tx.QueryContext(ctx, sqlListMissing, sql.Named("algo", spec.Algo), sql.Named("same_name", spec.SameName),
		sql.Named("root", rootID), sql.Named("scan", scan), sql.Named("after", after), sql.Named("n", limit))
	if err != nil {
		return nil, err
	}
	var page []row
	for rows.Next() {
		id, e, err := scanDupRow(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		page = append(page, row{id, e})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	missing := make([]catalog.Missing, 0, len(page))
	for _, r := range page {
		m, err := missingFile(ctx, tx, r.id, r.e, scan, spec)
		if err != nil {
			return nil, err
		}
		missing = append(missing, m)
	}
	return missing, nil
}

// missingFile says where the content of the missing file id, counted as e, is now.
func missingFile(ctx context.Context, tx *sql.Tx, id int64, e catalog.DupEntry, scan int64, spec catalog.DuplicateSpec) (catalog.Missing, error) {
	m := catalog.Missing{ID: id, Size: e.Size, ModTime: e.ModTime, Since: scan, Status: catalog.Unknown}
	var err error
	if m.Path, err = pathOf(ctx, tx, id); err != nil {
		return m, err
	}
	var partial, full []byte
	err = tx.QueryRowContext(ctx, sqlHashOf, id, spec.Algo).Scan(&partial, &full, new(int64), new(int64))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return m, err
	}
	var query string
	var digest []byte
	switch {
	case e.Internal.Min+e.External.Min > 0:
		query, digest, m.Same = sqlHolderFull, full, true
	case e.Internal.Max+e.External.Max == 0:
		m.Status = catalog.Gone
		return m, nil
	case partial != nil:
		query, digest = sqlHolderPartial, partial
	default:
		return m, nil
	}
	var name any
	if spec.SameName {
		name = e.Path
	}
	var holder int64
	var appeared bool
	err = tx.QueryRowContext(ctx, query, sql.Named("algo", spec.Algo), sql.Named("digest", digest),
		sql.Named("size", e.Size), sql.Named("scan", scan), sql.Named("name", name)).Scan(&holder, &appeared)
	if errors.Is(err, sql.ErrNoRows) {
		m.Same = false
		return m, nil
	}
	if err != nil {
		return m, err
	}
	m.Status = catalog.Copied
	if appeared {
		m.Status = catalog.Moved
	}
	m.Where, err = pathOf(ctx, tx, holder)
	return m, err
}

func pathOf(ctx context.Context, tx *sql.Tx, id int64) (string, error) {
	var root, rel string
	if err := tx.QueryRowContext(ctx, sqlPathOf, id).Scan(&root, &rel); err != nil {
		return "", fmt.Errorf("path of entry %d: %w", id, err)
	}
	return filepath.Join(root, filepath.FromSlash(rel)), nil
}
