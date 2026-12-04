package main

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/uvsh"
)

func TestListScanRunsUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "list-scan-runs"}, wantErr: errUsage, wantStderr: "usage: uvsh list-scan-runs"},
		{name: "rejects page below 1", args: []string{"uvsh", "list-scan-runs", "-db", "sqlite:x.db", "-page", "0"}, wantErr: errUsage, wantStderr: "usage: uvsh list-scan-runs"},
		{name: "rejects two paths", args: []string{"uvsh", "list-scan-runs", "-db", "sqlite:x.db", "/a", "/b"}, wantErr: errUsage, wantStderr: "usage: uvsh list-scan-runs"},
		{name: "help", args: []string{"uvsh", "list-scan-runs", "-h"}, wantStderr: "usage: uvsh list-scan-runs"},
	})
}

func TestListScanRuns(t *testing.T) {
	root, dsn := scannedTree(t)
	var stdout, stderr bytes.Buffer
	if err := run(t.Context(), []string{"uvsh", "scan", "-db", dsn, root}, &stdout, &stderr); err != nil {
		t.Fatalf("rescan: %v, stderr = %q", err, stderr.String())
	}
	scans := func(args ...string) (string, error) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		err := run(t.Context(), append([]string{"uvsh", "list-scan-runs", "-db", dsn, "-page", "1"}, args...), &stdout, &stderr)
		return stdout.String(), err
	}

	out, err := scans(filepath.Join(root, "sub"))
	must(t, err)
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	want := []struct{ id, counts string }{
		{"2", "written=0 unchanged=7 missing=0 errors=0"},
		{"1", "written=7 unchanged=0 missing=0 errors=0"},
	}
	if len(lines) != len(want) {
		t.Fatalf("scans of sub:\n%s\nwant %d lines", out, len(want))
	}
	for i, w := range want {
		f := strings.Split(lines[i], "\t")
		if len(f) != 6 || f[0] != w.id || f[3] != "complete" || f[4] != w.counts || f[5] != root {
			t.Errorf("line %d = %q, want scan %s, complete, %s, %s", i, lines[i], w.id, w.counts, root)
		}
	}
	if all, err := scans(); err != nil || all != out {
		t.Errorf("scans of every root = %q, %v; want the same lines", all, err)
	}
	if _, err := scans(t.TempDir()); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("a path in no root: error = %v, want ErrNotFound", err)
	}
}

func TestPrintScan(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	stats := catalog.ScanStats{Written: map[uvsh.Kind]int{uvsh.Dir: 1, uvsh.File: 2}, Unchanged: map[uvsh.Kind]int{uvsh.Link: 4}, Missing: 5, Skipped: 6}
	for _, tt := range []struct {
		scan catalog.Scan
		want string
	}{
		{catalog.Scan{ID: 3, Root: "/data", Started: start}, "3\t2026-01-02T03:04:05Z\t-\tunfinished\t-\t/data\n"},
		{catalog.Scan{ID: 2, Root: "/data", Started: start, Finished: start.Add(1500 * time.Millisecond), Stats: stats},
			"2\t2026-01-02T03:04:05Z\t1.5s\tincomplete\twritten=3 unchanged=4 missing=5 errors=6\t/data\n"},
		{catalog.Scan{ID: 1, Root: "/new\nline", Started: start, Finished: start, Complete: true},
			"1\t2026-01-02T03:04:05Z\t0s\tcomplete\twritten=0 unchanged=0 missing=0 errors=0\t\"/new\\nline\"\n"},
	} {
		var b strings.Builder
		printScan(&b, tt.scan)
		if b.String() != tt.want {
			t.Errorf("printScan(%d) = %q, want %q", tt.scan.ID, b.String(), tt.want)
		}
	}
}
