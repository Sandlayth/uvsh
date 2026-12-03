package browse

import (
	"context"
	"fmt"
	"iter"
	"path/filepath"
	"strings"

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

// MissingBelow yields the files still missing at or below p, an absolute
// path that may be missing itself, that the complete scans with ids from
// since on found missing: the newest scan's first. Each scan is one indexed
// query, so the cost follows how much is missing, not the tree's size.
func MissingBelow(ctx context.Context, cat catalog.Catalog, p string, since int64, spec catalog.DuplicateSpec, page int) iter.Seq2[catalog.Missing, error] {
	return func(yield func(catalog.Missing, error) bool) {
		var root string
		if err := cat.Read(ctx, func(l catalog.Lookup) (err error) {
			root, _, err = catalog.FindRoot(ctx, l, p)
			return err
		}); err != nil {
			yield(catalog.Missing{}, err)
			return
		}
		for s, err := range Scans(ctx, cat, root, page) {
			if err != nil {
				yield(catalog.Missing{}, err)
				return
			}
			if s.ID < since {
				return
			}
			if !s.Complete {
				continue
			}
			for m, err := range Missing(ctx, cat, root, s.ID, spec, page) {
				if err != nil {
					yield(m, err)
					return
				}
				if within(p, m.Path) && !yield(m, nil) {
					return
				}
			}
		}
	}
}

// within reports whether path is dir or below it.
func within(dir, path string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}
