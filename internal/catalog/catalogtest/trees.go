package catalogtest

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
)

func treeNames(t *testing.T, c catalog.Catalog) []string {
	t.Helper()
	trees, err := c.Trees(t.Context())
	must(t, err)
	var names []string
	for _, tr := range trees {
		if tr.Created.IsZero() {
			t.Errorf("tree %s: no creation time", tr.Name)
		}
		names = append(names, tr.Name)
	}
	return names
}

func testTrees(t *testing.T, open Opener) {
	c := open(t)
	ctx := t.Context()
	if got := treeNames(t, c); len(got) != 0 {
		t.Fatalf("empty catalog: trees = %q", got)
	}
	for _, name := range []string{"Events", "Albums", "my trip"} {
		must(t, c.CreateTree(ctx, name))
	}
	if got := treeNames(t, c); !slices.Equal(got, []string{"Albums", "Events", "my trip"}) {
		t.Errorf("trees = %q, want them by name", got)
	}
	if err := c.CreateTree(ctx, "Events"); !errors.Is(err, catalog.ErrExists) {
		t.Errorf("creating Events twice: error = %v, want ErrExists", err)
	}
	for _, name := range []string{"", "E", "a/b", "a:b", "Events:"} {
		if err := c.CreateTree(ctx, name); !errors.Is(err, catalog.ErrInvalidName) {
			t.Errorf("CreateTree(%q) error = %v, want ErrInvalidName", name, err)
		}
	}

	must(t, c.DeleteTree(ctx, "Events", false))
	if got := treeNames(t, c); !slices.Equal(got, []string{"Albums", "my trip"}) {
		t.Errorf("after deleting Events: trees = %q", got)
	}
	if err := c.DeleteTree(ctx, "Events", false); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("deleting Events twice: error = %v, want ErrNotFound", err)
	}
	must(t, c.CreateTree(ctx, "Events"))
}

// A folder exists once made: making it again fails with ErrExists.

func testMakeDir(t *testing.T, open Opener) {
	c := open(t)
	ctx := t.Context()
	must(t, c.CreateTree(ctx, "Events"))
	must(t, c.CreateTree(ctx, "Albums"))
	for _, p := range []string{"2023", "2023/Japan", "2023/Japan/Kyoto", "2024"} {
		must(t, c.MakeDir(ctx, "Events", p, false))
	}
	must(t, c.MakeDir(ctx, "Albums", "2023", false)) // trees are separate

	for _, p := range []string{".", "2023", "2023/Japan", "2023/Japan/Kyoto"} {
		if err := c.MakeDir(ctx, "Events", p, false); !errors.Is(err, catalog.ErrExists) {
			t.Errorf("MakeDir(Events, %s) again: error = %v, want ErrExists", p, err)
		}
	}
	for _, p := range []string{"2025/May", "2024/Japan/Kyoto", "2023/Kyoto/x"} {
		if err := c.MakeDir(ctx, "Events", p, false); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("MakeDir(Events, %s) without its parent: error = %v, want ErrNotFound", p, err)
		}
	}
	for _, p := range []string{"", "/2023", "2023/", "2023//x", "2023/./x", "2023/..", ".."} {
		if err := c.MakeDir(ctx, "Events", p, false); !errors.Is(err, catalog.ErrInvalidName) {
			t.Errorf("MakeDir(Events, %q) error = %v, want ErrInvalidName", p, err)
		}
	}
	if err := c.MakeDir(ctx, "Nope", "2023", false); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("unknown tree: error = %v, want ErrNotFound", err)
	}

	// Deleting a tree takes its folders with it, once forced to.
	if err := c.DeleteTree(ctx, "Events", false); !errors.Is(err, catalog.ErrNotEmpty) {
		t.Errorf("deleting Events with its folders: error = %v, want ErrNotEmpty", err)
	}
	if err := c.MakeDir(ctx, "Events", "2023", false); !errors.Is(err, catalog.ErrExists) {
		t.Errorf("refused delete: MakeDir(2023) error = %v, want ErrExists", err)
	}
	must(t, c.DeleteTree(ctx, "Events", true))
	must(t, c.CreateTree(ctx, "Events"))
	if err := c.MakeDir(ctx, "Events", "2023/Japan", false); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("recreated tree: MakeDir(2023/Japan) error = %v, want ErrNotFound", err)
	}
	must(t, c.MakeDir(ctx, "Events", "2023", false))
	if err := c.MakeDir(ctx, "Albums", "2023", false); !errors.Is(err, catalog.ErrExists) {
		t.Errorf("Albums:/2023 after deleting Events: error = %v, want ErrExists", err)
	}
}

