package catalogtest

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/uvsh"
)

func testMissing(t *testing.T, open Opener) {
	c := open(t)
	record(t, c, "/data", 1000, sample)
	var smaller tree
	for _, e := range sample {
		if !strings.HasPrefix(e.path, "photos/2023/") && e.path != "zz.txt" {
			smaller = append(smaller, e)
		}
	}
	if got := record(t, c, "/data", 1000, smaller); got.Missing != 3 {
		t.Errorf("first scan without them: Missing = %d, want 3 (2023/, img.jpg, zz.txt)", got.Missing)
	}
	for _, p := range []string{"/data/zz.txt", "/data/photos/2023", "/data/photos/2023/img.jpg"} {
		if _, err := c.Stat(t.Context(), p); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("Stat(%s) error = %v, want ErrNotFound", p, err)
		}
	}
	if got, want := listAll(t, c, "/data/photos", 10), []string{"file z.txt"}; !slices.Equal(got, want) {
		t.Errorf("photos = %q, want %q", got, want)
	}
	if got := record(t, c, "/data", 1000, smaller); got.Missing != 0 {
		t.Errorf("second scan without them: Missing = %d, want 0 (already missing)", got.Missing)
	}

	// Back exactly as they were: still written, to clear the mark.
	got := record(t, c, "/data", 1000, sample)
	if want := map[uvsh.Kind]int{uvsh.Dir: 1, uvsh.File: 2}; !maps.Equal(got.Written, want) || got.Missing != 0 {
		t.Errorf("scan with them back: stats = %+v, want 2023/, img.jpg and zz.txt written", got)
	}
	stat(t, c, "/data/photos/2023/img.jpg")
}

// Not seeing an entry means nothing unless the whole tree was walked.

func testMissingNeedsCompleteScan(t *testing.T, open Opener) {
	c := open(t)
	record(t, c, "/data", 1000, sample)
	stats, err := begin(t, c, "/data").Finish(t.Context(), false)
	must(t, err)
	if stats.Missing != 0 {
		t.Errorf("Missing = %d after an incomplete scan, want 0", stats.Missing)
	}
	stat(t, c, "/data/zz.txt")
}

// An entry that couldn't be read keeps what the catalog holds at and below it.

func testSkipKeepsWhatWasRecorded(t *testing.T, open Opener) {
	c := open(t)
	record(t, c, "/data", 1000, sample)
	ctx := t.Context()
	scanWith := func(add func(w catalog.ScanWriter)) catalog.ScanStats {
		t.Helper()
		w := begin(t, c, "/data")
		add(w)
		stats, err := w.Finish(ctx, true)
		must(t, err)
		return stats
	}

	// photos/ was listed but couldn't be read; zz.txt couldn't be stat'ed.
	stats := scanWith(func(w catalog.ScanWriter) {
		must(t, w.Add(ctx, uvsh.Entry{Path: "a.txt", Kind: uvsh.File, Size: 3, ModTime: t0}))
		must(t, w.Add(ctx, uvsh.Entry{Path: "photos", Kind: uvsh.Dir, ModTime: t0}))
		must(t, w.Skip(ctx, "photos"))
		must(t, w.Skip(ctx, "zz.txt"))
	})
	if stats.Missing != 0 {
		t.Errorf("Missing = %d, want 0", stats.Missing)
	}
	stat(t, c, "/data/photos/2023/img.jpg")
	stat(t, c, "/data/zz.txt")

	// The root itself couldn't be read: everything is kept.
	if stats := scanWith(func(w catalog.ScanWriter) { must(t, w.Skip(ctx, ".")) }); stats.Missing != 0 {
		t.Errorf("unreadable root: Missing = %d, want 0", stats.Missing)
	}
	stat(t, c, "/data/a.txt")
}

// Lookups inside one Read don't see a scan that commits while it runs.

