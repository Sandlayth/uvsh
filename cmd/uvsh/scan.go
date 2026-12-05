package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/sandlayth/uvsh/internal/index"
	"github.com/sandlayth/uvsh/internal/scan"
	"github.com/sandlayth/uvsh/internal/uvsh"
)

// What scan run and scan walk share: the excludes they read and the summary
// they log.

// excludesFlag adds -exclude-from to fs. Its result reads the patterns of the
// file named, if any, once fs is parsed.
func excludesFlag(fs *flag.FlagSet) func() ([]string, error) {
	from := fs.String("exclude-from", "", "read exclude patterns from `file`")
	return func() ([]string, error) {
		if *from == "" {
			return nil, nil
		}
		f, err := os.Open(*from)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		excludes, err := scan.ReadExcludes(f)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", *from, err)
		}
		return excludes, nil
	}
}

// endScan logs how a walk that began at start ended, with extra counts after
// what every walk reports, and returns the error the command ends with.
func endScan(ctx context.Context, logger *slog.Logger, rep index.Report, err error, start time.Time, extra ...any) error {
	interrupted := err != nil && ctx.Err() != nil
	if err != nil && !interrupted {
		return err
	}
	attrs := append([]any{
		"dirs", rep.Seen[uvsh.Dir],
		"files", rep.Seen[uvsh.File],
		"links", rep.Seen[uvsh.Link],
		"other", rep.Seen[uvsh.Other],
		"errors", rep.Skipped,
	}, extra...)
	attrs = append(attrs, "elapsed", time.Since(start).Round(time.Millisecond))
	if interrupted {
		logger.WarnContext(ctx, "scan interrupted", attrs...)
		return err
	}
	logger.InfoContext(ctx, "scan complete", attrs...)
	if rep.Skipped > 0 {
		return fmt.Errorf("scan finished with %d errors", rep.Skipped)
	}
	return nil
}
