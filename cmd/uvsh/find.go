package main

import (
	"context"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sandlayth/uvsh/internal/browse"
	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/catalog/backend"
	"github.com/sandlayth/uvsh/internal/digest"
)

func runFind(ctx context.Context, args []string, stdout, stderr io.Writer, logger *slog.Logger) (err error) {
	fs := flag.NewFlagSet("find", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dsn := fs.String("db", "", "catalog `dsn`, as <backend>:<location> (required; backends: "+strings.Join(backend.Supported(), ", ")+")")
	hash := fs.String("hash", "", "files whose whole content has this hex `digest`, as sha1sum prints it")
	dups := fs.String("duplicates", "", "files with the same content as the file at `path`, each after its level and place")
	name := fs.String("name", "", "entries whose name matches `pattern`, in the syntax of scan excludes")
	algo := fs.String("algo", digest.Default, "hash `algorithm` of -hash and -duplicates: "+strings.Join(digest.Algorithms(), ", "))
	page := fs.Int("page", 1000, "entries fetched per catalog query")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: uvsh find -db dsn [-hash digest | -duplicates path] [-name pattern] [-algo name] [-page n]")
		fmt.Fprintln(stderr, "\nList the entries of the catalog that match every criterion given, one absolute")
		fmt.Fprintln(stderr, "path per line. With -duplicates, each line starts with the level (same: full")
		fmt.Fprintln(stderr, "digests match; maybe: only the size and first bytes) and the place (internal:")
		fmt.Fprintln(stderr, "the same root as path; external: another one).")
		fmt.Fprintln(stderr, "\nflags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errUsage
	}
	want, hexErr := hex.DecodeString(*hash)
	_, nameErr := path.Match(*name, "")
	if *dsn == "" || fs.NArg() > 0 || !slices.Contains(digest.Algorithms(), *algo) || *page < 1 ||
		(*hash == "" && *dups == "" && *name == "") || (*hash != "" && *dups != "") ||
		(*hash != "" && (hexErr != nil || len(want) != digest.Size(*algo))) || nameErr != nil {
		fs.Usage()
		return errUsage
	}

	cat, err := backend.Open(ctx, *dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, cat.Close()) }()

	// The content criteria match few files: their names are checked here.
	named := func(p string) bool {
		ok, _ := path.Match(*name, filepath.Base(p))
		return *name == "" || ok
	}
	switch {
	case *dups != "":
		return findDuplicates(ctx, cat, *dups, *algo, *page, named, stdout, logger)
	case *hash != "":
		for f, err := range browse.FindDigest(ctx, cat, *algo, want, *page) {
			if err != nil {
				return err
			}
			if named(f.Path) {
				fmt.Fprintln(stdout, quoteIfNeeded(f.Path))
			}
		}
		n, err := cat.CountUnconfirmed(ctx, *algo)
		if err != nil {
			return err
		}
		if n > 0 {
			logger.WarnContext(ctx, "files without a full hash weren't compared: hash run -full to include them", "algo", *algo, "files", n)
		}
		return nil
	}
	for f, err := range browse.FindName(ctx, cat, *name, *page) {
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, quoteIfNeeded(f.Path))
	}
	return nil
}

// findDuplicates prints the duplicates of the file at p whose names pass
// named, each after its level and place.
func findDuplicates(ctx context.Context, cat catalog.Catalog, p, algo string, page int, named func(string) bool, stdout io.Writer, logger *slog.Logger) error {
	// No EvalSymlinks: the path is looked up in the catalog, never on disk.
	p, err := filepath.Abs(p)
	if err != nil {
		return err
	}
	if e, err := cat.Stat(ctx, p); err == nil && e.Size == 0 {
		logger.WarnContext(ctx, "empty file: no duplicates looked for", "path", p)
	}
	for d, err := range browse.FindDuplicates(ctx, cat, p, catalog.DuplicateSpec{Algo: algo}, page) {
		if errors.Is(err, catalog.ErrNotHashed) {
			return fmt.Errorf("%w: run uvsh hash run", err)
		}
		if err != nil {
			return err
		}
		if !named(d.Path) {
			continue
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
