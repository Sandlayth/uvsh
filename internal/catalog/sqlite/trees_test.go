package sqlite

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/uvsh"
)

// A page of a folder is one seek on nodes_children, from the cursor's name,
// with no sort. SQLite seeks on the name alone and checks the id as it reads:
// only the files sharing that one name are read past.
func TestListNodesPlan(t *testing.T) {
	c, err := Open(t.Context(), filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rows, err := c.reader.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+sqlListNodes,
		sql.Named("dir", 1), sql.Named("name", "a"), sql.Named("id", 1), sql.Named("n", 10))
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
	all := strings.Join(plan, "\n")
	if !strings.Contains(all, "SEARCH n USING INDEX nodes_children (parent_id=? AND name>?)") || strings.Contains(all, "TEMP B-TREE") {
		t.Errorf("plan:\n%s", all)
	}
}

// A disk folder is copied a page at a time, each level of it paging on its
// own.
func TestAddToTreePages(t *testing.T) {
	defer func(n int) { addPage = n }(addPage)
	addPage = 2
	ctx := t.Context()
	c, err := Open(ctx, filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	w, err := c.BeginScan(ctx, "/data", catalog.ScanOptions{BatchSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Abort()
	at := time.Unix(0, 0)
	entries := []uvsh.Entry{{Path: ".", Kind: uvsh.Dir, ModTime: at}}
	var want []string
	for i := range 5 {
		entries = append(entries, uvsh.Entry{Path: fmt.Sprintf("%d.txt", i), Kind: uvsh.File, ModTime: at})
		want = append(want, fmt.Sprintf("%d.txt", i))
	}
	entries = append(entries, uvsh.Entry{Path: "d", Kind: uvsh.Dir, ModTime: at})
	for i := range 3 {
		entries = append(entries, uvsh.Entry{Path: fmt.Sprintf("d/%d.txt", i), Kind: uvsh.File, ModTime: at})
		want = append(want, fmt.Sprintf("d/%d.txt", i))
	}
	for _, e := range entries {
		if err := w.Add(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.Finish(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := c.CreateTree(ctx, "Events"); err != nil {
		t.Fatal(err)
	}
	stats, err := c.AddToTree(ctx, "Events", ".", "/data", false)
	if err != nil || stats != (catalog.AddStats{Folders: 2, Files: 8}) {
		t.Fatalf("AddToTree = %+v, %v; want 2 folders and 8 files", stats, err)
	}
	var got []string
	for _, dir := range []string{"data", "data/d"} {
		nodes, err := c.ListTree(ctx, "Events", dir, catalog.TreeCursor{}, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range nodes {
			if n.Kind == uvsh.File {
				got = append(got, strings.TrimPrefix(dir+"/"+n.Path, "data/"))
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("files copied = %q, want %q", got, want)
	}
}
