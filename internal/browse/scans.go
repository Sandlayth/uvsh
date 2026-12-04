package browse

import (
	"context"
	"iter"

	"github.com/sandlayth/uvsh/internal/catalog"
)

// Scans yields the scans of root, or of every root if it is "", newest
// first, fetching page scans per query.
func Scans(ctx context.Context, cat catalog.Catalog, root string, page int) iter.Seq2[catalog.Scan, error] {
	return newestFirst(func(before int64) ([]catalog.Scan, error) { return cat.Scans(ctx, root, before, page) },
		func(s catalog.Scan) int64 { return s.ID }, page)
}

// HashRuns yields the hash runs of root, or of every root if it is "", newest
// first, fetching page runs per query.
func HashRuns(ctx context.Context, cat catalog.Catalog, root string, page int) iter.Seq2[catalog.HashRun, error] {
	return newestFirst(func(before int64) ([]catalog.HashRun, error) { return cat.HashRuns(ctx, root, before, page) },
		func(h catalog.HashRun) int64 { return h.ID }, page)
}

// newestFirst pages through records listed by decreasing id.
func newestFirst[T any](list func(before int64) ([]T, error), id func(T) int64, page int) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var before int64
		for {
			items, err := list(before)
			if err != nil {
				var zero T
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
			before = id(items[len(items)-1])
		}
	}
}
