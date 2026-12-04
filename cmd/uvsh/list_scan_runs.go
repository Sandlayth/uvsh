package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"strings"
	"time"

	"github.com/sandlayth/uvsh/internal/browse"
	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/catalog/backend"
)

func runListScanRuns(ctx context.Context, args []string, stdout, stderr io.Writer) (err error) {
	fs := flag.NewFlagSet("list-scan-runs", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dsn := fs.String("db", "", "catalog `dsn`, as <backend>:<location> (required; backends: "+strings.Join(backend.Supported(), ", ")+")")
	page := fs.Int("page", 1000, "scans fetched per catalog query")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: uvsh list-scan-runs -db dsn [-page n] [path]")
		fmt.Fprintln(stderr, "\nList the scans of the root holding path, or of every root, newest first.")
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
	for s, err := range browse.Scans(ctx, cat, root, *page) {
		if err != nil {
			return err
		}
		printScan(stdout, s)
	}
	return nil
}

// printScan writes one tab-separated line: id, start, duration, status,
// counts summed over kinds, root.
func printScan(w io.Writer, s catalog.Scan) {
	elapsed, status, counts := "-", "unfinished", "-"
	if !s.Finished.IsZero() {
		elapsed = s.Finished.Sub(s.Started).Round(time.Millisecond).String()
		status = "incomplete"
		if s.Complete {
			status = "complete"
		}
		written, unchanged := 0, 0
		for n := range maps.Values(s.Stats.Written) {
			written += n
		}
		for n := range maps.Values(s.Stats.Unchanged) {
			unchanged += n
		}
		counts = fmt.Sprintf("written=%d unchanged=%d missing=%d errors=%d", written, unchanged, s.Stats.Missing, s.Stats.Skipped)
	}
	fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\n", s.ID, s.Started.UTC().Format(time.RFC3339), elapsed, status, counts, quoteIfNeeded(s.Root))
}
