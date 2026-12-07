package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/sandlayth/uvsh/internal/catalog/backend"
)

func runTreeAdd(ctx context.Context, args []string, stderr io.Writer, logger *slog.Logger) (err error) {
	fs := flag.NewFlagSet("tree add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dsn := fs.String("db", "", "catalog `dsn`, as <backend>:<location> (required; backends: "+strings.Join(backend.Supported(), ", ")+")")
	force := fs.Bool("force", false, "merge a folder into the one already there, and skip the files already in it")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: uvsh tree add -db dsn [-force] tree:/folder path...")
		fmt.Fprintln(stderr, "\nAdd files of the catalog to a folder of a tree, under their names on disk. A")
		fmt.Fprintln(stderr, "folder is copied: a folder of the same name, holding its files and folders.")
		fmt.Fprintln(stderr, "Symlinks are left out. Adding what is already there fails, unless -force.")
		fmt.Fprintln(stderr, "\nflags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errUsage
	}
	if *dsn == "" || fs.NArg() < 2 {
		fs.Usage()
		return errUsage
	}
	tree, dir, ok := treePath(fs.Arg(0))
	if !ok {
		fs.Usage()
		return errUsage
	}

	cat, err := backend.Open(ctx, *dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, cat.Close()) }()
	for _, p := range fs.Args()[1:] {
		// No EvalSymlinks: the path is looked up in the catalog, never on disk.
		abs, err := filepath.Abs(p)
		if err != nil {
			return err
		}
		stats, err := cat.AddToTree(ctx, tree, dir, abs, *force)
		if err != nil {
			return err
		}
		logger.InfoContext(ctx, "added", "path", abs, "folders", stats.Folders, "files", stats.Files,
			"skipped", stats.Skipped, "links_left_out", stats.Links)
	}
	return nil
}
