package catalogtest

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/sandlayth/uvsh/internal/catalog"
)

var (
	partial = catalog.HashSpec{Algo: "sha1"}
	full    = catalog.HashSpec{Algo: "sha1", Full: true}
)

// unhashed pages through root and returns the paths of the files that need
// a hash for spec.
func unhashed(t *testing.T, c catalog.Catalog, root string, spec catalog.HashSpec, page int) []string {
	t.Helper()
	var paths []string
	var after int64
	for {
		jobs, err := c.ListUnhashed(t.Context(), root, spec, after, page)
		if err != nil {
			t.Fatalf("ListUnhashed(%s, %+v): %v", root, spec, err)
		}
		for _, j := range jobs {
			paths = append(paths, j.Path)
		}
		if len(jobs) < page {
			return paths
		}
		after = jobs[len(jobs)-1].ID
	}
}

// hashAs records a hash for the file at path, as it is in the catalog unless
// edit says otherwise.
func hashAs(t *testing.T, c catalog.Catalog, root, path string, spec catalog.HashSpec, edit func(*catalog.Hash)) {
	t.Helper()
	jobs, err := c.ListUnhashed(t.Context(), root, catalog.HashSpec{Algo: "never"}, 0, 1000)
	must(t, err)
	i := slices.IndexFunc(jobs, func(j catalog.HashJob) bool { return j.Path == path })
	if i < 0 {
		t.Fatalf("no file %s in %s", path, root)
	}
	h := catalog.Hash{EntryID: jobs[i].ID, Algo: spec.Algo, PartialDigest: []byte{1}, Size: jobs[i].Size, ModTime: jobs[i].ModTime}
	if spec.Full {
		h.PartialDigest, h.FullDigest = nil, []byte{2}
	}
	if edit != nil {
		edit(&h)
	}
	must(t, c.RecordHashes(t.Context(), []catalog.Hash{h}))
}

func testPartialSize(t *testing.T, open Opener) {
	c := open(t)
	ctx := t.Context()
	partialSize := func() int64 {
		t.Helper()
		info, err := c.Info(ctx)
		must(t, err)
		return info.PartialSize
	}
	if got := partialSize(); got != 65536 {
		t.Errorf("default PartialSize = %d, want 65536", got)
	}
	must(t, c.SetPartialSize(ctx, 4096))
	if got := partialSize(); got != 4096 {
		t.Errorf("PartialSize = %d after setting 4096", got)
	}
	if err := c.SetPartialSize(ctx, 0); err == nil {
		t.Error("SetPartialSize(0) succeeded")
	}

	record(t, c, "/data", 1000, sample)
	hashAs(t, c, "/data", "a.txt", partial, nil)
	if err := c.SetPartialSize(ctx, 8192); !errors.Is(err, catalog.ErrHashed) {
		t.Errorf("SetPartialSize after hashing: error = %v, want ErrHashed", err)
	}
	must(t, c.SetPartialSize(ctx, 4096)) // unchanged is fine
	if got := partialSize(); got != 4096 {
		t.Errorf("PartialSize = %d, want 4096 kept", got)
	}
}

func testListUnhashedPages(t *testing.T, open Opener) {
	c := open(t)
	record(t, c, "/data", 1000, append(slices.Clone(sample), tree{{"l -> a.txt", 0, t0}}...))
	record(t, c, "/other", 1000, tree{{"./", 0, t0}, {"o.txt", 1, t0}})

	// Files only, in the order they were first recorded.
	want := []string{"a.txt", "photos/2023/img.jpg", "photos/z.txt", "zz.txt"}
	for _, page := range []int{1, 2, 3, len(want), 1000} {
		if got := unhashed(t, c, "/data", partial, page); !slices.Equal(got, want) {
			t.Errorf("page %d:\n got %q\nwant %q", page, got, want)
		}
	}

	jobs, err := c.ListUnhashed(t.Context(), "/data", partial, 0, 2)
	must(t, err)
	if j := jobs[1]; j.Size != 100 || !j.ModTime.Equal(t0) {
		t.Errorf("job = %+v, want size 100 and mtime %v", j, t0)
	}
}

