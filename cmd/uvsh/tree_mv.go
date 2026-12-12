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

func runTreeMv(ctx context.Context, args []string, stderr io.Writer) (err error) {
	fs := flag.NewFlagSet("tree mv", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dsn := fs.String("db", "", "catalog `dsn`, as <backend>:<location> (required; backends: "+strings.Join(backend.Supported(), ", ")+")")
	force := fs.Bool("force", false, "merge a folder into the one of the same name there, and drop a file already there")
	id := fs.Int64("id", 0, "the node to move, by its `id` as ls -ids shows it, instead of a path")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: uvsh tree mv -db dsn [-force] tree:/path tree:/folder")
		fmt.Fprintln(stderr, "       uvsh tree mv -db dsn [-force] -id n tree:/folder")
		fmt.Fprintln(stderr, "\nMove a file or a folder into another folder of the same tree, under the same")
		fmt.Fprintln(stderr, "name. A folder of that name, or the same file, already there is refused, unless")
		fmt.Fprintln(stderr, "-force. A path that names several nodes lists them: pick one with -id.")
		fmt.Fprintln(stderr, "\nflags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errUsage
	}
	want := 2
	if *id != 0 {
		want = 1
	}
	ok := *dsn != "" && *id >= 0 && fs.NArg() == want
	for _, a := range fs.Args() {
		_, _, isTree := treePath(a)
		ok = ok && isTree
	}
	if !ok {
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
	to, err := folderNode(ctx, cat, fs.Arg(want-1))
	if err != nil {
		return err
	}
	return cat.MoveInTree(ctx, n, to, *force)
}
