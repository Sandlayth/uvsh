package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/sandlayth/uvsh/internal/catalog/backend"
	"github.com/sandlayth/uvsh/internal/digest"
	"github.com/sandlayth/uvsh/internal/index"
)

func runHashRun(ctx context.Context, args []string, stderr io.Writer, logger *slog.Logger) (err error) {
	fs := flag.NewFlagSet("hash run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dsn := fs.String("db", "", "catalog `dsn`, as <backend>:<location> (required; backends: "+strings.Join(backend.Supported(), ", ")+")")
	full := fs.Bool("full", false, "hash whole files, not just their first bytes")
	algo := fs.String("algo", digest.Default, "hash `algorithm`: "+strings.Join(digest.Algorithms(), ", "))
	workers := fs.Int("workers", 1, "files read at once")
	buffer := fs.Int("buffer", 256<<10, "bytes read at a time, per worker")
	batch := fs.Int("batch", 1000, "hashes written per catalog transaction")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: uvsh hash run -db dsn [-full] [-algo name] [-workers n] [-buffer bytes] [-batch n] [dir]")
		fmt.Fprintln(stderr, "\nHash the scanned files below dir, or in every root, that have no hash yet or")
		fmt.Fprintln(stderr, "changed since theirs. Files that changed since the last scan are left for")
		fmt.Fprintln(stderr, "after the next one.")
		fmt.Fprintln(stderr, "\nflags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errUsage
	}
	if *dsn == "" || fs.NArg() > 1 || !slices.Contains(digest.Algorithms(), *algo) || *workers < 1 || *buffer < 1 || *batch < 1 {
		fs.Usage()
		return errUsage
	}

	cat, err := backend.Open(ctx, *dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, cat.Close()) }()

	dirs := fs.Args()
	if len(dirs) == 0 {
		roots, err := cat.Roots(ctx)
		if err != nil {
			return err
		}
		for _, r := range roots {
			dirs = append(dirs, r.Path)
		}
	}

	opts := index.HashOptions{
		Algo: *algo, Full: *full, Workers: *workers, BufSize: *buffer, BatchSize: *batch,
		OnSkip: func(err error) { logger.WarnContext(ctx, "skipped", "err", err) },
	}
	start := time.Now()
	var total index.HashReport
	for _, dir := range dirs {
		var rep index.HashReport
		rep, err = index.Hash(ctx, cat, dir, opts)
		total.Hashed += rep.Hashed
		total.Changed += rep.Changed
		total.Failed += rep.Failed
		total.Bytes += rep.Bytes
		if err != nil {
			break
		}
	}
	interrupted := err != nil && ctx.Err() != nil
	if err != nil && !interrupted {
		return err
	}

	attrs := []any{
		"hashed", total.Hashed,
		"changed", total.Changed,
		"errors", total.Failed,
		"bytes", total.Bytes,
		"elapsed", time.Since(start).Round(time.Millisecond),
	}
	if interrupted {
		logger.WarnContext(ctx, "hash interrupted", attrs...)
		return err
	}
	logger.InfoContext(ctx, "hash complete", attrs...)
	if total.Changed > 0 {
		logger.WarnContext(ctx, "some files changed since the last scan: scan run, then hash run again", "changed", total.Changed)
	}
	if total.Failed > 0 {
		return fmt.Errorf("hash finished with %d errors", total.Failed)
	}
	return nil
}