func testListUnhashedRejects(t *testing.T, open Opener) {
	c := open(t)
	record(t, c, "/data", 1000, sample)
	ctx := t.Context()
	for _, root := range []string{"/nope", "/data/photos", "/"} {
		if _, err := c.ListUnhashed(ctx, root, partial, 0, 10); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("ListUnhashed(%s) error = %v, want ErrNotFound", root, err)
		}
	}
	if _, err := c.ListUnhashed(ctx, "/data", partial, 0, 0); err == nil {
		t.Error("ListUnhashed with limit 0 succeeded")
	}
	if _, err := c.ListUnhashed(ctx, "/data", catalog.HashSpec{}, 0, 10); err == nil {
		t.Error("ListUnhashed without an algorithm succeeded")
	}
}

// A full hash serves partial requests too; a partial one doesn't serve full
// ones; algorithms are independent.

func testHashLevels(t *testing.T, open Opener) {
	c := open(t)
	record(t, c, "/data", 1000, sample)
	hashAs(t, c, "/data", "a.txt", partial, nil)
	hashAs(t, c, "/data", "zz.txt", full, nil)

	for _, tt := range []struct {
		spec catalog.HashSpec
		want []string
	}{
		{partial, []string{"photos/2023/img.jpg", "photos/z.txt"}},
		{full, []string{"a.txt", "photos/2023/img.jpg", "photos/z.txt"}},
		{catalog.HashSpec{Algo: "sha256"}, []string{"a.txt", "photos/2023/img.jpg", "photos/z.txt", "zz.txt"}},
	} {
		if got := unhashed(t, c, "/data", tt.spec, 10); !slices.Equal(got, tt.want) {
			t.Errorf("%+v:\n got %q\nwant %q", tt.spec, got, tt.want)
		}
	}

	// A new partial hash replaces the full one, whose full digest was of the old file.
	hashAs(t, c, "/data", "zz.txt", partial, nil)
	if got := unhashed(t, c, "/data", full, 10); !slices.Contains(got, "zz.txt") {
		t.Errorf("full after replacing with partial = %q, want zz.txt back", got)
	}
}

// A hash counts only while the file's size and mtime match the ones read.

func testHashStale(t *testing.T, open Opener) {
	c := open(t)
	record(t, c, "/data", 1000, sample)
	hashAs(t, c, "/data", "a.txt", partial, nil)
	hashAs(t, c, "/data", "zz.txt", partial, func(h *catalog.Hash) { h.Size++ }) // changed while read
	hashAs(t, c, "/data", "photos/z.txt", partial, func(h *catalog.Hash) { h.ModTime = t0.Add(time.Second) })
	want := []string{"photos/2023/img.jpg", "photos/z.txt", "zz.txt"}
	if got := unhashed(t, c, "/data", partial, 10); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	touched := slices.Clone(sample)
	touched[1].mod = t0.Add(time.Second) // a.txt
	record(t, c, "/data", 1000, touched)
	if got := unhashed(t, c, "/data", partial, 10); !slices.Contains(got, "a.txt") {
		t.Errorf("after a.txt changed: got %q, want it listed", got)
	}
	record(t, c, "/data", 1000, sample) // back as it was hashed
	if got := unhashed(t, c, "/data", partial, 10); slices.Contains(got, "a.txt") {
		t.Errorf("after a.txt came back: got %q, want its hash valid again", got)
	}
}

// Missing files aren't listed, and keep their hash for when they come back.

