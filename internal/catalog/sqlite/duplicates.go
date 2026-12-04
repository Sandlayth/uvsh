package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"time"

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
	return queryDuplicates(ctx, tx, query, full != nil, sql.Named("algo", spec.Algo), sql.Named("digest", digest),
		sql.Named("size", n.Size), sql.Named("after", after), sql.Named("self", n.ID),
		sql.Named("name", name), sql.Named("root", rootID), sql.Named("n", limit))
}

func (c *Catalog) FindDigest(ctx context.Context, algo string, digest []byte, after int64, limit int) ([]catalog.Found, error) {
	if limit < 1 {
		return nil, fmt.Errorf("limit %d: must be at least 1", limit)
	}
	if algo == "" || len(digest) == 0 {
		return nil, errors.New("no hash algorithm or digest")
	}
	tx, err := c.reader.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// No file to leave out (ids start at 1) or to share a root with.
	dups, err := queryDuplicates(ctx, tx, sqlDuplicatesFull, true, sql.Named("algo", algo), sql.Named("digest", digest),
		sql.Named("after", after), sql.Named("self", 0), sql.Named("name", nil), sql.Named("root", 0), sql.Named("n", limit))
	found := make([]catalog.Found, len(dups))
	for i, d := range dups {
		found[i] = catalog.Found{ID: d.ID, Path: d.Path, Kind: uvsh.File}
	}
	return found, err
}

func (c *Catalog) CountUnconfirmed(ctx context.Context, algo string) (int, error) {
	var n int
	err := c.reader.QueryRowContext(ctx, `SELECT count(*) FROM entries e
		WHERE e.kind = 'file' AND e.missing_since IS NULL AND e.size > 0
			AND NOT EXISTS (SELECT 1 FROM hashes h WHERE h.entry_id = e.id AND h.algo = ?
				AND h.full_digest IS NOT NULL AND h.size = e.size AND h.mtime_ns = e.mtime_ns)`, algo).Scan(&n)
	return n, err
}

// queryDuplicates runs a page of sqlDuplicates.
func queryDuplicates(ctx context.Context, tx *sql.Tx, query string, same bool, args ...any) ([]catalog.Duplicate, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var dups []catalog.Duplicate
	for rows.Next() {
		d := catalog.Duplicate{Same: same}
		var root, rel string
		if err := rows.Scan(&d.ID, &root, &rel, &d.Internal); err != nil {
			return nil, err
		}
		d.Path = filepath.Join(root, filepath.FromSlash(rel))
		dups = append(dups, d)
	}
	return dups, rows.Err()
}

// sqlDupCounts lists the entries the first %s selects, in the order of the
// second, with, per non-empty file and per
// side (its root or the others), its candidates (present files of its size),
// those with the same full digest, and those a digest rules out. Counting
// reads each file's size group once.
const sqlDupCounts = `WITH
	page AS (
		SELECT e.id, e.root_id, e.name, e.kind, e.size, e.mtime_ns, e.target,
			h.partial_digest AS partial, h.full_digest AS full
		FROM entries e LEFT JOIN hashes h ON h.entry_id = e.id AND h.algo = :algo
			AND h.size = e.size AND h.mtime_ns = e.mtime_ns
		WHERE %s),
	counts AS (
		SELECT p.id, c.root_id = p.root_id AS internal, count(*) AS candidates,
			count(CASE WHEN ch.full_digest = p.full THEN 1 END) AS same,
			count(CASE WHEN p.full IS NOT NULL AND ch.full_digest != p.full THEN 1
				WHEN p.full IS NULL AND ch.partial_digest != p.partial THEN 1 END) AS ruled_out
		FROM page p -- CROSS JOIN keeps the page as the outer loop
		CROSS JOIN entries c ON c.kind = 'file' AND c.missing_since IS NULL AND c.size = p.size AND c.id != p.id
		LEFT JOIN hashes ch ON ch.entry_id = c.id AND ch.algo = :algo
			AND ch.size = c.size AND ch.mtime_ns = c.mtime_ns
		WHERE p.kind = 'file' AND p.size > 0 AND (NOT :same_name OR c.name = p.name)
		GROUP BY p.id, internal)
	SELECT p.id, p.name, p.kind, coalesce(p.size, 0), p.mtime_ns, coalesce(p.target, ''),
		p.kind = 'file' AND p.size > 0,
		coalesce(i.candidates, 0), coalesce(i.same, 0), coalesce(i.ruled_out, 0),
		coalesce(x.candidates, 0), coalesce(x.same, 0), coalesce(x.ruled_out, 0)
	FROM page p
		LEFT JOIN counts i ON i.id = p.id AND i.internal
		LEFT JOIN counts x ON x.id = p.id AND NOT x.internal
	ORDER BY %s`

