package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/sandlayth/uvsh/internal/catalog"
)

const (
	// page is one keyset page of files without a valid hash; up then prepends
	// one ancestor name per step until the parent is the root's top dir, so
	// building the paths costs the page times the tree's depth.
	sqlListUnhashed = `WITH RECURSIVE
		page(id, parent_id, path, size, mtime_ns) AS (
			SELECT e.id, e.parent_id, e.name, e.size, e.mtime_ns FROM entries e
			WHERE e.root_id = :root AND e.id > :after AND e.kind = 'file' AND e.missing_since IS NULL
				AND NOT EXISTS (SELECT 1 FROM hashes h WHERE h.entry_id = e.id AND h.algo = :algo
					AND h.size = e.size AND h.mtime_ns = e.mtime_ns AND (h.full_digest IS NOT NULL OR NOT :full))
			ORDER BY e.id LIMIT :n),
		up(id, parent_id, path, size, mtime_ns) AS (
			SELECT * FROM page
			UNION ALL
			SELECT up.id, p.parent_id, p.name || '/' || up.path, up.size, up.mtime_ns
			FROM up JOIN entries p ON p.id = up.parent_id
			WHERE p.parent_id IS NOT NULL)
		SELECT id, path, size, mtime_ns FROM up WHERE parent_id = :top ORDER BY id`

	sqlTop = `SELECT r.id, e.id FROM roots r JOIN entries e ON e.root_id = r.id AND e.parent_id IS NULL
		WHERE r.path = ?`

	sqlHashOf = `SELECT h.partial_digest, h.full_digest, h.size, h.mtime_ns
		FROM hashes h JOIN entries e ON e.id = h.entry_id
		WHERE h.entry_id = ? AND h.algo = ? AND h.size = e.size AND h.mtime_ns = e.mtime_ns`

	sqlRecordHash = `INSERT INTO hashes (entry_id, algo, partial_digest, full_digest, size, mtime_ns)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (entry_id, algo) DO UPDATE SET partial_digest = excluded.partial_digest,
			full_digest = excluded.full_digest, size = excluded.size, mtime_ns = excluded.mtime_ns`
)

func (c *Catalog) SetPartialSize(ctx context.Context, n int64) error {
	if n < 1 {
		return fmt.Errorf("partial size %d: must be at least 1", n)
	}
	tx, err := c.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var cur int64
	var hashed bool
	if err := tx.QueryRowContext(ctx, `SELECT partial_size, EXISTS (SELECT 1 FROM hashes) FROM settings`).
		Scan(&cur, &hashed); err != nil {
		return err
	}
	switch {
	case n == cur:
		return nil
	case hashed:
		return fmt.Errorf("partial size %d: %w at %d", n, catalog.ErrHashed, cur)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE settings SET partial_size = ?`, n); err != nil {
		return err
	}
	return tx.Commit()
}

func (c *Catalog) ListUnhashed(ctx context.Context, root string, spec catalog.HashSpec, after int64, limit int) ([]catalog.HashJob, error) {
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
	var rootID, topID int64
	if err := tx.QueryRowContext(ctx, sqlTop, root).Scan(&rootID, &topID); errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("root %s: %w", root, catalog.ErrNotFound)
	} else if err != nil {
		return nil, err
	}

	rows, err := tx.QueryContext(ctx, sqlListUnhashed, sql.Named("root", rootID), sql.Named("top", topID),
		sql.Named("after", after), sql.Named("algo", spec.Algo), sql.Named("full", spec.Full), sql.Named("n", limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := make([]catalog.HashJob, 0, limit)
	for rows.Next() {
		var j catalog.HashJob
		var mtime int64
		if err := rows.Scan(&j.ID, &j.Path, &j.Size, &mtime); err != nil {
			return nil, err
		}
		j.ModTime = time.Unix(0, mtime)
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}

func (c *Catalog) RecordHashes(ctx context.Context, hs []catalog.Hash) error {
	tx, err := c.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, sqlRecordHash)
	if err != nil {
		return err
	}
	for _, h := range hs {
		if h.Algo == "" || (len(h.PartialDigest) == 0) == (len(h.FullDigest) == 0) {
			return fmt.Errorf("entry %d: hash needs an algorithm and one digest, partial or full", h.EntryID)
		}
		if _, err := stmt.ExecContext(ctx, h.EntryID, h.Algo, null(h.PartialDigest), null(h.FullDigest), h.Size, h.ModTime.UnixNano()); err != nil {
			return fmt.Errorf("entry %d: %w", h.EntryID, err)
		}
	}
	return tx.Commit()
}

func (c *Catalog) HashOf(ctx context.Context, path, algo string) (catalog.Hash, error) {
	tx, err := c.reader.BeginTx(ctx, nil)
	if err != nil {
		return catalog.Hash{}, err
	}
	defer tx.Rollback()
	n, err := catalog.Resolve(ctx, txLookup{tx}, path)
	if err != nil {
		return catalog.Hash{}, err
	}
	h := catalog.Hash{EntryID: n.ID, Algo: algo}
	var mtime int64
	err = tx.QueryRowContext(ctx, sqlHashOf, n.ID, algo).Scan(&h.PartialDigest, &h.FullDigest, &h.Size, &mtime)
	if errors.Is(err, sql.ErrNoRows) {
		return catalog.Hash{}, fmt.Errorf("%s: %s hash: %w", path, algo, catalog.ErrNotFound)
	} else if err != nil {
		return catalog.Hash{}, err
	}
	h.ModTime = time.Unix(0, mtime)
	return h, nil
}

// null binds an empty digest as NULL.
func null(digest []byte) any {
	if len(digest) == 0 {
		return nil
	}
	return digest
}
