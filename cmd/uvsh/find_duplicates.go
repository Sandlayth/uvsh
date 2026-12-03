package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sandlayth/uvsh/internal/browse"
	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/catalog/backend"
	"github.com/sandlayth/uvsh/internal/digest"
)

func runFindDuplicates(ctx context.Context, args []string, stdout, stderr io.Writer, logger *slog.Logger) (err error) {
	fs := flag.NewFlagSet("find-duplicates", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dsn := fs.String("db", "", "catalog `dsn`, as <backend>:<location> (required; backends: "+strings.Join(backend.Supported(), ", ")+")")
	algo := fs.String("algo", digest.Default, "hash `algorithm`: "+strings.Join(digest.Algorithms(), ", "))
	sameName := fs.Bool("enforce-name-matching", false, "duplicates must have the same name too")
	page := fs.Int("page", 1000, "files fetched per catalog query")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: uvsh find-duplicates -db dsn [-algo name] [-enforce-name-matching] [-page n] path")
		fmt.Fprintln(stderr, "\nList the files of the catalog with the same content as the file at path, by")
		fmt.Fprintln(stderr, "its hash: same when it has a full hash, maybe when only its first bytes and")
		fmt.Fprintln(stderr, "size are known. internal ones are in the same root, external ones elsewhere.")
		fmt.Fprintln(stderr, "\nflags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errUsage
	}
	if *dsn == "" || fs.NArg() != 1 || !slices.Contains(digest.Algorithms(), *algo) || *page < 1 {
		fs.Usage()
		return errUsage
	}

	cat, err := backend.Open(ctx, *dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, cat.Close()) }()

	// No EvalSymlinks: the path is looked up in the catalog, never on disk.
	p, err := filepath.Abs(fs.Arg(0))
	if err != nil {
		return err
	}
	spec := catalog.DuplicateSpec{Algo: *algo, SameName: *sameName}
	if e, err := cat.Stat(ctx, p); err == nil && e.Size == 0 {
		logger.WarnContext(ctx, "empty file: no duplicates looked for", "path", p)
	}
	for d, err := range browse.FindDuplicates(ctx, cat, p, spec, *page) {
		if errors.Is(err, catalog.ErrNotHashed) {
			return fmt.Errorf("%w: run uvsh hash", err)
		}
		if err != nil {
			return err
		}
		level, where := "maybe", "external"
		if d.Same {
			level = "same"
		}
		if d.Internal {
			where = "internal"
		}
		fmt.Fprintf(stdout, "%s\t%s\t%s\n", level, where, quoteIfNeeded(d.Path))
	}
	return nil
}
