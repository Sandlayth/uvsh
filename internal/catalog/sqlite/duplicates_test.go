package sqlite

import (
	"database/sql"
	"strings"
	"testing"
)

// Finding duplicates must seek its content index and read it in order: a
// scan of hashes, or a sort of every match, would grow with the catalog.

func TestFindDuplicatesUsesIndex(t *testing.T) {
	c, _ := openTest(t)
	for _, tt := range []struct{ query, index string }{
		{sqlDuplicatesFull, "hashes_full"},
		{sqlDuplicatesPartial, "hashes_partial"},
	} {
		rows, err := c.reader.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+tt.query,
			sql.Named("algo", "sha1"), sql.Named("digest", []byte{1}), sql.Named("size", 1),
			sql.Named("after", 0), sql.Named("self", 1), sql.Named("name", nil),
			sql.Named("root", 1), sql.Named("n", 10))
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		rows.Close()
		// The seek covers the keyset bound; the one sort left is the final
		// page's.
		all := strings.Join(plan, "\n")
		seek := "SEARCH h USING INDEX " + tt.index + " ("
		if !strings.Contains(all, seek) || !strings.Contains(all, "entry_id>?)") || strings.Count(all, "TEMP B-TREE") != 1 {
			t.Errorf("%s plan:\n%s", tt.index, all)
		}
	}
}

// Counting duplicates must read each file's size group from entries_size,
// not scan the catalog.

func TestListDupsUsesIndex(t *testing.T) {
	c, _ := openTest(t)
	for _, tt := range []struct {
		query string
		args  []any
		page  string
	}{
		{sqlListDups, []any{sql.Named("dir", 1), sql.Named("after", "")}, "SEARCH e USING INDEX sqlite_autoindex_entries_1 (parent_id=? AND name>?)"},
		{sqlListMissing, []any{sql.Named("root", 1), sql.Named("scan", 1), sql.Named("after", 0)}, "SEARCH e USING INDEX entries_missing (root_id=? AND missing_since=? AND rowid>?)"},
	} {
		args := append(tt.args, sql.Named("algo", "sha1"), sql.Named("same_name", false), sql.Named("n", 10))
		rows, err := c.reader.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+tt.query, args...)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		rows.Close()
		// The page is one seek, then each of its files seeks its own size
		// group.
		all := strings.Join(plan, "\n")
		if !strings.Contains(all, tt.page) || !strings.Contains(all, "SCAN p\nSEARCH c USING INDEX entries_size (size=?)") {
			t.Errorf("plan:\n%s", all)
		}
	}
}
