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
	"github.com/sandlayth/uvsh/internal/catalog/backend"
	"github.com/sandlayth/uvsh/internal/digest"
)

func runFind(ctx context.Context, args []string, stdout, stderr io.Writer, logger *slog.Logger) (err error) {
	fs := flag.NewFlagSet("find", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dsn := fs.String("db", "", "catalog `dsn`, as <backend>:<location> (required; backends: "+strings.Join(backend.Supported(), ", ")+")")
	hash := fs.String("hash", "", "files whose whole content has this hex `digest`, as sha1sum prints it")
	name := fs.String("name", "", "entries whose name matches `pattern`, in the syntax of scan excludes")
	algo := fs.String("algo", digest.Default, "hash `algorithm` of -hash: "+strings.Join(digest.Algorithms(), ", "))
	page := fs.Int("page", 1000, "files fetched per catalog query")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: uvsh find -db dsn [-hash digest [-algo name]] [-name pattern] [-page n]")
		fmt.Fprintln(stderr, "\nList the entries of the catalog that match every criterion given, one absolute")
		fmt.Fprintln(stderr, "path per line.")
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
		(*hash == "" && *name == "") || (*hash != "" && (hexErr != nil || len(want) != digest.Size(*algo))) || nameErr != nil {
		fs.Usage()
		return errUsage
	}

	cat, err := backend.Open(ctx, *dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, cat.Close()) }()

	if *hash == "" {
		for f, err := range browse.FindName(ctx, cat, *name, *page) {
			if err != nil {
				return err
			}
			fmt.Fprintln(stdout, quoteIfNeeded(f.Path))
		}
		return nil
	}
	// A digest matches few files: their names are checked here.
	for f, err := range browse.FindDigest(ctx, cat, *algo, want, *page) {
		if err != nil {
			return err
		}
		if ok, _ := path.Match(*name, filepath.Base(f.Path)); *name == "" || ok {
			fmt.Fprintln(stdout, quoteIfNeeded(f.Path))
		}
	}
	n, err := cat.CountUnconfirmed(ctx, *algo)
	if err != nil {
		return err
	}
	if n > 0 {
		logger.WarnContext(ctx, "files without a full hash weren't compared: hash -full to include them", "algo", *algo, "files", n)
	}
	return nil
}
