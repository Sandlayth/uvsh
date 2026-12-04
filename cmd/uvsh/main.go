// Command uvsh is the Unified Virtual Storage Hub CLI.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

var errUsage = errors.New("usage error")

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("uvsh", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var level slog.Level
	fs.TextVar(&level, "log-level", slog.LevelInfo, "minimum log `level`: debug, info, warn or error")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: uvsh [-log-level level] <command> [args]")
		fmt.Fprintln(stderr, "\ncommands:")
		fmt.Fprintln(stderr, "  init              create or upgrade the catalog")
		fmt.Fprintln(stderr, "  scan              walk a directory and record it in the catalog")
		fmt.Fprintln(stderr, "  hash              hash the content of scanned files")
		fmt.Fprintln(stderr, "  find              list the files of the catalog with a given content")
		fmt.Fprintln(stderr, "  find-duplicates   list the files with the same content as a file")
		fmt.Fprintln(stderr, "  ls                list a directory from the catalog")
		fmt.Fprintln(stderr, "  list-scan-runs    list the scans of a root")
		fmt.Fprintln(stderr, "  list-hash-runs    list the hash runs of a root")
		fmt.Fprintln(stderr, "  missing           list what a scan found missing, and where its content is now")
		fmt.Fprintln(stderr, "  version           print build information")
		fmt.Fprintln(stderr, "\nflags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errUsage
	}

	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level}))

	if fs.NArg() == 0 {
		fs.Usage()
		return errUsage
	}
	cmd, cmdArgs := fs.Arg(0), fs.Args()[1:]
	logger.DebugContext(ctx, "dispatch", "command", cmd, "args", cmdArgs)

	switch cmd {
	case "init":
		return runInit(ctx, cmdArgs, stdout, stderr)
	case "scan":
		return runScan(ctx, cmdArgs, stdout, stderr, logger)
	case "hash":
		return runHash(ctx, cmdArgs, stderr, logger)
	case "find":
		return runFind(ctx, cmdArgs, stdout, stderr, logger)
	case "find-duplicates":
		return runFindDuplicates(ctx, cmdArgs, stdout, stderr, logger)
	case "missing":
		return runMissing(ctx, cmdArgs, stdout, stderr, logger)
	case "ls":
		return runLs(ctx, cmdArgs, stdout, stderr)
	case "list-hash-runs":
		return runListHashRuns(ctx, cmdArgs, stdout, stderr)
	case "list-scan-runs":
		return runListScanRuns(ctx, cmdArgs, stdout, stderr)
	case "version":
		return runVersion(stdout)
	default:
		fmt.Fprintf(stderr, "uvsh: unknown command %q\n", cmd)
		fs.Usage()
		return errUsage
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args, os.Stdout, os.Stderr)
	stop()

	switch {
	case err == nil:
		return
	case errors.Is(err, errUsage):
		os.Exit(2)
	default:
		fmt.Fprintln(os.Stderr, "uvsh:", err)
		os.Exit(1)
	}
}
