// Package browse reads what a catalog holds: listings, whole trees, and what
// links resolve to. It only uses the catalog.Catalog interface.
package browse

import (
	"context"
	"iter"
	"path"
	"path/filepath"

	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/uvsh"
)

func List(ctx context.Context, cat catalog.Catalog, p, after string, page int) iter.Seq2[uvsh.Entry, error] {
	return plain(ctx, cat).pages(p, after, page)
}

func ListDups(ctx context.Context, cat catalog.Catalog, p string, spec catalog.DuplicateSpec, after string, page int) iter.Seq2[catalog.DupEntry, error] {
	return withDups(ctx, cat, spec).pages(p, after, page)
}

// Tree yields the entry at p and, for a dir, everything below it, in the
// order scan.Walk visits a disk: each dir right before its contents, names in
// byte order. Paths are relative to p, which is ".". Each open dir holds one
// page, so memory follows the tree's depth, not its size.

func Tree(ctx context.Context, cat catalog.Catalog, p string, page int) iter.Seq2[uvsh.Entry, error] {
	return plain(ctx, cat).tree(p, page)
}

// TreeDups is Tree with each file's duplicate counts.
func TreeDups(ctx context.Context, cat catalog.Catalog, p string, spec catalog.DuplicateSpec, page int) iter.Seq2[catalog.DupEntry, error] {
	return withDups(ctx, cat, spec).tree(p, page)
}

// source reads catalog entries as T, each holding a uvsh.Entry.
type source[T any] struct {
	stat  func(p string) (T, error)
	list  func(dir, after string, n int) ([]T, error)
	entry func(*T) *uvsh.Entry
}

func plain(ctx context.Context, cat catalog.Catalog) source[uvsh.Entry] {
	return source[uvsh.Entry]{
		stat:  func(p string) (uvsh.Entry, error) { return cat.Stat(ctx, p) },
		list:  func(dir, after string, n int) ([]uvsh.Entry, error) { return cat.List(ctx, dir, after, n) },
		entry: func(e *uvsh.Entry) *uvsh.Entry { return e },
	}
}

func withDups(ctx context.Context, cat catalog.Catalog, spec catalog.DuplicateSpec) source[catalog.DupEntry] {
	return source[catalog.DupEntry]{
		stat: func(p string) (catalog.DupEntry, error) { return cat.StatDups(ctx, p, spec) },
		list: func(dir, after string, n int) ([]catalog.DupEntry, error) {
			return cat.ListDups(ctx, dir, spec, after, n)
		},
		entry: func(e *catalog.DupEntry) *uvsh.Entry { return &e.Entry },
	}
}

func (s source[T]) pages(p, after string, page int) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var zero T
		for {
			items, err := s.list(p, after, page)
			if err != nil {
				yield(zero, err)
				return
			}
			for _, it := range items {
				if !yield(it, nil) {
					return
				}
			}
			if len(items) < page {
				return
			}
			after = s.entry(&items[len(items)-1]).Path
		}
	}
}

func (s source[T]) tree(p string, page int) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		top, err := s.stat(p)
		if err != nil {
			yield(top, err)
			return
		}
		if s.entry(&top).Kind != uvsh.Dir {
			yield(top, nil)
			return
		}
		s.entry(&top).Path = "."
		if yield(top, nil) {
			s.below(p, ".", page, yield)
		}
	}
}

// below yields what is under dir, with paths under rel. It returns false
// once the walk must stop: yield returned false, or after yielding an error.

func (s source[T]) below(dir, rel string, page int, yield func(T, error) bool) bool {
	for it, err := range s.pages(dir, "", page) {
		if err != nil {
			yield(it, err)
			return false
		}
		e := s.entry(&it)
		name := e.Path
		e.Path = path.Join(rel, name)
		if !yield(it, nil) {
			return false
		}
		if e.Kind == uvsh.Dir && !s.below(filepath.Join(dir, name), e.Path, page, yield) {
			return false
		}
	}
	return true
}
