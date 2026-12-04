package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/sandlayth/uvsh/internal/catalog"
)

const sqlHashRuns = `SELECT h.id, r.path, h.dir, h.algo, h.full, h.workers, h.started_ns, h.finished_ns,
		h.complete, h.hashed, h.changed, h.failed, h.bytes
	FROM hash_runs h JOIN roots r ON r.id = h.root_id
	WHERE (:root IS NULL OR h.root_id = :root) AND (:before = 0 OR h.id < :before)
	ORDER BY h.id DESC LIMIT :n`

func (c *Catalog) BeginHashRun(ctx context.Context, root string, opts catalog.HashRunOptions) (int64, error) {
	if opts.Dir == "" || opts.Algo == "" || opts.Workers < 1 {
		return 0, fmt.Errorf("hash run %+v: needs a dir, an algorithm and at least 1 worker", opts)
	}
	var id int64
	err := c.writer.QueryRowContext(ctx, `INSERT INTO hash_runs (root_id, dir, algo, full, workers, started_ns)
		SELECT id, ?, ?, ?, ?, ? FROM roots WHERE path = ? RETURNING id`,
		opts.Dir, opts.Algo, opts.Full, opts.Workers, time.Now().UnixNano(), root).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("root %s: %w", root, catalog.ErrNotFound)
	}
	return id, err
}

func (c *Catalog) FinishHashRun(ctx context.Context, id int64, complete bool, stats catalog.HashStats) error {
	res, err := c.writer.ExecContext(ctx, `UPDATE hash_runs SET finished_ns = ?, complete = ?,
		hashed = ?, changed = ?, failed = ?, bytes = ? WHERE id = ? AND finished_ns IS NULL`,
		time.Now().UnixNano(), complete, stats.Hashed, stats.Changed, stats.Failed, stats.Bytes, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return fmt.Errorf("unfinished hash run %d: %w", id, catalog.ErrNotFound)
	}
	return nil
}

func (c *Catalog) HashRuns(ctx context.Context, root string, before int64, limit int) ([]catalog.HashRun, error) {
	if limit < 1 {
		return nil, fmt.Errorf("limit %d: must be at least 1", limit)
	}
	tx, err := c.reader.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var rootID sql.NullInt64
	if root != "" {
		err := tx.QueryRowContext(ctx, `SELECT id FROM roots WHERE path = ?`, root).Scan(&rootID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("root %s: %w", root, catalog.ErrNotFound)
		}
		if err != nil {
			return nil, err
		}
	}

	rows, err := tx.QueryContext(ctx, sqlHashRuns, sql.Named("root", rootID), sql.Named("before", before), sql.Named("n", limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []catalog.HashRun
	for rows.Next() {
		var h catalog.HashRun
		var started int64
		var finished, hashed, changed, failed, bytes sql.NullInt64
		if err := rows.Scan(&h.ID, &h.Root, &h.Options.Dir, &h.Options.Algo, &h.Options.Full, &h.Options.Workers,
			&started, &finished, &h.Complete, &hashed, &changed, &failed, &bytes); err != nil {
			return nil, err
		}
		h.Started = time.Unix(0, started)
		if finished.Valid {
			h.Finished = time.Unix(0, finished.Int64)
			h.Stats = catalog.HashStats{Hashed: int(hashed.Int64), Changed: int(changed.Int64),
				Failed: int(failed.Int64), Bytes: bytes.Int64}
		}
		runs = append(runs, h)
	}
	return runs, rows.Err()
}
