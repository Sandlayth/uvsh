package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/sandlayth/uvsh/internal/catalog/backend"
)

func runTreeRm(ctx context.Context, args []string, stderr io.Writer) (err error) {
	fs := flag.NewFlagSet("tree rm", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dsn := fs.String("db", "", "catalog `dsn`, as <backend>:<location> (required; backends: "+strings.Join(backend.Supported(), ", ")+")")
	recursive := fs.Bool("r", false, "remove a folder with all it holds")
	id := fs.Int64("id", 0, "the node to remove, by its `id` as ls -ids shows it, instead of a path")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: uvsh tree rm -db dsn [-r] tree:/path")
		fmt.Fprintln(stderr, "       uvsh tree rm -db dsn [-r] -id n")
		fmt.Fprintln(stderr, "\nRemove a file or a folder from a tree. The disks and what the catalog knows of")
		fmt.Fprintln(stderr, "them are left as they are. A path that names several nodes lists them: pick one")
		fmt.Fprintln(stderr, "with -id.")
		fmt.Fprintln(stderr, "\nflags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errUsage
	}
	_, _, isTree := treePath(fs.Arg(0))
	if *dsn == "" || *id < 0 || (*id == 0 && (fs.NArg() != 1 || !isTree)) || (*id != 0 && fs.NArg() != 0) {
		fs.Usage()
		return errUsage
	}

	cat, err := backend.Open(ctx, *dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, cat.Close()) }()
	n, err := pickNode(ctx, cat, fs.Arg(0), *id, stderr)
	if err != nil {
		return err
	}
	return cat.RemoveFromTree(ctx, n, *recursive)
}
