package catalogtest

import (
	"errors"
	"slices"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
)

func hashRunIDs(t *testing.T, c catalog.Catalog, root string, before int64, limit int) []int64 {
	t.Helper()
	runs, err := c.HashRuns(t.Context(), root, before, limit)
	must(t, err)
	var ids []int64
	for _, r := range runs {
		ids = append(ids, r.ID)
	}
	return ids
}

// Each hash run reads back as it ended: complete, cut short, or never finished.

func testHashRuns(t *testing.T, open Opener) {
	c := open(t)
	ctx := t.Context()
	record(t, c, "/data", 1000, sample)
	record(t, c, "/b", 1000, sample)
	if got := hashRunIDs(t, c, "", 0, 10); len(got) != 0 {
		t.Fatalf("no run yet: %v", got)
	}

	type run struct {
		root     string
		opts     catalog.HashRunOptions
		finish   bool
		complete bool
		stats    catalog.HashStats
	}
	runs := []run{
		{"/data", catalog.HashRunOptions{Dir: ".", Algo: "sha1", Workers: 1}, true, true, catalog.HashStats{Hashed: 4, Bytes: 106}},
		{"/b", catalog.HashRunOptions{Dir: "photos", Algo: "sha256", Full: true, Workers: 4}, true, true, catalog.HashStats{Hashed: 2, Changed: 1, Failed: 3, Bytes: 101}},
		{"/data", catalog.HashRunOptions{Dir: ".", Algo: "sha1", Full: true, Workers: 2}, true, false, catalog.HashStats{Hashed: 1, Bytes: 3}},
		{"/data", catalog.HashRunOptions{Dir: "photos/2023", Algo: "sha1", Workers: 1}, false, false, catalog.HashStats{}},
	}
	for _, r := range runs {
		id, err := c.BeginHashRun(ctx, r.root, r.opts)
		must(t, err)
		if r.finish {
			must(t, c.FinishHashRun(ctx, id, r.complete, r.stats))
		}
	}

	got, err := c.HashRuns(ctx, "", 0, 10)
	must(t, err)
	if len(got) != len(runs) {
		t.Fatalf("got %d runs, want %d", len(got), len(runs))
	}
	for i, h := range got {
		want := runs[len(runs)-1-i] // newest first
		if h.Root != want.root || h.Options != want.opts || h.Complete != want.complete ||
			h.Finished.IsZero() == want.finish || h.Stats != want.stats || h.Started.IsZero() {
			t.Errorf("run %d = %+v, want %+v", i, h, want)
		}
		if want.finish && h.Finished.Before(h.Started) {
			t.Errorf("run %d: finished %v before it started %v", i, h.Finished, h.Started)
		}
		if i > 0 && h.ID >= got[i-1].ID {
			t.Errorf("run %d: id %d after %d, want newest first", i, h.ID, got[i-1].ID)
		}
	}

	data := []int64{got[0].ID, got[1].ID, got[3].ID}
	if ids := hashRunIDs(t, c, "/data", 0, 10); !slices.Equal(ids, data) {
		t.Errorf("/data runs = %v, want %v", ids, data)
	}
	var paged []int64
	for before := int64(0); ; {
		page := hashRunIDs(t, c, "/data", before, 2)
		paged = append(paged, page...)
		if len(page) < 2 {
			break
		}
		before = page[len(page)-1]
	}
	if !slices.Equal(paged, data) {
		t.Errorf("/data runs 2 at a time = %v, want %v", paged, data)
	}
}

func testHashRunsRejects(t *testing.T, open Opener) {
	c := open(t)
	ctx := t.Context()
	record(t, c, "/data", 1000, sample)
	ok := catalog.HashRunOptions{Dir: ".", Algo: "sha1", Workers: 1}
	if _, err := c.BeginHashRun(ctx, "/nope", ok); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("unknown root: error = %v, want ErrNotFound", err)
	}
	for name, opts := range map[string]catalog.HashRunOptions{
		"no dir":       {Algo: "sha1", Workers: 1},
		"no algorithm": {Dir: ".", Workers: 1},
		"no worker":    {Dir: ".", Algo: "sha1"},
	} {
		if _, err := c.BeginHashRun(ctx, "/data", opts); err == nil {
			t.Errorf("%s: BeginHashRun succeeded", name)
		}
	}

	id, err := c.BeginHashRun(ctx, "/data", ok)
	must(t, err)
	must(t, c.FinishHashRun(ctx, id, true, catalog.HashStats{Hashed: 1}))
	if err := c.FinishHashRun(ctx, id, false, catalog.HashStats{}); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("finishing twice: error = %v, want ErrNotFound", err)
	}
	if err := c.FinishHashRun(ctx, id+1, true, catalog.HashStats{}); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("unknown run: error = %v, want ErrNotFound", err)
	}
	if runs, err := c.HashRuns(ctx, "/data", 0, 10); err != nil || len(runs) != 1 || runs[0].Stats.Hashed != 1 || !runs[0].Complete {
		t.Errorf("after the rejected finishes: runs = %+v, %v; want the first finish kept", runs, err)
	}
	if _, err := c.HashRuns(ctx, "/data/photos", 0, 10); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("a path inside a root: error = %v, want ErrNotFound", err)
	}
	if _, err := c.HashRuns(ctx, "/data", 0, 0); err == nil {
		t.Error("limit 0 succeeded")
	}
}
