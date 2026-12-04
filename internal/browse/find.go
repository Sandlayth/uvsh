package browse

import (
	"context"
	"iter"

	"github.com/sandlayth/uvsh/internal/catalog"
)

// FindDigest yields the files whose valid full digest for algo is digest,
// fetching page files per query.
func FindDigest(ctx context.Context, cat catalog.Catalog, algo string, digest []byte, page int) iter.Seq2[catalog.Found, error] {
	return found(func(after int64) ([]catalog.Found, error) { return cat.FindDigest(ctx, algo, digest, after, page) }, page)
}

// FindName yields the entries whose name matches pattern, fetching page
// entries per query.
func FindName(ctx context.Context, cat catalog.Catalog, pattern string, page int) iter.Seq2[catalog.Found, error] {
	return found(func(after int64) ([]catalog.Found, error) { return cat.FindName(ctx, pattern, after, page) }, page)
}

// found pages through matches listed by increasing id.
func found(list func(after int64) ([]catalog.Found, error), page int) iter.Seq2[catalog.Found, error] {
	return func(yield func(catalog.Found, error) bool) {
		var after int64
		for {
			items, err := list(after)
			if err != nil {
				yield(catalog.Found{}, err)
				return
			}
			for _, f := range items {
				if !yield(f, nil) {
					return
				}
			}
			if len(items) < page {
				return
			}
			after = items[len(items)-1].ID
		}
	}
}
