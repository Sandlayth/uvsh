package catalogtest

import (
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/uvsh"
)

func scanIDs(t *testing.T, c catalog.Catalog, root string, before int64, limit int) []int64 {
	t.Helper()
	scans, err := c.Scans(t.Context(), root, before, limit)
	must(t, err)
	var ids []int64
	for _, s := range scans {
		ids = append(ids, s.ID)
	}
	return ids
}

func sameRecord(a, b catalog.ScanStats) bool {
	return maps.Equal(a.Written, b.Written) && maps.Equal(a.Unchanged, b.Unchanged) &&
		a.Missing == b.Missing && a.Skipped == b.Skipped
}

// Each scan reads back as it ended: complete, cut short, or never finished.

func testScans(t *testing.T, open Opener) {
	c := open(t)
	ctx := t.Context()
	if got := scanIDs(t, c, "", 0, 10); len(got) != 0 {
		t.Fatalf("empty catalog: scans %v", got)
	}

	var withoutZZ tree
	for _, e := range sample {
		if e.path != "zz.txt" {
			withoutZZ = append(withoutZZ, e)
		}
	}
	want := map[string]catalog.ScanStats{
		"first":   record(t, c, "/data", 1000, sample),
		"other":   record(t, c, "/b", 1000, sample),
		"missing": record(t, c, "/data", 1000, withoutZZ),
	}

	w, err := c.BeginScan(ctx, "/data", catalog.ScanOptions{BatchSize: 1000, Excludes: []string{"*.tmp", "#*"}})
	must(t, err)
	must(t, w.Add(ctx, uvsh.Entry{Path: ".", Kind: uvsh.Dir, ModTime: t0}))
	must(t, w.Add(ctx, uvsh.Entry{Path: "photos", Kind: uvsh.Dir, ModTime: t0}))
	must(t, w.Skip(ctx, "photos"))
	want["cut"], err = w.Finish(ctx, false)
	must(t, err)
	if want["cut"].Skipped != 1 {
		t.Errorf("Finish: Skipped = %d, want 1", want["cut"].Skipped)
	}

	begin(t, c, "/data").Abort()

	scans, err := c.Scans(ctx, "", 0, 10)
	must(t, err)
	if len(scans) != 5 {
		t.Fatalf("got %d scans, want 5", len(scans))
	}
	for i, tt := range []struct {
		name     string
		root     string
		complete bool
		finished bool
		excludes []string
	}{
		{"never finished", "/data", false, false, nil},
		{"cut", "/data", false, true, []string{"*.tmp", "#*"}},
		{"missing", "/data", true, true, nil},
		{"other", "/b", true, true, nil},
		{"first", "/data", true, true, nil},
	} {
		s := scans[i]
		if s.Root != tt.root || s.Complete != tt.complete || s.Finished.IsZero() == tt.finished || !slices.Equal(s.Excludes, tt.excludes) {
			t.Errorf("%s: scan = %+v", tt.name, s)
		}
		if s.Started.IsZero() || (tt.finished && s.Finished.Before(s.Started)) {
			t.Errorf("%s: started %v, finished %v", tt.name, s.Started, s.Finished)
		}
		if !sameRecord(s.Stats, want[tt.name]) {
			t.Errorf("%s: stats = %+v, want %+v", tt.name, s.Stats, want[tt.name])
		}
		if i > 0 && s.ID >= scans[i-1].ID {
			t.Errorf("%s: id %d after %d, want newest first", tt.name, s.ID, scans[i-1].ID)
		}
	}
	if want["missing"].Missing != 1 {
		t.Errorf("scan without zz.txt: Missing = %d, want 1", want["missing"].Missing)
	}

	data := []int64{scans[0].ID, scans[1].ID, scans[2].ID, scans[4].ID}
	if got := scanIDs(t, c, "/data", 0, 10); !slices.Equal(got, data) {
		t.Errorf("/data scans = %v, want %v", got, data)
	}
	var paged []int64
	for before := int64(0); ; {
		page := scanIDs(t, c, "/data", before, 3)
		paged = append(paged, page...)
		if len(page) < 3 {
			break
		}
		before = page[len(page)-1]
	}
	if !slices.Equal(paged, data) {
		t.Errorf("/data scans 3 at a time = %v, want %v", paged, data)
	}
}

func testScansRejects(t *testing.T, open Opener) {
	c := open(t)
	record(t, c, "/data", 1000, sample)
	if _, err := c.Scans(t.Context(), "/data/photos", 0, 10); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("a path inside a root: error = %v, want ErrNotFound", err)
	}
	if _, err := c.Scans(t.Context(), "/data", 0, 0); err == nil {
		t.Error("limit 0 succeeded")
	}
}
