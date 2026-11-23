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

func runInit(ctx context.Context, args []string, stdout, stderr io.Writer) (err error) {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dsn := fs.String("db", "", "catalog `dsn`, as <backend>:<location> (required; backends: "+strings.Join(backend.Supported(), ", ")+")")
	partialSize := fs.Int64("partial-size", 0, "bytes a partial hash covers; only while nothing is hashed (0: keep)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: uvsh init -db dsn [-partial-size bytes]")
		fmt.Fprintln(stderr, "\nCreate the catalog if needed, upgrade its schema, and report its state.")
		fmt.Fprintln(stderr, "\nflags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errUsage
	}
	if *dsn == "" || fs.NArg() > 0 || *partialSize < 0 {
		fs.Usage()
		return errUsage
	}

	cat, err := backend.Open(ctx, *dsn)
	if err != nil {
		return err
	}

	defer func() { err = errors.Join(err, cat.Close()) }()

	if *partialSize > 0 {
		if err := cat.SetPartialSize(ctx, *partialSize); err != nil {
			return err
		}
	}
	info, err := cat.Info(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "catalog %s: schema v%d, partial hashes of %d bytes\n", *dsn, info.SchemaVersion, info.PartialSize)
	return nil
}
