package main

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sandlayth/uvsh/internal/catalog"
)

func TestListHashRunsUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "list-hash-runs"}, wantErr: errUsage, wantStderr: "usage: uvsh list-hash-runs"},
		{name: "rejects page below 1", args: []string{"uvsh", "list-hash-runs", "-db", "sqlite:x.db", "-page", "0"}, wantErr: errUsage, wantStderr: "usage: uvsh list-hash-runs"},
		{name: "rejects two paths", args: []string{"uvsh", "list-hash-runs", "-db", "sqlite:x.db", "/a", "/b"}, wantErr: errUsage, wantStderr: "usage: uvsh list-hash-runs"},
		{name: "help", args: []string{"uvsh", "list-hash-runs", "-h"}, wantStderr: "usage: uvsh list-hash-runs"},
	})
}

func TestListHashRuns(t *testing.T) {
	root, dsn := scannedTree(t)
	cli := func(args ...string) (string, error) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		err := run(t.Context(), append([]string{"uvsh"}, args...), &stdout, &stderr)
		return stdout.String(), err
	}
	for _, args := range [][]string{{"hash", "-db", dsn}, {"hash", "-db", dsn, "-full", "-workers", "2", filepath.Join(root, "sub")}} {
		if _, err := cli(args...); err != nil {
			t.Fatalf("%q: %v", args, err)
		}
	}

	out, err := cli("list-hash-runs", "-db", dsn, "-page", "1", filepath.Join(root, "sub"))
	must(t, err)
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	// sub/b.txt was hashed whole by the first run: the second has nothing left.
	want := [][]string{
		{"2", "complete", "sha1 full workers=2", "hashed=0 changed=0 errors=0 bytes=0", "sub"},
		{"1", "complete", "sha1 partial workers=1", "hashed=4 changed=0 errors=0 bytes=7", "."},
	}
	if len(lines) != len(want) {
		t.Fatalf("list-hash-runs:\n%s\nwant %d lines", out, len(want))
	}
	for i, w := range want {
		f := strings.Split(lines[i], "\t")
		if len(f) != 8 || f[0] != w[0] || f[3] != w[1] || f[4] != w[2] || f[5] != w[3] || f[6] != w[4] || f[7] != root {
			t.Errorf("line %d = %q, want %q in %s", i, lines[i], w, root)
		}
	}
	if all, err := cli("list-hash-runs", "-db", dsn); err != nil || all != out {
		t.Errorf("runs of every root = %q, %v; want the same lines", all, err)
	}
	if _, err := cli("list-hash-runs", "-db", dsn, t.TempDir()); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("a path in no root: error = %v, want ErrNotFound", err)
	}
}

func TestPrintHashRun(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	opts := catalog.HashRunOptions{Dir: "new\nline", Algo: "sha256", Workers: 3}
	for _, tt := range []struct {
		run  catalog.HashRun
		want string
	}{
		{catalog.HashRun{ID: 2, Root: "/data", Options: opts, Started: start},
			"2\t2026-01-02T03:04:05Z\t-\tunfinished\tsha256 partial workers=3\t-\t\"new\\nline\"\t/data\n"},
		{catalog.HashRun{ID: 1, Root: "/data", Options: opts, Started: start, Finished: start.Add(2 * time.Second),
			Stats: catalog.HashStats{Hashed: 1, Changed: 2, Failed: 3, Bytes: 4}},
			"1\t2026-01-02T03:04:05Z\t2s\tincomplete\tsha256 partial workers=3\thashed=1 changed=2 errors=3 bytes=4\t\"new\\nline\"\t/data\n"},
	} {
		var b strings.Builder
		printHashRun(&b, tt.run)
		if b.String() != tt.want {
			t.Errorf("printHashRun(%d) = %q, want %q", tt.run.ID, b.String(), tt.want)
		}
	}
}
