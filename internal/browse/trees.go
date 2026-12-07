package browse

import (
	"context"
	"iter"
	"math"
	"path"

	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/uvsh"
)

// ListTree is List for the folder at p in a virtual tree: it starts after
// every node named after.
func ListTree(ctx context.Context, cat catalog.Catalog, tree, p, after string, page int) iter.Seq2[catalog.TreeEntry, error] {
	return func(yield func(catalog.TreeEntry, error) bool) {
		cursor := catalog.TreeCursor{Name: after, ID: math.MaxInt64}
		for {
			nodes, err := cat.ListTree(ctx, tree, p, cursor, page)
			if err != nil {
				yield(catalog.TreeEntry{}, err)
				return
			}
			for _, n := range nodes {
				if !yield(n, nil) {
					return
				}
			}
			if len(nodes) < page {
				return
			}
			last := nodes[len(nodes)-1]
			cursor = catalog.TreeCursor{Name: last.Path, ID: last.ID}
		}
	}
}

// WalkTree is Tree for p in a virtual tree: the folder p names and all it
// holds, or else every file p names.
func WalkTree(ctx context.Context, cat catalog.Catalog, tree, p string, page int) iter.Seq2[catalog.TreeEntry, error] {
	return func(yield func(catalog.TreeEntry, error) bool) {
		found, err := cat.StatTree(ctx, tree, p)
		if err != nil {
			yield(catalog.TreeEntry{}, err)
			return
		}
		if found[0].Kind != uvsh.Dir {
			for _, n := range found {
				if !yield(n, nil) {
					return
				}
			}
			return
		}
		found[0].Path = "."
		if yield(found[0], nil) {
			walkBelow(ctx, cat, tree, p, ".", page, yield)
		}
	}
}

// walkBelow yields what the folder dir holds, with paths under rel. It
// returns false once the walk must stop.
func walkBelow(ctx context.Context, cat catalog.Catalog, tree, dir, rel string, page int, yield func(catalog.TreeEntry, error) bool) bool {
	for n, err := range ListTree(ctx, cat, tree, dir, "", page) {
		if err != nil {
			yield(n, err)
			return false
		}
		name := n.Path
		n.Path = path.Join(rel, name)
		if !yield(n, nil) {
			return false
		}
		if n.Kind == uvsh.Dir && !walkBelow(ctx, cat, tree, path.Join(dir, name), n.Path, page, yield) {
			return false
		}
	}
	return true
}
