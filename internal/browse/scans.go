package browse

import (
	"context"
	"iter"

	"github.com/sandlayth/uvsh/internal/catalog"
)

// Scans yields the scans of root, or of every root if it is "", newest
// first, fetching page scans per query.
func Scans(ctx context.Context, cat catalog.Catalog, root string, page int) iter.Seq2[catalog.Scan, error] {
	return func(yield func(catalog.Scan, error) bool) {
		var before int64
		for {
			scans, err := cat.Scans(ctx, root, before, page)
			if err != nil {
				yield(catalog.Scan{}, err)
				return
			}
			for _, s := range scans {
				if !yield(s, nil) {
					return
				}
			}
			if len(scans) < page {
				return
			}
			before = scans[len(scans)-1].ID
		}
	}
}
