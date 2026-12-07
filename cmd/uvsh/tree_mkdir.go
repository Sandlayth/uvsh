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

func runTreeMkdir(ctx context.Context, args []string, stderr io.Writer) (err error) {
	fs := flag.NewFlagSet("tree mkdir", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dsn := fs.String("db", "", "catalog `dsn`, as <backend>:<location> (required; backends: "+strings.Join(backend.Supported(), ", ")+")")
	parents := fs.Bool("p", false, "make the missing parents too, and accept a folder that already exists")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: uvsh tree mkdir -db dsn [-p] tree:/path")
		fmt.Fprintln(stderr, "\nMake a folder in a tree. Its parent must already be a folder made there.")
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
	tree, p, ok := treePath(fs.Arg(0))
	if !ok {
		fs.Usage()
		return errUsage
	}

	cat, err := backend.Open(ctx, *dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, cat.Close()) }()
	return cat.MakeDir(ctx, tree, p, *parents)
}