func missingLines(t *testing.T, c catalog.Catalog, root string, scan int64, page int) []string {
	t.Helper()
	var got []string
	var after int64
	for {
		ms, err := c.ListMissing(t.Context(), root, scan, catalog.DuplicateSpec{Algo: "sha1"}, after, page)
		if err != nil {
			t.Fatalf("ListMissing(%s, %d): %v", root, scan, err)
		}
		for _, m := range ms {
			level, where := "-", "-"
			if m.Status == catalog.Moved || m.Status == catalog.Copied {
				level, where = "maybe", m.Where
				if m.Same {
					level = "same"
				}
			}
			got = append(got, fmt.Sprintf("%s %s %s %s", m.Status, level, m.Path, where))
		}
		if len(ms) < page {
			return got
		}
		after = ms[len(ms)-1].ID
	}
}

func lastScan(t *testing.T, c catalog.Catalog, root string) int64 {
	t.Helper()
	scans, err := c.Scans(t.Context(), root, 0, 1)
	must(t, err)
	return scans[0].ID
}

// Each file deleted between two scans, labelled by where its content is.

func testListMissing(t *testing.T, open Opener) {
	c := open(t)
	sizes := map[string]int64{"keep.txt": 10, "a.txt": 11, "b.txt": 10, "c.txt": 12, "d.txt": 13, "e.txt": 14,
		"big.bin": 500, "f.txt": 15, "other.txt": 15, "back.txt": 16, "y.txt": 16, "empty": 0,
		"g.txt": 17, "h-old.txt": 17, "g-new.txt": 17, "big2.bin": 600, "s.bin": 600, "x.txt": 18, "z.txt": 19,
		"v.bin": 900, "u.bin": 900, "t.bin": 901, "a2.txt": 11, "n.txt": 14, "sub/": 0, "sub/big.bin": 500}
	mods := map[string]time.Time{}
	scanOf := func(names ...string) {
		t.Helper()
		tr := tree{{"./", 0, t0}}
		for _, n := range names {
			mod, ok := mods[n]
			if !ok {
				mod = t0
			}
			tr = append(tr, struct {
				path string
				size int64
				mod  time.Time
			}{n, sizes[n], mod})
		}
		record(t, c, "/data", 1000, tr)
	}
	digest := func(root, path string, spec catalog.HashSpec, d byte) {
		hashAs(t, c, root, path, spec, func(h *catalog.Hash) {
			if spec.Full {
				h.FullDigest = []byte{d}
			} else {
				h.PartialDigest = []byte{d}
			}
		})
	}

	scanOf("keep.txt", "a.txt", "b.txt", "c.txt", "d.txt", "e.txt", "big.bin", "f.txt", "other.txt", "back.txt", "y.txt", "empty",
		"g.txt", "h-old.txt", "big2.bin", "s.bin", "x.txt", "z.txt", "v.bin", "u.bin", "t.bin")
	for path, d := range map[string]byte{"keep.txt": 'K', "a.txt": 'A', "b.txt": 'K', "c.txt": 'C', "e.txt": 'E',
		"f.txt": 'F', "other.txt": 'G', "back.txt": 'B', "y.txt": 'B', "g.txt": 'H', "h-old.txt": 'H', "x.txt": 'X', "z.txt": 'Z'} {
		digest("/data", path, full, d)
	}
	for path, d := range map[string]byte{"big.bin": 'P', "big2.bin": 'R', "s.bin": 'R', "v.bin": 'V', "t.bin": 'V'} {
		digest("/data", path, partial, d)
	}
	record(t, c, "/other", 1000, tree{{"./", 0, t0}, {"x.txt", 18, t0}, {"z2.txt", 19, t0}})
	digest("/other", "x.txt", full, 'X')

	// Renamed, moved, new, rewritten (keep.txt with the same bytes, s.bin
	// not hashed again) or deleted.
	mods["keep.txt"], mods["s.bin"] = t0.Add(time.Second), t0.Add(time.Second)
	scanOf("keep.txt", "a2.txt", "n.txt", "other.txt", "sub/", "sub/big.bin", "y.txt", "h-old.txt", "g-new.txt", "s.bin", "u.bin", "t.bin")
	digest("/data", "a2.txt", full, 'A')
	digest("/data", "keep.txt", full, 'K')
	digest("/data", "g-new.txt", full, 'H')
	digest("/data", "sub/big.bin", partial, 'P')
	second := lastScan(t, c, "/data")
	want := []string{
		"moved same /data/a.txt /data/a2.txt",
		"copied same /data/b.txt /data/keep.txt", // rewriting keep.txt didn't make it new
		"gone - /data/c.txt -",                   // its digest is unique
		"gone - /data/d.txt -",                   // never hashed, but its size is unique
		"unknown - /data/e.txt -",                // n.txt has its size and no hash yet
		"moved maybe /data/big.bin /data/sub/big.bin",
		"gone - /data/f.txt -", // other.txt has its size, not its digest
		"copied same /data/back.txt /data/y.txt",
		"moved same /data/g.txt /data/g-new.txt", // the new file wins over h-old.txt
		"unknown - /data/big2.bin -",             // s.bin changed since hashed
		"copied same /data/x.txt /other/x.txt",
		"unknown - /data/z.txt -", // /other/z2.txt has its size and no hash
		"unknown - /data/v.bin -", // u.bin isn't hashed; t.bin has its first bytes, not its size
	}
	for _, page := range []int{1, 2, 1000} {
		if got := missingLines(t, c, "/data", second, page); !slices.Equal(got, want) {
			t.Errorf("second scan, page %d:\n got %q\nwant %q", page, got, want)
		}
	}

	// back.txt is back as it was, so it counts as appearing in this scan.
	scanOf("keep.txt", "a2.txt", "n.txt", "other.txt", "sub/", "sub/big.bin", "back.txt", "h-old.txt", "g-new.txt", "s.bin", "u.bin", "t.bin")
	if got, want := missingLines(t, c, "/data", lastScan(t, c, "/data"), 10), []string{"moved same /data/y.txt /data/back.txt"}; !slices.Equal(got, want) {
		t.Errorf("third scan: got %q, want %q", got, want)
	}
	// What came back is no longer missing.
	want = slices.DeleteFunc(want, func(s string) bool { return strings.Contains(s, "back.txt") })
	if got := missingLines(t, c, "/data", second, 10); !slices.Equal(got, want) {
		t.Errorf("second scan after the third:\n got %q\nwant %q", got, want)
	}
}