// With parents, MakeDir makes what is missing on the way, and is fine with
// what exists.

func testMakeDirParents(t *testing.T, open Opener) {
	c := open(t)
	ctx := t.Context()
	must(t, c.CreateTree(ctx, "Events"))
	must(t, c.MakeDir(ctx, "Events", "2023", false))
	for _, p := range []string{"2023/Japan/Kyoto", "2023/Japan/Kyoto", "2023", ".", "2024/May"} {
		must(t, c.MakeDir(ctx, "Events", p, true))
	}
	for _, p := range []string{"2023/Japan", "2023/Japan/Kyoto", "2024", "2024/May"} {
		if err := c.MakeDir(ctx, "Events", p, false); !errors.Is(err, catalog.ErrExists) {
			t.Errorf("MakeDir(Events, %s) after -p: error = %v, want ErrExists", p, err)
		}
	}
	if err := c.MakeDir(ctx, "Nope", "2023", true); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("unknown tree: error = %v, want ErrNotFound", err)
	}
	if err := c.MakeDir(ctx, "Events", "2023/../x", true); !errors.Is(err, catalog.ErrInvalidName) {
		t.Errorf("2023/../x: error = %v, want ErrInvalidName", err)
	}
	// An empty tree can be deleted without force; a forced one is gone too.
	must(t, c.CreateTree(ctx, "Albums"))
	must(t, c.DeleteTree(ctx, "Albums", false))
	must(t, c.DeleteTree(ctx, "Events", true))
	if err := c.DeleteTree(ctx, "Events", true); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("deleting Events twice: error = %v, want ErrNotFound", err)
	}
}

// treeLines pages through the folder at p in tree, page nodes at a time.
func treeLines(t *testing.T, c catalog.Catalog, tree, p string, page int) []string {
	t.Helper()
	var got []string
	var after catalog.TreeCursor
	for {
		nodes, err := c.ListTree(t.Context(), tree, p, after, page)
		if err != nil {
			t.Fatalf("ListTree(%s, %s, page %d): %v", tree, p, page, err)
		}
		for _, n := range nodes {
			got = append(got, treeLine(n))
		}
		if len(nodes) < page {
			return got
		}
		last := nodes[len(nodes)-1]
		after = catalog.TreeCursor{Name: last.Path, ID: last.ID}
	}
}

func treeLine(n catalog.TreeEntry) string {
	line := fmt.Sprintf("%s %s %d %s", n.Kind, n.Path, n.Size, n.Source)
	if n.Missing {
		line += " missing"
	}
	return strings.TrimSpace(line)
}

func addToTree(t *testing.T, c catalog.Catalog, tree, dir, path string, merge bool, want catalog.AddStats) {
	t.Helper()
	got, err := c.AddToTree(t.Context(), tree, dir, path, merge)
	if err != nil || got != want {
		t.Fatalf("AddToTree(%s, %s, %s, %v) = %+v, %v; want %+v", tree, dir, path, merge, got, err, want)
	}
}

// Adding a disk folder copies it: a folder of the same name, holding its
// files and, in turn, its folders.

