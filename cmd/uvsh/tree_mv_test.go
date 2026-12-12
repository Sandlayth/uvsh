package main

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
)

func TestTreeMvUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "tree", "mv", "Events:/a", "Events:/b"}, wantErr: errUsage, wantStderr: "usage: uvsh tree mv"},
		{name: "requires a destination", args: []string{"uvsh", "tree", "mv", "-db", "sqlite:x.db", "Events:/a"}, wantErr: errUsage, wantStderr: "usage: uvsh tree mv"},
		{name: "rejects a disk path", args: []string{"uvsh", "tree", "mv", "-db", "sqlite:x.db", "/data/a", "Events:/b"}, wantErr: errUsage, wantStderr: "usage: uvsh tree mv"},
		{name: "rejects a disk destination", args: []string{"uvsh", "tree", "mv", "-db", "sqlite:x.db", "Events:/a", "/data"}, wantErr: errUsage, wantStderr: "usage: uvsh tree mv"},
		{name: "rejects a path with -id", args: []string{"uvsh", "tree", "mv", "-db", "sqlite:x.db", "-id", "3", "Events:/a", "Events:/b"}, wantErr: errUsage, wantStderr: "usage: uvsh tree mv"},
		{name: "help", args: []string{"uvsh", "tree", "mv", "-h"}, wantStderr: "usage: uvsh tree mv"},
	})
}

func TestTreeMv(t *testing.T) {
	root, _, dsn := twoFiles(t)
	must(t, tree(t, "mkdir", "-db", dsn, "Events:/2024"))
	if err := tree(t, "mv", "-db", dsn, "Events:/2023/a.txt", "Events:/2024"); !errors.Is(err, errAmbiguous) {
		t.Errorf("an ambiguous name: error = %v, want errAmbiguous", err)
	}
	got, err := ls(t, "-db", dsn, "-ids", "Events:/2023/a.txt")
	must(t, err)
	id := regexp.MustCompile(`\t([0-9]+)\n`).FindStringSubmatch(strings.SplitAfter(got, "\n")[0])[1]
	must(t, tree(t, "mv", "-db", dsn, "-id", id, "Events:/2024"))
	must(t, tree(t, "mv", "-db", dsn, "Events:/2023/sub", "Events:/2024"))
	if got, err := ls(t, "-db", dsn, "-R", "Events:/2024"); err != nil || !strings.Contains(got, "\ta.txt\t"+root+"/a.txt\t") ||
		!strings.Contains(got, "\tsub/b.txt\t"+root+"/sub/b.txt\t") {
		t.Errorf("ls -R Events:/2024 = %q, %v; want a.txt and sub moved there", got, err)
	}

	// A folder onto one of the same name: refused, unless -force.
	must(t, tree(t, "mkdir", "-db", dsn, "Events:/2023/sub"))
	must(t, tree(t, "add", "-db", dsn, "Events:/2023/sub", root+"/z.txt"))
	if err := tree(t, "mv", "-db", dsn, "Events:/2023/sub", "Events:/2024"); !errors.Is(err, catalog.ErrExists) {
		t.Errorf("onto a folder of the same name: error = %v, want ErrExists", err)
	}
	must(t, tree(t, "mv", "-db", dsn, "-force", "Events:/2023/sub", "Events:/2024"))
	if got, err := ls(t, "-db", dsn, "Events:/2024/sub"); err != nil || strings.Count(got, "\n") != 2 {
		t.Errorf("ls Events:/2024/sub = %q, %v; want b.txt and z.txt", got, err)
	}
	if err := tree(t, "mv", "-db", dsn, "Events:/2024", "Events:/2024/sub"); !errors.Is(err, catalog.ErrIntoItself) {
		t.Errorf("into itself: error = %v, want ErrIntoItself", err)
	}
	if err := tree(t, "mv", "-db", dsn, "Events:/2024", "Events:/2024/sub/z.txt"); !errors.Is(err, catalog.ErrNotDir) {
		t.Errorf("into a file: error = %v, want ErrNotDir", err)
	}
}
