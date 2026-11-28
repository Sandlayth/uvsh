package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/uvsh"
)

const sqlScans = `SELECT s.id, r.path, s.started_ns, s.finished_ns, s.complete, s.excludes,
		s.dirs_written, s.files_written, s.links_written,
		s.dirs_unchanged, s.files_unchanged, s.links_unchanged, s.missing, s.skipped
	FROM scans s JOIN roots r ON r.id = s.root_id
	WHERE (:root IS NULL OR s.root_id = :root) AND (:before = 0 OR s.id < :before)
	ORDER BY s.id DESC LIMIT :n`

func (c *Catalog) Scans(ctx context.Context, root string, before int64, limit int) ([]catalog.Scan, error) {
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

	rows, err := tx.QueryContext(ctx, sqlScans, sql.Named("root", rootID), sql.Named("before", before), sql.Named("n", limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var scans []catalog.Scan
	for rows.Next() {
		var s catalog.Scan
		var started int64
		var finished sql.NullInt64
		var excludes string
		var counts [8]sql.NullInt64
		dest := []any{&s.ID, &s.Root, &started, &finished, &s.Complete, &excludes}
		for i := range counts {
			dest = append(dest, &counts[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		s.Started = time.Unix(0, started)
		if excludes != "" {
			s.Excludes = strings.Split(excludes, "\n")
		}
		if finished.Valid {
			s.Finished = time.Unix(0, finished.Int64)
			s.Stats = catalog.ScanStats{
				Written:   kinds(counts[0:3]),
				Unchanged: kinds(counts[3:6]),
				Missing:   int(counts[6].Int64),
				Skipped:   int(counts[7].Int64),
			}
		}
		scans = append(scans, s)
	}
	return scans, rows.Err()
}

// kinds maps dir, file and link counts, in that order, leaving zeros out as
// the scan writer does.
func kinds(counts []sql.NullInt64) map[uvsh.Kind]int {
	m := map[uvsh.Kind]int{}
	for i, k := range []uvsh.Kind{uvsh.Dir, uvsh.File, uvsh.Link} {
		if n := counts[i].Int64; n != 0 {
			m[k] = int(n)
		}
	}
	return m
}
