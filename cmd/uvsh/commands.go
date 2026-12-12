package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
)

// env is what every command runs with.
type env struct {
	stdout, stderr io.Writer
	logger         *slog.Logger
}

// command is a leaf, with run, or a group of subcommands.
type command struct {
	name, summary string
	run           func(ctx context.Context, args []string, e env) error
	subs          []command
}

var commands = []command{
	{name: "init", summary: "create or upgrade the catalog", run: func(ctx context.Context, args []string, e env) error {
		return runInit(ctx, args, e.stdout, e.stderr)
	}},
	{name: "scan", summary: "record directories in the catalog, and look back at past scans", subs: []command{
		{name: "run", summary: "walk a directory and record it in the catalog", run: func(ctx context.Context, args []string, e env) error {
			return runScanRun(ctx, args, e.stderr, e.logger)
		}},
		{name: "walk", summary: "walk a directory and print every entry, without a catalog", run: func(ctx context.Context, args []string, e env) error {
			return runScanWalk(ctx, args, e.stdout, e.stderr, e.logger)
		}},
		{name: "list", summary: "list the scans of a root", run: func(ctx context.Context, args []string, e env) error {
			return runScanList(ctx, args, e.stdout, e.stderr)
		}},
		{name: "missing", summary: "list what a scan found missing, and where its content is now", run: func(ctx context.Context, args []string, e env) error {
			return runScanMissing(ctx, args, e.stdout, e.stderr, e.logger)
		}},
	}},
	{name: "hash", summary: "hash the content of scanned files, and look back at past runs", subs: []command{
		{name: "run", summary: "hash the scanned files that have no hash yet", run: func(ctx context.Context, args []string, e env) error {
			return runHashRun(ctx, args, e.stderr, e.logger)
		}},
		{name: "list", summary: "list the hash runs of a root", run: func(ctx context.Context, args []string, e env) error {
			return runHashList(ctx, args, e.stdout, e.stderr)
		}},
	}},
	{name: "tree", summary: "make virtual trees of the files in the catalog", subs: []command{
		{name: "create", summary: "create an empty tree", run: func(ctx context.Context, args []string, e env) error {
			return runTreeCreate(ctx, args, e.stderr)
		}},
		{name: "delete", summary: "delete a tree and everything in it", run: func(ctx context.Context, args []string, e env) error {
			return runTreeDelete(ctx, args, e.stderr)
		}},
		{name: "mkdir", summary: "make a folder in a tree", run: func(ctx context.Context, args []string, e env) error {
			return runTreeMkdir(ctx, args, e.stderr)
		}},
		{name: "add", summary: "add files and folders of the catalog to a tree", run: func(ctx context.Context, args []string, e env) error {
			return runTreeAdd(ctx, args, e.stderr, e.logger)
		}},
		{name: "cp", summary: "copy a file or a folder into any tree", run: func(ctx context.Context, args []string, e env) error {
			return runTreeCp(ctx, args, e.stderr, e.logger)
		}},
		{name: "mv", summary: "move a file or a folder within a tree", run: func(ctx context.Context, args []string, e env) error {
			return runTreeMv(ctx, args, e.stderr)
		}},
		{name: "rm", summary: "remove a file or a folder from a tree", run: func(ctx context.Context, args []string, e env) error {
			return runTreeRm(ctx, args, e.stderr)
		}},
	}},
	{name: "ls", summary: "list a directory, or the roots and trees, from the catalog", run: func(ctx context.Context, args []string, e env) error {
		return runLs(ctx, args, e.stdout, e.stderr)
	}},
	{name: "find", summary: "list the entries of the catalog by content or name", run: func(ctx context.Context, args []string, e env) error {
		return runFind(ctx, args, e.stdout, e.stderr, e.logger)
	}},
	{name: "version", summary: "print build information", run: func(_ context.Context, _ []string, e env) error {
		return runVersion(e.stdout)
	}},
}

// dispatch runs the command of cmds that args name, path being the words
// that led there ("uvsh", "uvsh scan"). usage prints what path accepts.
func dispatch(ctx context.Context, path string, cmds []command, args []string, e env, usage func()) error {
	if len(args) == 0 {
		usage()
		return errUsage
	}
	switch args[0] {
	case "-h", "-help", "--help":
		usage()
		return nil
	}
	for _, c := range cmds {
		if c.name != args[0] {
			continue
		}
		e.logger.DebugContext(ctx, "dispatch", "command", path+" "+c.name, "args", args[1:])
		if c.run != nil {
			return c.run(ctx, args[1:], e)
		}
		sub := path + " " + c.name
		return dispatch(ctx, sub, c.subs, args[1:], e, func() {
			fmt.Fprintf(e.stderr, "usage: %s <command> [args]\n", sub)
			printCommands(e.stderr, c.subs)
		})
	}
	fmt.Fprintf(e.stderr, "%s: unknown command %q\n", path, args[0])
	usage()
	return errUsage
}

// printCommands lists cmds with their summaries, aligned.
func printCommands(w io.Writer, cmds []command) {
	width := 0
	for _, c := range cmds {
		width = max(width, len(c.name))
	}
	fmt.Fprintln(w, "\ncommands:")
	for _, c := range cmds {
		fmt.Fprintf(w, "  %-*s  %s\n", width, c.name, c.summary)
	}
}
