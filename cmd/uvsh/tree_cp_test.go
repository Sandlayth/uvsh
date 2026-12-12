package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
)

func TestTreeCpUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "tree", "cp", "Events:/a", "Albums:"}, wantErr: errUsage, wantStderr: "usage: uvsh tree cp"},
		{name: "requires a destination", args: []string{"uvsh", "tree", "cp", "-db", "sqlite:x.db", "Events:/a"}, wantErr: errUsage, wantStderr: "usage: uvsh tree cp"},
		{name: "rejects a disk path", args: []string{"uvsh", "tree", "cp", "-db", "sqlite:x.db", "/data/a", "Albums:"}, wantErr: errUsage, wantStderr: "usage: uvsh tree cp"},
		{name: "rejects a disk destination", args: []string{"uvsh", "tree", "cp", "-db", "sqlite:x.db", "Events:/a", "/data"}, wantErr: errUsage, wantStderr: "usage: uvsh tree cp"},
		{name: "rejects a path with -id", args: []string{"uvsh", "tree", "cp", "-db", "sqlite:x.db", "-id", "3", "Events:/a", "Albums:"}, wantErr: errUsage, wantStderr: "usage: uvsh tree cp"},
		{name: "rejects a negative id", args: []string{"uvsh", "tree", "cp", "-db", "sqlite:x.db", "-id", "-3", "Albums:"}, wantErr: errUsage, wantStderr: "usage: uvsh tree cp"},
		{name: "help", args: []string{"uvsh", "tree", "cp", "-h"}, wantStderr: "usage: uvsh tree cp"},
	})
}

func TestTreeCp(t *testing.T) {
	root, _, dsn := twoFiles(t)
	must(t, tree(t, "create", "-db", dsn, "Albums"))
	var stdout, stderr bytes.Buffer
	if err := run(t.Context(), []string{"uvsh", "tree", "cp", "-db", dsn, "Events:/2023", "Albums:"}, &stdout, &stderr); err != nil {
		t.Fatalf("tree cp: %v, stderr = %q", err, stderr.String())
	}
	if got := stderr.String(); !strings.Contains(got, "folders=2 files=3 skipped=0") {
		t.Errorf("stderr = %q, want what was copied", got)
	}
	if got, err := ls(t, "-db", dsn, "-R", "Albums:/2023"); err != nil || strings.Count(got, "\n") != 5 ||
		!strings.Contains(got, "\tsub/b.txt\t"+root+"/sub/b.txt\tpresent\n") {
		t.Errorf("ls -R Albums:/2023 = %q, %v; want the copy of Events:/2023", got, err)
	}
	if err := tree(t, "cp", "-db", dsn, "Events:/2023/a.txt", "Albums:"); !errors.Is(err, errAmbiguous) {
		t.Errorf("an ambiguous name: error = %v, want errAmbiguous", err)
	}
	if err := tree(t, "cp", "-db", dsn, "Events:/2023", "Albums:"); !errors.Is(err, catalog.ErrExists) {
		t.Errorf("copying again: error = %v, want ErrExists", err)
	}
	stderr.Reset()
	if err := run(t.Context(), []string{"uvsh", "tree", "cp", "-db", dsn, "-force", "Events:/2023", "Albums:"}, &stdout, &stderr); err != nil {
		t.Fatalf("tree cp -force: %v, stderr = %q", err, stderr.String())
	}
	if got := stderr.String(); !strings.Contains(got, "folders=0 files=0 skipped=3") {
		t.Errorf("stderr = %q, want everything skipped", got)
	}
}
