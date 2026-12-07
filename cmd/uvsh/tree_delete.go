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

func runTreeDelete(ctx context.Context, args []string, stderr io.Writer) (err error) {
	fs := flag.NewFlagSet("tree delete", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dsn := fs.String("db", "", "catalog `dsn`, as <backend>:<location> (required; backends: "+strings.Join(backend.Supported(), ", ")+")")
	force := fs.Bool("force", false, "delete the tree even if it holds folders or files")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: uvsh tree delete -db dsn [-force] name")
		fmt.Fprintln(stderr, "\nDelete a tree. One that holds folders or files needs -force, and goes with")
		fmt.Fprintln(stderr, "everything in it. The disks and what the catalog knows of them are left as")
		fmt.Fprintln(stderr, "they are.")
		fmt.Fprintln(stderr, "\nflags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errUsage
	}
	if *dsn == "" || fs.NArg() != 1 {
		fs.Usage()
		return errUsage
	}

	cat, err := backend.Open(ctx, *dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, cat.Close()) }()
	return cat.DeleteTree(ctx, fs.Arg(0), *force)
}
