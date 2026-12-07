package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
)

func TestTreeAddUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "tree", "add", "Events:", "/data/a"}, wantErr: errUsage, wantStderr: "usage: uvsh tree add"},
		{name: "requires a path to add", args: []string{"uvsh", "tree", "add", "-db", "sqlite:x.db", "Events:"}, wantErr: errUsage, wantStderr: "usage: uvsh tree add"},
		{name: "rejects a disk folder as the target", args: []string{"uvsh", "tree", "add", "-db", "sqlite:x.db", "/data", "/data/a"}, wantErr: errUsage, wantStderr: "usage: uvsh tree add"},
		{name: "help", args: []string{"uvsh", "tree", "add", "-h"}, wantStderr: "usage: uvsh tree add"},
	})
}

func TestTreeAdd(t *testing.T) {
	root, dsn := scannedTree(t)
	must(t, tree(t, "create", "-db", dsn, "Events"))
	var stdout, stderr bytes.Buffer
	if err := run(t.Context(), []string{"uvsh", "tree", "add", "-db", dsn, "Events:", root + "/a.txt", root}, &stdout, &stderr); err != nil {
		t.Fatalf("tree add: %v, stderr = %q", err, stderr.String())
	}
	if got := stderr.String(); !strings.Contains(got, "folders=0 files=1 skipped=0 links_left_out=0") ||
		!strings.Contains(got, "folders=2 files=4 skipped=0 links_left_out=1") {
		t.Errorf("stderr = %q, want what each path added", got)
	}
	if got, err := ls(t, "-db", dsn, "Events:/data/sub"); err != nil || got != "file\t1\t2023-01-15T12:30:00Z\tb.txt\t"+root+"/sub/b.txt\tpresent\n" {
		t.Errorf("ls Events:/data/sub = %q, %v", got, err)
	}

	if err := tree(t, "add", "-db", dsn, "Events:/", root+"/z.txt", root+"/a.txt"); !errors.Is(err, catalog.ErrExists) {
		t.Errorf("adding a.txt again: error = %v, want ErrExists", err)
	}
	if got, err := ls(t, "-db", dsn, "Events:/z.txt"); err != nil || got == "" {
		t.Errorf("z.txt, added before a.txt failed: ls = %q, %v", got, err)
	}
	if err := tree(t, "add", "-db", dsn, "Events:", root); !errors.Is(err, catalog.ErrExists) {
		t.Errorf("adding the folder again: error = %v, want ErrExists", err)
	}

	// -force merges: only what is new on disk is added.
	must(t, os.WriteFile(filepath.Join(root, "sub", "c.txt"), []byte("c"), 0o644))
	if err := run(t.Context(), []string{"uvsh", "scan", "run", "-db", dsn, root}, &stdout, &stderr); err != nil {
		t.Fatalf("rescan: %v", err)
	}
	stderr.Reset()
	if err := run(t.Context(), []string{"uvsh", "tree", "add", "-db", dsn, "-force", "Events:", root}, &stdout, &stderr); err != nil {
		t.Fatalf("tree add -force: %v, stderr = %q", err, stderr.String())
	}
	if got := stderr.String(); !strings.Contains(got, "folders=0 files=1 skipped=4 links_left_out=1") {
		t.Errorf("stderr = %q, want c.txt added and the rest skipped", got)
	}

	t.Chdir(root)
	must(t, tree(t, "mkdir", "-db", dsn, "Events:/rel"))
	must(t, tree(t, "add", "-db", dsn, "Events:/rel", "a.txt"))
	if got, err := ls(t, "-db", dsn, "Events:/rel/a.txt"); err != nil || got != "file\t3\t2023-01-15T12:30:00Z\ta.txt\t"+root+"/a.txt\tpresent\n" {
		t.Errorf("a path relative to the working dir: ls = %q, %v", got, err)
	}
}