func testAddToTree(t *testing.T, open Opener) {
	c := open(t)
	ctx := t.Context()
	record(t, c, "/data", 1000, sample)
	record(t, c, "/other", 1000, tree{{"./", 0, t0}, {"a.txt", 5, t0}, {"photos", 7, t0}})
	record(t, c, "/links", 1000, tree{{"./", 0, t0}, {"d/", 0, t0}, {"d/f.txt", 1, t0}, {"d/y -> f.txt", 0, t0}, {"y -> d", 0, t0}})
	must(t, c.CreateTree(ctx, "Events"))
	must(t, c.MakeDir(ctx, "Events", "2023", false))
	addToTree(t, c, "Events", "2023", "/data/a.txt", false, catalog.AddStats{Files: 1})
	addToTree(t, c, "Events", "2023", "/data/photos", false, catalog.AddStats{Folders: 2, Files: 2})
	addToTree(t, c, "Events", ".", "/links/d", false, catalog.AddStats{Folders: 1, Files: 1, Links: 1})
	// Files of the same name, from elsewhere, sit next to each other and to
	// a folder.
	addToTree(t, c, "Events", "2023", "/other/a.txt", false, catalog.AddStats{Files: 1})
	addToTree(t, c, "Events", "2023", "/other/photos", false, catalog.AddStats{Files: 1})
	// What was copied is a folder like any other.
	addToTree(t, c, "Events", "2023/photos", "/data/zz.txt", false, catalog.AddStats{Files: 1})
	must(t, c.MakeDir(ctx, "Events", "2023/photos/2023/Kyoto", false))
	must(t, c.MakeDir(ctx, "Events", "2023/a.txt", false))

	for p, want := range map[string][]string{
		".": {"dir 2023 0", "dir d 0"},
		"2023": {"file a.txt 3 /data/a.txt", "file a.txt 5 /other/a.txt", "dir a.txt 0",
			"dir photos 0", "file photos 7 /other/photos"}, // same names in the order added
		"2023/photos":      {"dir 2023 0", "file z.txt 1 /data/photos/z.txt", "file zz.txt 2 /data/zz.txt"},
		"2023/photos/2023": {"dir Kyoto 0", "file img.jpg 100 /data/photos/2023/img.jpg"},
		"d":                {"file f.txt 1 /links/d/f.txt"},
	} {
		if got := treeLines(t, c, "Events", p, 1000); !slices.Equal(got, want) {
			t.Errorf("ListTree(Events, %s) = %q, want %q", p, got, want)
		}
	}

	for _, tt := range []struct {
		dir, path string
		want      error
	}{
		{"2023", "/data/a.txt", catalog.ErrExists},
		{"2023", "/data/photos", catalog.ErrExists},
		{"2023", "/data/nope", catalog.ErrNotFound},
		{"2023", "/elsewhere/a.txt", catalog.ErrNotFound},
		{".", "/links/y", catalog.ErrIsLink},
		{"2024", "/data/zz.txt", catalog.ErrNotFound},
		{"2023/photos/z.txt", "/data/zz.txt", catalog.ErrNotDir},
		{"2023/", "/data/zz.txt", catalog.ErrInvalidName},
	} {
		if _, err := c.AddToTree(ctx, "Events", tt.dir, tt.path, false); !errors.Is(err, tt.want) {
			t.Errorf("AddToTree(Events, %s, %s) error = %v, want %v", tt.dir, tt.path, err, tt.want)
		}
	}
	if _, err := c.AddToTree(ctx, "Nope", ".", "/data/a.txt", false); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("unknown tree: error = %v, want ErrNotFound", err)
	}
	// A folder of that name is there, even empty: the copy is refused.
	must(t, c.MakeDir(ctx, "Events", "2024/photos", true))
	if _, err := c.AddToTree(ctx, "Events", "2024", "/data/photos", false); !errors.Is(err, catalog.ErrExists) {
		t.Errorf("onto an empty folder: error = %v, want ErrExists", err)
	}

	// Merging adds what is new on disk and skips what is there.
	record(t, c, "/data", 1000, tree{
		{"./", 0, t0}, {"a.txt", 3, t0}, {"photos/", 0, t0}, {"photos/2023/", 0, t0}, {"photos/2023/img.jpg", 100, t0},
		{"photos/new.txt", 4, t0}, {"photos/z.txt", 1, t0}, {"zz.txt", 2, t0},
	})
	addToTree(t, c, "Events", "2023", "/data/photos", true, catalog.AddStats{Files: 1, Skipped: 2})
	addToTree(t, c, "Events", "2023", "/data/a.txt", true, catalog.AddStats{Skipped: 1})
	addToTree(t, c, "Events", ".", "/data", true, catalog.AddStats{Folders: 3, Files: 5})
	if got, want := treeLines(t, c, "Events", "2023/photos", 1000), []string{
		"dir 2023 0", "file new.txt 4 /data/photos/new.txt", "file z.txt 1 /data/photos/z.txt", "file zz.txt 2 /data/zz.txt",
	}; !slices.Equal(got, want) {
		t.Errorf("after merging: 2023/photos = %q, want %q", got, want)
	}

	// The root "/" has no name to give a folder.
	slash := open(t)
	record(t, slash, "/", 1000, tree{{"./", 0, t0}})
	must(t, slash.CreateTree(ctx, "Events"))
	if _, err := slash.AddToTree(ctx, "Events", ".", "/", false); !errors.Is(err, catalog.ErrInvalidName) {
		t.Errorf("adding /: error = %v, want ErrInvalidName", err)
	}
}

