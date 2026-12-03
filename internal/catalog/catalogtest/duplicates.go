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
	{"e.bin", 100, t0},     // partial, same size, other first bytes
	{"empty", 0, t0},
	{"f.bin", 100, t0},   // full only, same size as the partial ones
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
	digest("/data", "e.bin", partial, 'Q', nil)
	digest("/data", "f.bin", full, 'F', nil)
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

func dupLine(e catalog.DupEntry) string {
	if !e.Counted {
		return e.Path + " - -"
	}
	r := func(r catalog.Range) string {
		if r.Min == r.Max {
			return fmt.Sprint(r.Min)
		}
		return fmt.Sprintf("%d-%d", r.Min, r.Max)
	}
	return e.Path + " " + r(e.Internal) + " " + r(e.External)
}

// listDups pages through dir and returns "name internal external" for each
// entry.
func listDups(t *testing.T, c catalog.Catalog, dir string, spec catalog.DuplicateSpec, page int) []string {
	t.Helper()
	var got []string
	var after string
	for {
		entries, err := c.ListDups(t.Context(), dir, spec, after, page)
		if err != nil {
			t.Fatalf("ListDups(%s, %+v): %v", dir, spec, err)
		}
		for _, e := range entries {
			got = append(got, dupLine(e))
		}
		if len(entries) < page {
			return got
		}
		after = entries[len(entries)-1].Path
	}
}

// Size alone, a partial or a full digest can each rule a file out; what
// nothing rules out widens the range.

func testListDups(t *testing.T, open Opener) {
	c := open(t)
	recordContents(t, c)
	sha1 := catalog.DuplicateSpec{Algo: "sha1"}
	for _, tt := range []struct {
		dir  string
		spec catalog.DuplicateSpec
		want []string
	}{
		{"/data", sha1, []string{
			"a.txt 2-4 1", // 2 same; other.txt ruled out; stale.txt and two.txt unknown
			"b - -",       // not a file
			"c.bin 0-2 0", // big.bin may match, e.bin is ruled out, f.bin can't be compared
			"d.bin 0 0",   // its size is unique
			"e.bin 0-1 0", // big.bin and c.bin ruled out
			"empty - -",   // no content
			"f.bin 0-3 0", // the partial ones can't be compared with it
			"stale.txt 0-5 0-1",
			"two.txt 0-5 0-1", // hashed with sha256 only
		}},
		{"/data/b", sha1, []string{
			"a.txt 2-4 1", "big.bin 0-2 0", "copy.txt 2-4 1", "empty - -", "other.txt 0-2 0"}},
		{"/data", catalog.DuplicateSpec{Algo: "sha1", SameName: true}, []string{
			"a.txt 1 1", "b - -", "c.bin 0 0", "d.bin 0 0", "e.bin 0 0", "empty - -", "f.bin 0 0", "stale.txt 0 0", "two.txt 0 0"}},
		{"/other", sha1, []string{"a.txt 0 3-5"}}, // alone in its root
	} {
		for _, page := range []int{1, 2, 1000} {
			if got := listDups(t, c, tt.dir, tt.spec, page); !slices.Equal(got, tt.want) {
				t.Errorf("%s %+v, page %d:\n got %q\nwant %q", tt.dir, tt.spec, page, got, tt.want)
			}
		}
	}
}

func testStatDups(t *testing.T, open Opener) {
	c := open(t)
	recordContents(t, c)
	ctx := t.Context()
	sha1 := catalog.DuplicateSpec{Algo: "sha1"}
	for path, want := range map[string]string{
		"/data/a.txt":     "a.txt 2-4 1",
		"/data/b/big.bin": "big.bin 0-2 0",
		"/data/b":         "b - -",
	} {
		e, err := c.StatDups(ctx, path, sha1)
		must(t, err)
		if got := dupLine(e); got != want || e.Size != stat(t, c, path).Size {
			t.Errorf("StatDups(%s) = %q, %+v; want %q", path, got, e, want)
		}
	}
	for _, p := range []string{"/data/nope", "/data/gone.txt"} {
		if _, err := c.StatDups(ctx, p, sha1); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("StatDups(%s) error = %v, want ErrNotFound", p, err)
		}
	}
	if _, err := c.ListDups(ctx, "/data/a.txt", sha1, "", 10); !errors.Is(err, catalog.ErrNotDir) {
		t.Errorf("ListDups(file) error = %v, want ErrNotDir", err)
	}
	if _, err := c.ListDups(ctx, "/data", catalog.DuplicateSpec{}, "", 10); err == nil {
		t.Error("ListDups without an algorithm succeeded")
	}
}