func testListMissingRejects(t *testing.T, open Opener) {
	c := open(t)
	record(t, c, "/data", 1000, sample)
	record(t, c, "/other", 1000, sample)
	ctx := t.Context()
	sha1 := catalog.DuplicateSpec{Algo: "sha1"}
	data, other := lastScan(t, c, "/data"), lastScan(t, c, "/other")
	_, err := begin(t, c, "/data").Finish(ctx, false)
	must(t, err)
	cut := lastScan(t, c, "/data")
	for _, tt := range []struct {
		name string
		root string
		scan int64
		want error
	}{
		{"unknown root", "/nope", data, catalog.ErrNotFound},
		{"another root's scan", "/data", other, catalog.ErrNotFound},
		{"no such scan", "/data", 999, catalog.ErrNotFound},
	} {
		if _, err := c.ListMissing(ctx, tt.root, tt.scan, sha1, 0, 10); !errors.Is(err, tt.want) {
			t.Errorf("%s: error = %v, want %v", tt.name, err, tt.want)
		}
	}
	if _, err := c.ListMissing(ctx, "/data", cut, sha1, 0, 10); err == nil {
		t.Error("an incomplete scan: no error")
	}
	if _, err := c.ListMissing(ctx, "/data", data, catalog.DuplicateSpec{}, 0, 10); err == nil {
		t.Error("no algorithm: no error")
	}
	if _, err := c.ListMissing(ctx, "/data", data, sha1, 0, 0); err == nil {
		t.Error("limit 0: no error")
	}
}