func testListTree(t *testing.T, open Opener) {
	c := open(t)
	ctx := t.Context()
	record(t, c, "/data", 1000, sample)
	record(t, c, "/other", 1000, tree{{"./", 0, t0}, {"a.txt", 5, t0}, {"b.txt", 6, t0}})
	must(t, c.CreateTree(ctx, "Events"))
	must(t, c.MakeDir(ctx, "Events", "2023/Japan", true))
	addToTree(t, c, "Events", "2023", "/data/a.txt", false, catalog.AddStats{Files: 1})
	addToTree(t, c, "Events", "2023", "/other/a.txt", false, catalog.AddStats{Files: 1})
	addToTree(t, c, "Events", "2023", "/other/b.txt", false, catalog.AddStats{Files: 1})
	must(t, c.MakeDir(ctx, "Events", "2023/a.txt", false))

	want := []string{"dir Japan 0", "file a.txt 3 /data/a.txt", "file a.txt 5 /other/a.txt", "dir a.txt 0", "file b.txt 6 /other/b.txt"}
	for _, page := range []int{1, 2, 3, 1000} {
		if got := treeLines(t, c, "Events", "2023", page); !slices.Equal(got, want) {
			t.Errorf("ListTree(Events, 2023, page %d) = %q, want %q", page, got, want)
		}
	}
	nodes, err := c.ListTree(ctx, "Events", "2023", catalog.TreeCursor{}, 10)
	must(t, err)
	ids := map[int64]bool{}
	for _, n := range nodes {
		ids[n.ID] = true
	}
	if len(ids) != len(want) || ids[0] {
		t.Errorf("node ids = %v, want %d distinct ones", ids, len(want))
	}

	for p, want := range map[string][]string{
		".":          {"dir . 0"},
		"2023/Japan": {"dir Japan 0"},
		"2023/a.txt": {"dir a.txt 0", "file a.txt 3 /data/a.txt", "file a.txt 5 /other/a.txt"}, // the folder first
		"2023/b.txt": {"file b.txt 6 /other/b.txt"},
	} {
		found, err := c.StatTree(ctx, "Events", p)
		var got []string
		for _, n := range found {
			got = append(got, treeLine(n))
			if n.ModTime.IsZero() || n.ID == 0 {
				t.Errorf("StatTree(Events, %s): %+v has no time or id", p, n)
			}
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("StatTree(Events, %s) = %q, %v; want %q", p, got, err, want)
		}
	}
	// Without the folder, the name stands for every file of that name.
	must(t, c.CreateTree(ctx, "Albums"))
	addToTree(t, c, "Albums", ".", "/data/a.txt", false, catalog.AddStats{Files: 1})
	addToTree(t, c, "Albums", ".", "/other/a.txt", false, catalog.AddStats{Files: 1})
	found, err := c.StatTree(ctx, "Albums", "a.txt")
	if err != nil || len(found) != 2 || found[0].Source != "/data/a.txt" || found[1].Source != "/other/a.txt" {
		t.Errorf("StatTree(Albums, a.txt) = %+v, %v; want both files, in the order added", found, err)
	}

	for _, tt := range []struct {
		p    string
		want error
	}{
		{"2023/b.txt", catalog.ErrNotDir},
		{"2023/b.txt/x", catalog.ErrNotDir},
		{"2023/nope", catalog.ErrNotFound},
		{"2023/nope/x", catalog.ErrNotFound},
		{"2023/", catalog.ErrInvalidName},
	} {
		if _, err := c.ListTree(ctx, "Events", tt.p, catalog.TreeCursor{}, 10); !errors.Is(err, tt.want) {
			t.Errorf("ListTree(Events, %s) error = %v, want %v", tt.p, err, tt.want)
		}
	}
	for _, p := range []string{"2023/nope", "2023/nope/x"} {
		if _, err := c.StatTree(ctx, "Events", p); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("StatTree(%s) error = %v, want ErrNotFound", p, err)
		}
	}
	if _, err := c.StatTree(ctx, "Nope", "."); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("StatTree of an unknown tree: error = %v, want ErrNotFound", err)
	}
	if _, err := c.ListTree(ctx, "Nope", ".", catalog.TreeCursor{}, 10); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("unknown tree: error = %v, want ErrNotFound", err)
	}
	if _, err := c.ListTree(ctx, "Events", ".", catalog.TreeCursor{}, 0); err == nil {
		t.Error("limit 0 succeeded")
	}

	// Gone from the disk: the node stays, marked missing.
	record(t, c, "/data", 1000, tree{{"./", 0, t0}, {"zz.txt", 2, t0}})
	if got, want := treeLines(t, c, "Events", "2023", 1), []string{"dir Japan 0",
		"file a.txt 3 /data/a.txt missing", "file a.txt 5 /other/a.txt", "dir a.txt 0", "file b.txt 6 /other/b.txt"}; !slices.Equal(got, want) {
		t.Errorf("after the rescan: 2023 = %q, want %q", got, want)
	}
}

