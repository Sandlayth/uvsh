package browse

import (
	"context"
	"iter"

	"github.com/sandlayth/uvsh/internal/catalog"
)

func FindDuplicates(ctx context.Context, cat catalog.Catalog, p string, spec catalog.DuplicateSpec, page int) iter.Seq2[catalog.Duplicate, error] {
	return func(yield func(catalog.Duplicate, error) bool) {
		var after int64
		for {
			dups, err := cat.FindDuplicates(ctx, p, spec, after, page)
			if err != nil {
				yield(catalog.Duplicate{}, err)
				return
			}
			for _, d := range dups {
				if !yield(d, nil) {
					return
				}
			}
			if len(dups) < page {
				return
			}
			after = dups[len(dups)-1].ID
		}
	}
}
