package index

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/digest"
)

type HashOptions struct {
	Algo      string
	Full      bool // hash whole files, not just their first bytes
	Workers   int  // files read at once
	BufSize   int  // bytes read at a time, per worker
	BatchSize int  // hashes written per transaction
	// OnSkip is told about each file that couldn't be hashed; the run goes on.
	OnSkip func(err error)
}

type HashReport struct {
	Root string
	Run  int64 // the run's id in the catalog's records
	catalog.HashStats
}

type hashResult struct {
	job    catalog.HashJob
	digest []byte
	err    error
}

// Hash hashes the files below dir, which must be in a registered root, that
// have no valid hash for opts yet. Once ctx is cancelled (Ctrl-C) it still
// records what was hashed, and returns ctx's error.
func Hash(ctx context.Context, cat catalog.Catalog, dir string, opts HashOptions) (HashReport, error) {
	if opts.Workers < 1 || opts.BatchSize < 1 {
		return HashReport{}, fmt.Errorf("workers %d, batch size %d: must be at least 1", opts.Workers, opts.BatchSize)
	}
	abs, err := realPath(dir)
	if err != nil {
		return HashReport{}, err
	}
	var root string
	if err := cat.Read(ctx, func(l catalog.Lookup) (err error) {
		root, _, err = catalog.FindRoot(ctx, l, abs)
		return err
	}); err != nil {
		return HashReport{}, err
	}
	prefix, err := filepath.Rel(root, abs)
	if err != nil {
		return HashReport{}, err
	}
	info, err := cat.Info(ctx)
	if err != nil {
		return HashReport{}, err
	}
	hashers := make([]*digest.Hasher, opts.Workers)
	for i := range hashers {
		if hashers[i], err = digest.New(opts.Algo, info.PartialSize, opts.Full, opts.BufSize); err != nil {
			return HashReport{}, err
		}
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return HashReport{}, err
	}
	defer r.Close()
	run, err := cat.BeginHashRun(ctx, root, catalog.HashRunOptions{Dir: prefix, Algo: opts.Algo, Full: opts.Full, Workers: opts.Workers})
	if err != nil {
		return HashReport{}, err
	}

	// A catalog error cancels everything with itself as the cause.
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	spec := catalog.HashSpec{Algo: opts.Algo, Full: opts.Full}
	jobs := make(chan catalog.HashJob, opts.Workers)
	results := make(chan hashResult, opts.Workers)

	go func() {
		defer close(jobs)
		var after int64
		for {
			page, err := cat.ListUnhashed(ctx, root, spec, after, opts.BatchSize)
			if err != nil {
				cancel(err)
				return
			}
			for _, j := range page {
				if !below(prefix, j.Path) {
					continue
				}
				select {
				case jobs <- j:
				case <-ctx.Done():
					return
				}
			}
			if len(page) < opts.BatchSize {
				return
			}
			after = page[len(page)-1].ID
		}
	}()

	var workers sync.WaitGroup
	for _, h := range hashers {
		workers.Go(func() {
			for j := range jobs {
				d, err := h.File(ctx, r, filepath.FromSlash(j.Path), j.Size, j.ModTime)
				select {
				case results <- hashResult{j, d, err}:
				case <-ctx.Done():
					return
				}
			}
		})
	}
	go func() {
		workers.Wait()
		close(results)
	}()

	rep := HashReport{Root: root, Run: run}
	batch := make([]catalog.Hash, 0, opts.BatchSize)
	// Writes go on after Ctrl-C: what was hashed is true and worth keeping.
	flush := func() error {
		if err := cat.RecordHashes(context.WithoutCancel(ctx), batch); err != nil {
			return err
		}
		rep.Hashed += len(batch)
		batch = batch[:0]
		return nil
	}
	var werr error
	for res := range results {
		switch {
		case werr != nil:
			// drain until the workers stop
		case res.err == nil:
			h := catalog.Hash{EntryID: res.job.ID, Algo: opts.Algo, Size: res.job.Size, ModTime: res.job.ModTime}
			// A partial hash of a file no longer than the partial size read it all.
			if opts.Full || res.job.Size <= info.PartialSize {
				h.FullDigest = res.digest
				rep.Bytes += res.job.Size
			} else {
				h.PartialDigest = res.digest
				rep.Bytes += info.PartialSize
			}
			if batch = append(batch, h); len(batch) == opts.BatchSize {
				if werr = flush(); werr != nil {
					cancel(werr)
				}
			}
		case ctx.Err() != nil:
			// cut short by the cancel, not the file's fault
		default:
			if errors.Is(res.err, digest.ErrChanged) {
				rep.Changed++
			} else {
				rep.Failed++
			}
			if opts.OnSkip != nil {
				opts.OnSkip(res.err)
			}
		}
	}
	if werr == nil && len(batch) > 0 {
		werr = flush()
	}
	err = werr
	if err == nil {
		err = context.Cause(ctx)
	}
	// Recorded even after Ctrl-C, like the hashes.
	if ferr := cat.FinishHashRun(context.WithoutCancel(ctx), run, err == nil, rep.HashStats); ferr != nil {
		err = errors.Join(err, ferr)
	}
	return rep, err
}

// below reports whether the slash-separated path p is dir or inside it,
// dir being a filepath relative to the same root.
func below(dir, p string) bool {
	if dir == "." {
		return true
	}
	d := filepath.ToSlash(dir)
	return p == d || strings.HasPrefix(p, d+"/")
}