// nodeID returns the id of the one node at p in tree.
func nodeID(t *testing.T, c catalog.Catalog, tree, p string) int64 {
	t.Helper()
	found, err := c.StatTree(t.Context(), tree, p)
	if err != nil || len(found) != 1 {
		t.Fatalf("StatTree(%s, %s) = %+v, %v; want one node", tree, p, found, err)
	}
	return found[0].ID
}

func testRemoveFromTree(t *testing.T, open Opener) {
	c := open(t)
	ctx := t.Context()
	record(t, c, "/data", 1000, sample)
	must(t, c.CreateTree(ctx, "Events"))
	must(t, c.CreateTree(ctx, "Albums"))
	must(t, c.MakeDir(ctx, "Events", "2023/Japan", true))
	addToTree(t, c, "Events", "2023", "/data/photos", false, catalog.AddStats{Folders: 2, Files: 2})
	addToTree(t, c, "Events", "2023", "/data/a.txt", false, catalog.AddStats{Files: 1})
	addToTree(t, c, "Albums", ".", "/data/a.txt", false, catalog.AddStats{Files: 1})

	must(t, c.RemoveFromTree(ctx, nodeID(t, c, "Events", "2023/a.txt"), false))
	must(t, c.RemoveFromTree(ctx, nodeID(t, c, "Events", "2023/Japan"), false))
	photos := nodeID(t, c, "Events", "2023/photos")
	if err := c.RemoveFromTree(ctx, photos, false); !errors.Is(err, catalog.ErrNotEmpty) {
		t.Errorf("a folder with files: error = %v, want ErrNotEmpty", err)
	}
	must(t, c.RemoveFromTree(ctx, photos, true))
	if got := treeLines(t, c, "Events", "2023", 1000); len(got) != 0 {
		t.Errorf("2023 = %q, want it empty", got)
	}
	if got := treeLines(t, c, "Albums", ".", 1000); !slices.Equal(got, []string{"file a.txt 3 /data/a.txt"}) {
		t.Errorf("Albums = %q, want its a.txt kept", got)
	}
	if got := listAll(t, c, "/data", 1000); len(got) != 3 {
		t.Errorf("/data = %q, want the disk's entries kept", got)
	}

	if err := c.RemoveFromTree(ctx, photos, true); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("removing twice: error = %v, want ErrNotFound", err)
	}
	if err := c.RemoveFromTree(ctx, nodeID(t, c, "Events", "."), true); !errors.Is(err, catalog.ErrIsTop) {
		t.Errorf("the top: error = %v, want ErrIsTop", err)
	}
}

