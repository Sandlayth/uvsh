package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/sandlayth/uvsh/internal/browse"
	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/catalog/backend"
)

func runListHashRuns(ctx context.Context, args []string, stdout, stderr io.Writer) (err error) {
	fs := flag.NewFlagSet("list-hash-runs", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dsn := fs.String("db", "", "catalog `dsn`, as <backend>:<location> (required; backends: "+strings.Join(backend.Supported(), ", ")+")")
	page := fs.Int("page", 1000, "runs fetched per catalog query")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: uvsh list-hash-runs -db dsn [-page n] [path]")
		fmt.Fprintln(stderr, "\nList the hash runs of the root holding path, or of every root, newest first.")
		fmt.Fprintln(stderr, "\nflags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errUsage
	}
	if *dsn == "" || fs.NArg() > 1 || *page < 1 {
		fs.Usage()
		return errUsage
	}

	cat, err := backend.Open(ctx, *dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, cat.Close()) }()

	var root string
	if fs.NArg() == 1 {
		// No EvalSymlinks: the path is looked up in the catalog, never on disk.
		abs, err := filepath.Abs(fs.Arg(0))
		if err != nil {
			return err
		}
		if err := cat.Read(ctx, func(l catalog.Lookup) (err error) {
			root, _, err = catalog.FindRoot(ctx, l, abs)
			return err
		}); err != nil {
			return err
		}
	}
	for h, err := range browse.HashRuns(ctx, cat, root, *page) {
		if err != nil {
			return err
		}
		printHashRun(stdout, h)
	}
	return nil
}

// printHashRun writes one tab-separated line: id, start, duration, status,
// options, counts, dir, root.
func printHashRun(w io.Writer, h catalog.HashRun) {
	elapsed, status := runEnd(h.Started, h.Finished, h.Complete)
	level := "partial"
	if h.Options.Full {
		level = "full"
	}
	counts := "-"
	if !h.Finished.IsZero() {
		counts = fmt.Sprintf("hashed=%d changed=%d errors=%d bytes=%d", h.Stats.Hashed, h.Stats.Changed, h.Stats.Failed, h.Stats.Bytes)
	}
	fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s %s workers=%d\t%s\t%s\t%s\n", h.ID, h.Started.UTC().Format(time.RFC3339), elapsed, status,
		h.Options.Algo, level, h.Options.Workers, counts, quoteIfNeeded(h.Options.Dir), quoteIfNeeded(h.Root))
}
