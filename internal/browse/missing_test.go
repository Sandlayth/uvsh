package browse

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/index"
)

func TestLastCompleteScan(t *testing.T) {
	root, c := disk(t), open(t)
	if _, err := index.Record(t.Context(), c, root, index.Options{BatchSize: 1000}); err != nil {
		t.Fatal(err)
	}
	complete, err := LastCompleteScan(t.Context(), c, root, 1)
	must(t, err)

	// Newer scans that never finished, or stopped early, are passed over.
	w, err := c.BeginScan(t.Context(), root, catalog.ScanOptions{BatchSize: 1})
	must(t, err)
	w.Abort()
	w, err = c.BeginScan(t.Context(), root, catalog.ScanOptions{BatchSize: 1})
	must(t, err)
	_, err = w.Finish(t.Context(), false)
	must(t, err)
	if got, err := LastCompleteScan(t.Context(), c, root, 1); err != nil || got != complete {
		t.Errorf("LastCompleteScan = %d, %v; want %d", got, err, complete)
	}

	if _, err := LastCompleteScan(t.Context(), c, t.TempDir(), 1); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("unknown root: error = %v, want ErrNotFound", err)
	}
}

func TestMissingBelow(t *testing.T) {
	root, c := disk(t), open(t)
	must(t, os.MkdirAll(filepath.Join(root, "a/bc"), 0o755))
	must(t, os.WriteFile(filepath.Join(root, "a/bc/f.txt"), []byte("bc"), 0o644))
	_, err := index.Record(t.Context(), c, root, index.Options{BatchSize: 1000})
	must(t, err)
	must(t, os.RemoveAll(filepath.Join(root, "a/b")))
	must(t, os.RemoveAll(filepath.Join(root, "a/bc")))
	_, err = index.Record(t.Context(), c, root, index.Options{BatchSize: 1000})
	must(t, err)

	for _, tt := range []struct {
		path string
		want []string
	}{
		{root, []string{"a/b/c/deep.txt", "a/b/x.txt", "a/bc/f.txt"}},
		{filepath.Join(root, "a/b"), []string{"a/b/c/deep.txt", "a/b/x.txt"}}, // not a/bc
		{filepath.Join(root, "a/b/c"), []string{"a/b/c/deep.txt"}},            // a missing dir
		{filepath.Join(root, "a/b/x.txt"), []string{"a/b/x.txt"}},
		{filepath.Join(root, "a/z"), nil},
	} {
		var got []string
		for m, err := range MissingBelow(t.Context(), c, tt.path, 0, catalog.DuplicateSpec{Algo: "sha1"}, 1) {
			must(t, err)
			rel, err := filepath.Rel(root, m.Path)
			must(t, err)
			got = append(got, filepath.ToSlash(rel))
		}
		slices.Sort(got)
		if !slices.Equal(got, tt.want) {
			t.Errorf("MissingBelow(%s) = %q, want %q", tt.path, got, tt.want)
		}
	}
	// Since the scan that deleted them, and since a later one.
	deleting, err := LastCompleteScan(t.Context(), c, root, 1)
	must(t, err)
	_, err = index.Record(t.Context(), c, root, index.Options{BatchSize: 1000})
	must(t, err)
	w, err := c.BeginScan(t.Context(), root, catalog.ScanOptions{BatchSize: 1}) // never finished: skipped
	must(t, err)
	w.Abort()
	for since, want := range map[int64]int{deleting: 3, deleting + 1: 0} {
		n := 0
		for _, err := range MissingBelow(t.Context(), c, root, since, catalog.DuplicateSpec{Algo: "sha1"}, 1) {
			must(t, err)
			n++
		}
		if n != want {
			t.Errorf("since scan %d: %d files, want %d", since, n, want)
		}
	}

	var last error
	for _, err := range MissingBelow(t.Context(), c, t.TempDir(), 0, catalog.DuplicateSpec{Algo: "sha1"}, 1) {
		last = err
	}
	if !errors.Is(last, catalog.ErrNotFound) {
		t.Errorf("a path in no root: error = %v, want ErrNotFound", last)
	}
}