var (
	sqlListDups = fmt.Sprintf(sqlDupCounts,
		`e.parent_id = :dir AND e.name > :after AND e.missing_since IS NULL ORDER BY e.name LIMIT :n`, `p.name`)
	sqlStatDups    = fmt.Sprintf(sqlDupCounts, `e.id = :id`, `p.name`)
	sqlListMissing = fmt.Sprintf(sqlDupCounts, `e.root_id = :root AND e.missing_since = :scan
		AND e.kind = 'file' AND e.size > 0 AND e.id > :after ORDER BY e.id LIMIT :n`, `p.id`)
)

func (c *Catalog) ListDups(ctx context.Context, path string, spec catalog.DuplicateSpec, after string, limit int) ([]catalog.DupEntry, error) {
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
	dir, err := catalog.Resolve(ctx, txLookup{tx}, path)
	if err != nil {
		return nil, err
	}
	if dir.Kind != uvsh.Dir {
		return nil, fmt.Errorf("%s: %w", path, catalog.ErrNotDir)
	}
	rows, err := tx.QueryContext(ctx, sqlListDups, sql.Named("algo", spec.Algo), sql.Named("same_name", spec.SameName),
		sql.Named("dir", dir.ID), sql.Named("after", after), sql.Named("n", limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := make([]catalog.DupEntry, 0, limit)
	for rows.Next() {
		e, err := scanDupEntry(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func (c *Catalog) StatDups(ctx context.Context, path string, spec catalog.DuplicateSpec) (catalog.DupEntry, error) {
	if spec.Algo == "" {
		return catalog.DupEntry{}, errors.New("no hash algorithm")
	}
	tx, err := c.reader.BeginTx(ctx, nil)
	if err != nil {
		return catalog.DupEntry{}, err
	}
	defer tx.Rollback()
	n, err := catalog.Resolve(ctx, txLookup{tx}, path)
	if err != nil {
		return catalog.DupEntry{}, err
	}
	return scanDupEntry(tx.QueryRowContext(ctx, sqlStatDups, sql.Named("algo", spec.Algo),
		sql.Named("same_name", spec.SameName), sql.Named("id", n.ID)))
}

// scanDupEntry reads a row of sqlDupCounts from a *sql.Row or *sql.Rows.
func scanDupEntry(r interface{ Scan(...any) error }) (catalog.DupEntry, error) {
	_, e, err := scanDupRow(r)
	return e, err
}

func scanDupRow(r interface{ Scan(...any) error }) (int64, catalog.DupEntry, error) {
	var e catalog.DupEntry
	var id, mtime int64
	var in, ex [3]int // candidates, same, ruled out
	if err := r.Scan(&id, &e.Path, &e.Kind, &e.Size, &mtime, &e.Target, &e.Counted,
		&in[0], &in[1], &in[2], &ex[0], &ex[1], &ex[2]); err != nil {
		return 0, catalog.DupEntry{}, err
	}
	e.ModTime = time.Unix(0, mtime)
	e.Internal = catalog.Range{Min: in[1], Max: in[0] - in[2]}
	e.External = catalog.Range{Min: ex[1], Max: ex[0] - ex[2]}
	return id, e, nil
}
