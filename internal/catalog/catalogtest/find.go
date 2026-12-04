package catalogtest

import (
	"slices"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/uvsh"
)

func findDigest(t *testing.T, c catalog.Catalog, algo string, digest byte, page int) []string {
	t.Helper()
	var got []string
	var after int64
	for {
		found, err := c.FindDigest(t.Context(), algo, []byte{digest}, after, page)
		if err != nil {
			t.Fatalf("FindDigest(%s, %c): %v", algo, digest, err)
		}
		for _, f := range found {
			if f.Kind != uvsh.File {
				t.Errorf("%s: kind %s, want a file", f.Path, f.Kind)
			}
			got = append(got, f.Path)
		}
		if len(found) < page {
			return got
		}
		after = found[len(found)-1].ID
	}
}

// Only valid full digests are found: not partial ones, stale or missing
// files, or other algorithms.

func testFindDigest(t *testing.T, open Opener) {
	c := open(t)
	recordContents(t, c)
	for _, tt := range []struct {
		algo   string
		digest byte
		want   []string
	}{
		{"sha1", 'A', []string{"/data/a.txt", "/data/b/a.txt", "/data/b/copy.txt", "/other/a.txt"}},
		{"sha256", 'A', []string{"/data/two.txt"}},
		{"sha1", 'E', []string{"/data/b/empty", "/data/empty"}},
		{"sha1", 'P', nil}, // partial digests only
		{"sha1", 'Z', nil},
	} {
		for _, page := range []int{1, 2, 1000} {
			if got := findDigest(t, c, tt.algo, tt.digest, page); !slices.Equal(got, tt.want) {
				t.Errorf("%s %c, page %d: got %q, want %q", tt.algo, tt.digest, page, got, tt.want)
			}
		}
	}
	if _, err := c.FindDigest(t.Context(), "sha1", nil, 0, 10); err == nil {
		t.Error("FindDigest without a digest succeeded")
	}
	if _, err := c.FindDigest(t.Context(), "sha1", []byte{'A'}, 0, 0); err == nil {
		t.Error("FindDigest with limit 0 succeeded")
	}
}

func testCountUnconfirmed(t *testing.T, open Opener) {
	c := open(t)
	recordContents(t, c)
	// sha1: the 4 partial ones, stale.txt and two.txt; sha256: all 12 present
	// non-empty files but two.txt.
	for algo, want := range map[string]int{"sha1": 6, "sha256": 11, "never": 12} {
		if got, err := c.CountUnconfirmed(t.Context(), algo); err != nil || got != want {
			t.Errorf("CountUnconfirmed(%s) = %d, %v; want %d", algo, got, err, want)
		}
	}
}

func findName(t *testing.T, c catalog.Catalog, pattern string, page int) []string {
	t.Helper()
	var got []string
	var after int64
	for {
		found, err := c.FindName(t.Context(), pattern, after, page)
		if err != nil {
			t.Fatalf("FindName(%q): %v", pattern, err)
		}
		for _, f := range found {
			got = append(got, string(f.Kind)+" "+f.Path)
		}
		if len(found) < page {
			return got
		}
		after = found[len(found)-1].ID
	}
}

// Names match as path.Match says, whatever the kind; missing entries and the
// roots themselves never do.

func testFindName(t *testing.T, open Opener) {
	c := open(t)
	recordContents(t, c)
	record(t, c, "/links", 1000, tree{{"./", 0, t0}, {"a.txt -> b/a.txt", 0, t0}})
	for _, tt := range []struct {
		pattern string
		want    []string
	}{
		{"a.txt", []string{"file /data/a.txt", "file /data/b/a.txt", "file /other/a.txt", "link /links/a.txt"}},
		{"?.bin", []string{"file /data/c.bin", "file /data/d.bin", "file /data/e.bin", "file /data/f.bin"}},
		{"b", []string{"dir /data/b"}},
		{"[bc]*.bin", []string{"file /data/b/big.bin", "file /data/c.bin"}},
		{"gone.txt", nil}, // missing
		{"\\*", nil},      // a literal *
	} {
		for _, page := range []int{1, 2, 1000} {
			if got := findName(t, c, tt.pattern, page); !slices.Equal(got, tt.want) {
				t.Errorf("%q, page %d: got %q, want %q", tt.pattern, page, got, tt.want)
			}
		}
	}
	all := findName(t, c, "*", 1000)
	if slices.ContainsFunc(all, func(s string) bool { return s == "dir /data" || s == "dir /other" || s == "dir /links" }) {
		t.Errorf("* matched a root: %q", all)
	}
	if want := len(contents) - 2 + 1 + 1; len(all) != want { // no top dir, no gone.txt; /other/a.txt, /links/a.txt
		t.Errorf("* matched %d entries, want %d: %q", len(all), want, all)
	}
	if _, err := c.FindName(t.Context(), "[", 0, 10); err == nil {
		t.Error("a bad pattern: no error")
	}
	if _, err := c.FindName(t.Context(), "*", 0, 0); err == nil {
		t.Error("limit 0: no error")
	}
}