func testMoveInTree(t *testing.T, open Opener) {
	c := open(t)
	ctx := t.Context()
	record(t, c, "/data", 1000, sample)
	record(t, c, "/other", 1000, tree{{"./", 0, t0}, {"a.txt", 5, t0}})
	must(t, c.CreateTree(ctx, "Events"))
	must(t, c.CreateTree(ctx, "Albums"))
	must(t, c.MakeDir(ctx, "Events", "2023/Japan", true))
	must(t, c.MakeDir(ctx, "Events", "2024", false))
	addToTree(t, c, "Events", "2023", "/data/photos", false, catalog.AddStats{Folders: 2, Files: 2})
	addToTree(t, c, "Events", "2023", "/data/a.txt", false, catalog.AddStats{Files: 1})
	addToTree(t, c, "Events", "2024", "/other/a.txt", false, catalog.AddStats{Files: 1})
	id := func(p string) int64 { return nodeID(t, c, "Events", p) }
	lists := func(when string, want map[string][]string) {
		t.Helper()
		for p, want := range want {
			if got := treeLines(t, c, "Events", p, 1000); !slices.Equal(got, want) {
				t.Errorf("%s: ListTree(Events, %s) = %q, want %q", when, p, got, want)
			}
		}
	}

	// A file joins one of the same name; a folder takes what it holds along.
	must(t, c.MoveInTree(ctx, id("2023/a.txt"), id("2024"), false))
	must(t, c.MoveInTree(ctx, id("2023/photos"), id("2023/Japan"), false))
	must(t, c.MoveInTree(ctx, id("2023/Japan"), id("2023"), false)) // already there
	// A file of the folder's name is no folder: no clash.
	addToTree(t, c, "Events", "2023/Japan", "/data/zz.txt", false, catalog.AddStats{Files: 1})
	must(t, c.MakeDir(ctx, "Events", "zz.txt", false))
	must(t, c.MoveInTree(ctx, id("zz.txt"), id("2023/Japan"), false))
	found, err := c.StatTree(ctx, "Events", "2023/Japan/zz.txt")
	if err != nil || len(found) != 2 || found[0].Source != "" || found[1].Source != "/data/zz.txt" {
		t.Fatalf("StatTree(2023/Japan/zz.txt) = %+v, %v; want the folder, then the file", found, err)
	}
	for _, n := range found {
		must(t, c.RemoveFromTree(ctx, n.ID, false))
	}
	lists("after the moves", map[string][]string{
		"2023":                   {"dir Japan 0"},
		"2023/Japan/photos":      {"dir 2023 0", "file z.txt 1 /data/photos/z.txt"},
		"2023/Japan/photos/2023": {"file img.jpg 100 /data/photos/2023/img.jpg"},
		"2024":                   {"file a.txt 3 /data/a.txt", "file a.txt 5 /other/a.txt"}, // by id: as added
	})

	for _, tt := range []struct {
		name     string
		node, to int64
		want     error
	}{
		{"into itself", id("2023"), id("2023"), catalog.ErrIntoItself},
		{"below itself", id("2023"), id("2023/Japan/photos/2023"), catalog.ErrIntoItself},
		{"the top", id("."), id("2024"), catalog.ErrIsTop},
		{"into a file", id("2023/Japan"), id("2023/Japan/photos/z.txt"), catalog.ErrNotDir},
		{"into another tree", id("2024"), nodeID(t, c, "Albums", "."), catalog.ErrOtherTree},
		{"an unknown node", 1 << 40, id("2024"), catalog.ErrNotFound},
		{"into an unknown node", id("2024"), 1 << 40, catalog.ErrNotFound},
	} {
		if err := c.MoveInTree(ctx, tt.node, tt.to, true); !errors.Is(err, tt.want) {
			t.Errorf("%s: error = %v, want %v", tt.name, err, tt.want)
		}
	}

	// Onto a folder of the same name, or the same file: refused, unless
	// merging. The file already there stays, the moved one is dropped.
	must(t, c.MakeDir(ctx, "Events", "2024/photos", false))
	addToTree(t, c, "Events", "2024/photos", "/data/photos/z.txt", false, catalog.AddStats{Files: 1})
	addToTree(t, c, "Events", "2023", "/data/a.txt", false, catalog.AddStats{Files: 1})
	photos, a := id("2023/Japan/photos"), id("2023/a.txt")
	for _, n := range []int64{photos, a} {
		if err := c.MoveInTree(ctx, n, id("2024"), false); !errors.Is(err, catalog.ErrExists) {
			t.Errorf("node %d onto its like: error = %v, want ErrExists", n, err)
		}
	}
	must(t, c.MoveInTree(ctx, photos, id("2024"), true))
	must(t, c.MoveInTree(ctx, a, id("2024"), true))
	lists("after merging", map[string][]string{
		"2023":             {"dir Japan 0"},
		"2023/Japan":       nil,
		"2024":             {"file a.txt 3 /data/a.txt", "file a.txt 5 /other/a.txt", "dir photos 0"},
		"2024/photos":      {"dir 2023 0", "file z.txt 1 /data/photos/z.txt"},
		"2024/photos/2023": {"file img.jpg 100 /data/photos/2023/img.jpg"},
	})
}

// A copy shares the entries of what it copies: one file, in several trees.

