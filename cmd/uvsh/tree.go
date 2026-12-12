package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/digest"
	"github.com/sandlayth/uvsh/internal/uvsh"
)

// treePath splits "name:/path" into a tree's name and a path below its top,
// as catalog.SplitTreePath takes it. ok is false for anything else: a disk
// path, which a folder named "foo:" can still be through "./foo:".
func treePath(s string) (tree, p string, ok bool) {
	tree, rest, ok := strings.Cut(s, ":")
	if !ok || catalog.CheckTreeName(tree) != nil {
		return "", "", false
	}
	if p = path.Clean("/" + rest)[1:]; p == "" {
		p = "."
	}
	return tree, p, true
}

var errAmbiguous = errors.New("names several nodes: pick one with -id")

// pickNode returns the node id, if set, or else the one node at arg, a tree
// path. When arg names several, it lists them on w, as ls -ids does, with
// each file's hash.
func pickNode(ctx context.Context, cat catalog.Catalog, arg string, id int64, w io.Writer) (int64, error) {
	if id != 0 {
		return id, nil
	}
	tree, p, _ := treePath(arg)
	found, err := cat.StatTree(ctx, tree, p)
	if err != nil {
		return 0, err
	}
	if len(found) == 1 {
		return found[0].ID, nil
	}
	for _, n := range found {
		hash := "-"
		if h, err := cat.HashOf(ctx, n.Source, digest.Default); err == nil && h.FullDigest != nil {
			hash = digest.Default + ":" + hex.EncodeToString(h.FullDigest)
		} else if err == nil {
			hash = digest.Default + ":partial:" + hex.EncodeToString(h.PartialDigest)
		}
		printEntry(w, n.Entry, fmt.Sprintf("%s\t%d\t%s", treeTags(n), n.ID, hash))
	}
	return 0, fmt.Errorf("%s: %w", arg, errAmbiguous)
}

// folderNode returns the id of the folder at arg, a tree path.
func folderNode(ctx context.Context, cat catalog.Catalog, arg string) (int64, error) {
	tree, p, _ := treePath(arg)
	found, err := cat.StatTree(ctx, tree, p)
	if err != nil {
		return 0, err
	}
	if found[0].Kind != uvsh.Dir {
		return 0, fmt.Errorf("%s: %w", arg, catalog.ErrNotDir)
	}
	return found[0].ID, nil
}

// nodeToFolder checks the arguments of tree mv and tree cp: the node, as a
// tree path unless id is set, then the folder.
func nodeToFolder(args []string, id int64) bool {
	want := 2
	if id != 0 {
		want = 1
	}
	if id < 0 || len(args) != want {
		return false
	}
	for _, a := range args {
		if _, _, ok := treePath(a); !ok {
			return false
		}
	}
	return true
}