func testHashMissing(t *testing.T, open Opener) {
	c := open(t)
	record(t, c, "/data", 1000, sample)
	hashAs(t, c, "/data", "zz.txt", partial, nil)
	record(t, c, "/data", 1000, sample[:len(sample)-1])
	want := []string{"a.txt", "photos/2023/img.jpg", "photos/z.txt"}
	if got := unhashed(t, c, "/data", catalog.HashSpec{Algo: "sha256"}, 10); !slices.Equal(got, want) {
		t.Errorf("with zz.txt missing: got %q, want %q", got, want)
	}
	record(t, c, "/data", 1000, sample)
	if got := unhashed(t, c, "/data", partial, 10); slices.Contains(got, "zz.txt") {
		t.Errorf("zz.txt back: got %q, want its hash kept", got)
	}
}

func testRecordHashesRejects(t *testing.T, open Opener) {
	c := open(t)
	record(t, c, "/data", 1000, sample)
	ctx := t.Context()
	jobs, err := c.ListUnhashed(ctx, "/data", partial, 0, 1)
	must(t, err)
	ok := catalog.Hash{EntryID: jobs[0].ID, Algo: "sha1", PartialDigest: []byte{1}, Size: jobs[0].Size, ModTime: jobs[0].ModTime}
	for name, edit := range map[string]func(*catalog.Hash){
		"unknown entry": func(h *catalog.Hash) { h.EntryID = 1 << 40 },
		"no algorithm":  func(h *catalog.Hash) { h.Algo = "" },
		"no digest":     func(h *catalog.Hash) { h.PartialDigest = nil },
		"both digests":  func(h *catalog.Hash) { h.FullDigest = []byte{2} },
	} {
		bad := ok
		edit(&bad)
		// The good hash goes first: a failure must undo it too.
		if err := c.RecordHashes(ctx, []catalog.Hash{ok, bad}); err == nil {
			t.Errorf("%s: RecordHashes succeeded", name)
		}
	}
	if got := unhashed(t, c, "/data", partial, 10); !slices.Contains(got, "a.txt") {
		t.Errorf("got %q: a failed RecordHashes kept part of its batch", got)
	}
}

func testHashOf(t *testing.T, open Opener) {
	c := open(t)
	record(t, c, "/data", 1000, sample)
	hashAs(t, c, "/data", "a.txt", partial, nil)
	hashAs(t, c, "/data", "zz.txt", catalog.HashSpec{Algo: "sha256", Full: true}, nil)
	hashAs(t, c, "/data", "photos/z.txt", partial, func(h *catalog.Hash) { h.Size++ })
	ctx := t.Context()

	h, err := c.HashOf(ctx, "/data/a.txt", "sha1")
	must(t, err)
	if h.Algo != "sha1" || !slices.Equal(h.PartialDigest, []byte{1}) || h.FullDigest != nil || h.Size != 3 || !h.ModTime.Equal(t0) {
		t.Errorf("a.txt = %+v, want the partial sha1 recorded", h)
	}
	h, err = c.HashOf(ctx, "/data/zz.txt", "sha256")
	must(t, err)
	if h.PartialDigest != nil || !slices.Equal(h.FullDigest, []byte{2}) {
		t.Errorf("zz.txt = %+v, want the full sha256 recorded", h)
	}

	for _, tt := range []struct {
		path, algo, why string
		want            error
	}{
		{"/data/a.txt", "sha256", "other algorithm", catalog.ErrNotHashed},
		{"/data/zz.txt", "sha1", "other algorithm", catalog.ErrNotHashed},
		{"/data/photos/z.txt", "sha1", "stale", catalog.ErrNotHashed},
		{"/data/photos/2023/img.jpg", "sha1", "never hashed", catalog.ErrNotHashed},
		{"/data/nope", "sha1", "no such entry", catalog.ErrNotFound},
	} {
		if _, err := c.HashOf(ctx, tt.path, tt.algo); !errors.Is(err, tt.want) {
			t.Errorf("%s %s (%s): error = %v, want %v", tt.path, tt.algo, tt.why, err, tt.want)
		}
	}
}