func testCopyInTree(t *testing.T, open Opener) {
	c := open(t)
	ctx := t.Context()
	record(t, c, "/data", 1000, sample)
	must(t, c.CreateTree(ctx, "Events"))
	must(t, c.CreateTree(ctx, "Albums"))
	must(t, c.MakeDir(ctx, "Events", "2023/Japan", true))
	addToTree(t, c, "Events", "2023", "/data/photos", false, catalog.AddStats{Folders: 2, Files: 2})
	addToTree(t, c, "Events", "2023", "/data/a.txt", false, catalog.AddStats{Files: 1})
	id := func(tree, p string) int64 { return nodeID(t, c, tree, p) }
	copyNode := func(node, to int64, merge bool, want catalog.AddStats) {
		t.Helper()
		got, err := c.CopyInTree(ctx, node, to, merge)
		if err != nil || got != want {
			t.Fatalf("CopyInTree(%d, %d, %v) = %+v, %v; want %+v", node, to, merge, got, err, want)
		}
	}

	copyNode(id("Events", "2023"), id("Albums", "."), false, catalog.AddStats{Folders: 4, Files: 3})
	copyNode(id("Events", "2023/a.txt"), id("Events", "2023/Japan"), false, catalog.AddStats{Files: 1})
	for _, tt := range []struct {
		tree, p string
		want    []string
	}{
		{"Albums", ".", []string{"dir 2023 0"}},
		{"Albums", "2023", []string{"dir Japan 0", "file a.txt 3 /data/a.txt", "dir photos 0"}},
		{"Albums", "2023/photos", []string{"dir 2023 0", "file z.txt 1 /data/photos/z.txt"}},
		{"Albums", "2023/photos/2023", []string{"file img.jpg 100 /data/photos/2023/img.jpg"}},
		{"Events", "2023", []string{"dir Japan 0", "file a.txt 3 /data/a.txt", "dir photos 0"}},
		{"Events", "2023/Japan", []string{"file a.txt 3 /data/a.txt"}},
	} {
		if got := treeLines(t, c, tt.tree, tt.p, 1000); !slices.Equal(got, tt.want) {
			t.Errorf("ListTree(%s, %s) = %q, want %q", tt.tree, tt.p, got, tt.want)
		}
	}

	// The copies are nodes of their own: removing one leaves the other.
	must(t, c.RemoveFromTree(ctx, id("Albums", "2023/photos"), true))
	if got := treeLines(t, c, "Events", "2023/photos", 1000); len(got) != 2 {
		t.Errorf("Events:/2023/photos = %q after removing the copy, want it kept", got)
	}

	must(t, c.MakeDir(ctx, "Events", "empty", false))
	must(t, c.MakeDir(ctx, "Albums", "empty", false))
	for _, tt := range []struct {
		name     string
		node, to int64
		want     error
	}{
		{"a folder already there", id("Events", "2023"), id("Albums", "."), catalog.ErrExists},
		{"an empty folder already there", id("Events", "empty"), id("Albums", "."), catalog.ErrExists},
		{"a file already there", id("Events", "2023/a.txt"), id("Albums", "2023"), catalog.ErrExists},
		{"onto itself", id("Events", "2023"), id("Events", "."), catalog.ErrExists},
		{"into itself", id("Events", "2023"), id("Events", "2023"), catalog.ErrIntoItself},
		{"below itself", id("Events", "2023"), id("Events", "2023/Japan"), catalog.ErrIntoItself},
		{"the top", id("Events", "."), id("Albums", "."), catalog.ErrIsTop},
		{"into a file", id("Events", "2023/Japan"), id("Events", "2023/a.txt"), catalog.ErrNotDir},
		{"an unknown node", 1 << 40, id("Albums", "."), catalog.ErrNotFound},
		{"into an unknown node", id("Events", "2023"), 1 << 40, catalog.ErrNotFound},
	} {
		if _, err := c.CopyInTree(ctx, tt.node, tt.to, false); !errors.Is(err, tt.want) {
			t.Errorf("%s: error = %v, want %v", tt.name, err, tt.want)
		}
	}

	// Merging brings in what Albums lacks (photos, removed, and Japan's
	// a.txt, copied in Events since), and skips the rest.
	copyNode(id("Events", "2023"), id("Albums", "."), true, catalog.AddStats{Folders: 2, Files: 3, Skipped: 1})
	copyNode(id("Events", "2023"), id("Events", "."), true, catalog.AddStats{Skipped: 4})
	if got := treeLines(t, c, "Albums", "2023/photos", 1000); len(got) != 2 {
		t.Errorf("Albums:/2023/photos = %q after merging, want it back", got)
	}
}
