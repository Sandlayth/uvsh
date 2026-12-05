package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/sandlayth/uvsh/internal/catalog/backend"
	"github.com/sandlayth/uvsh/internal/index"
	"github.com/sandlayth/uvsh/internal/uvsh"
)

func runScanRun(ctx context.Context, args []string, stderr io.Writer, logger *slog.Logger) (err error) {
	fs := flag.NewFlagSet("scan run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dsn := fs.String("db", "", "catalog `dsn`, as <backend>:<location> (required; backends: "+strings.Join(backend.Supported(), ", ")+")")
	batch := fs.Int("batch", 1000, "entries written per catalog transaction")
	excludes := excludesFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: uvsh scan run -db dsn [-batch n] [-exclude-from file] dir")
		fmt.Fprintln(stderr, "\nWalk dir without following symlinks and record its directories, files and")
		fmt.Fprintln(stderr, "symlinks in the catalog.")
		fmt.Fprintln(stderr, "\nflags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errUsage
	}
	if *dsn == "" || fs.NArg() != 1 || *batch < 1 {
		fs.Usage()
		return errUsage
	}
	opts := index.Options{
		BatchSize: *batch,
		OnSkip:    func(err error) { logger.WarnContext(ctx, "skipped", "err", err) },
	}
	if opts.Exclude, err = excludes(); err != nil {
		return err
	}

	cat, err := backend.Open(ctx, *dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, cat.Close()) }()
	start := time.Now()
	rep, err := index.Record(ctx, cat, fs.Arg(0), opts)
	var written []any
	for _, k := range []uvsh.Kind{uvsh.Dir, uvsh.File, uvsh.Link} {
		written = append(written, string(k)+"s_written", rep.Stats.Written[k], string(k)+"s_unchanged", rep.Stats.Unchanged[k])
	}
	return endScan(ctx, logger, rep, err, start, append(written, "missing", rep.Stats.Missing, "batches", rep.Stats.Batches)...)
}
