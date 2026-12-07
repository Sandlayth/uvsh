package catalogtest

import (
	"errors"
	"slices"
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
