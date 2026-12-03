package browse

import (
	"context"
	"fmt"
	"iter"

	"github.com/sandlayth/uvsh/internal/catalog"
)

// Missing yields the files scan found missing in root, fetching page files
// per query.
func Missing(ctx context.Context, cat catalog.Catalog, root string, scan int64, spec catalog.DuplicateSpec, page int) iter.Seq2[catalog.Missing, error] {
	return func(yield func(catalog.Missing, error) bool) {
		var after int64
		for {
			ms, err := cat.ListMissing(ctx, root, scan, spec, after, page)
			if err != nil {
				yield(catalog.Missing{}, err)
				return
			}
			for _, m := range ms {
				if !yield(m, nil) {
					return
				}
			}
			if len(ms) < page {
				return
			}
			after = ms[len(ms)-1].ID
		}
	}
}

// LastCompleteScan returns the id of root's newest complete scan: the last
// one that could mark files missing.
func LastCompleteScan(ctx context.Context, cat catalog.Catalog, root string, page int) (int64, error) {
	for s, err := range Scans(ctx, cat, root, page) {
		if err != nil {
			return 0, err
		}
		if s.Complete {
			return s.ID, nil
		}
	}
	return 0, fmt.Errorf("%s: no complete scan: %w", root, catalog.ErrNotFound)
}
