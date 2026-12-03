package catalogtest

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
)

// contents has a file for each way two files can or can't match.
var contents = tree{
	{"./", 0, t0},
	{"a.txt", 3, t0},
	{"b/", 0, t0},
	{"b/a.txt", 3, t0},     // same content, same name
	{"b/big.bin", 100, t0}, // partial only
	{"b/copy.txt", 3, t0},  // same content, other name
	{"b/empty", 0, t0},
	{"b/other.txt", 3, t0}, // other content
	{"c.bin", 100, t0},     // partial, same size
	{"d.bin", 200, t0},     // partial, other size
	{"empty", 0, t0},
	{"gone.txt", 3, t0},  // missing
	{"stale.txt", 3, t0}, // changed since hashed
	{"two.txt", 3, t0},   // hashed with another algorithm
}

// duplicates pages through the duplicates of path and returns
// "same|maybe internal|external path" for each.
func duplicates(t *testing.T, c catalog.Catalog, path string, spec catalog.DuplicateSpec, page int) []string {
	t.Helper()
	var got []string
	var after int64
	for {
		dups, err := c.FindDuplicates(t.Context(), path, spec, after, page)
		if err != nil {
			t.Fatalf("FindDuplicates(%s, %+v): %v", path, spec, err)
		}
		for _, d := range dups {
			level, where := "maybe", "external"
			if d.Same {
				level = "same"
			}
			if d.Internal {
				where = "internal"
			}
			got = append(got, fmt.Sprintf("%s %s %s", level, where, d.Path))
		}
		if len(dups) < page {
			return got
		}
		after = dups[len(dups)-1].ID
	}
}

func recordContents(t *testing.T, c catalog.Catalog) {
	t.Helper()
	record(t, c, "/data", 1000, contents)
	record(t, c, "/other", 1000, tree{{"./", 0, t0}, {"a.txt", 3, t0}})
	digest := func(root, path string, spec catalog.HashSpec, d byte, edit func(*catalog.Hash)) {
		hashAs(t, c, root, path, spec, func(h *catalog.Hash) {
			if spec.Full {
				h.FullDigest = []byte{d}
			} else {
				h.PartialDigest = []byte{d}
			}
			if edit != nil {
				edit(h)
			}
		})
	}
	for _, p := range []string{"a.txt", "b/a.txt", "b/copy.txt", "gone.txt"} {
		digest("/data", p, full, 'A', nil)
	}
	digest("/data", "stale.txt", full, 'A', func(h *catalog.Hash) { h.Size++ })
	digest("/data", "two.txt", catalog.HashSpec{Algo: "sha256", Full: true}, 'A', nil)
	digest("/other", "a.txt", full, 'A', nil)
	digest("/data", "b/other.txt", full, 'B', nil)
	for _, p := range []string{"b/big.bin", "c.bin", "d.bin"} {
		digest("/data", p, partial, 'P', nil)
	}
	for _, p := range []string{"empty", "b/empty"} {
		digest("/data", p, full, 'E', nil)
	}
	var withoutGone tree
	for _, e := range contents {
		if e.path != "gone.txt" {
			withoutGone = append(withoutGone, e)
		}
	}
	record(t, c, "/data", 1000, withoutGone)
}

func testFindDuplicates(t *testing.T, open Opener) {
	c := open(t)
	recordContents(t, c)
	sha1 := catalog.DuplicateSpec{Algo: "sha1"}
	for _, tt := range []struct {
		name string
		path string
		spec catalog.DuplicateSpec
		want []string
	}{
		{"by full digest", "/data/a.txt", sha1, []string{
			"same internal /data/b/a.txt", "same internal /data/b/copy.txt", "same external /other/a.txt"}},
		{"same name only", "/data/a.txt", catalog.DuplicateSpec{Algo: "sha1", SameName: true}, []string{
			"same internal /data/b/a.txt", "same external /other/a.txt"}},
		{"from another root", "/other/a.txt", sha1, []string{
			"same external /data/a.txt", "same external /data/b/a.txt", "same external /data/b/copy.txt"}},
		{"no match", "/data/b/other.txt", sha1, nil},
		{"by partial digest and size", "/data/b/big.bin", sha1, []string{"maybe internal /data/c.bin"}},
		{"empty", "/data/empty", sha1, nil},
		{"other algorithm", "/data/two.txt", catalog.DuplicateSpec{Algo: "sha256"}, nil},
	} {
		for _, page := range []int{1, 2, 1000} {
			if got := duplicates(t, c, tt.path, tt.spec, page); !slices.Equal(got, tt.want) {
				t.Errorf("%s, page %d: got %q, want %q", tt.name, page, got, tt.want)
			}
		}
	}
}

func testFindDuplicatesRejects(t *testing.T, open Opener) {
	c := open(t)
	recordContents(t, c)
	ctx := t.Context()
	sha1 := catalog.DuplicateSpec{Algo: "sha1"}
	for _, tt := range []struct {
		path string
		spec catalog.DuplicateSpec
		want error
	}{
		{"/data/nope", sha1, catalog.ErrNotFound},
		{"/data/gone.txt", sha1, catalog.ErrNotFound},
		{"/data/b", sha1, catalog.ErrNotFile},
		{"/data/stale.txt", sha1, catalog.ErrNotHashed},
		{"/data/two.txt", sha1, catalog.ErrNotHashed},
	} {
		if _, err := c.FindDuplicates(ctx, tt.path, tt.spec, 0, 10); !errors.Is(err, tt.want) {
			t.Errorf("%s: error = %v, want %v", tt.path, err, tt.want)
		}
	}
	if _, err := c.FindDuplicates(ctx, "/data/a.txt", sha1, 0, 0); err == nil {
		t.Error("limit 0 succeeded")
	}
}
