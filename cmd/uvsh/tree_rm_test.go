package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
)

func TestTreeRmUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "tree", "rm", "Events:/a"}, wantErr: errUsage, wantStderr: "usage: uvsh tree rm"},
		{name: "requires a path or an id", args: []string{"uvsh", "tree", "rm", "-db", "sqlite:x.db"}, wantErr: errUsage, wantStderr: "usage: uvsh tree rm"},
		{name: "rejects a disk path", args: []string{"uvsh", "tree", "rm", "-db", "sqlite:x.db", "/data/a"}, wantErr: errUsage, wantStderr: "usage: uvsh tree rm"},
		{name: "rejects a path with -id", args: []string{"uvsh", "tree", "rm", "-db", "sqlite:x.db", "-id", "3", "Events:/a"}, wantErr: errUsage, wantStderr: "usage: uvsh tree rm"},
		{name: "rejects a negative id", args: []string{"uvsh", "tree", "rm", "-db", "sqlite:x.db", "-id", "-3"}, wantErr: errUsage, wantStderr: "usage: uvsh tree rm"},
		{name: "help", args: []string{"uvsh", "tree", "rm", "-h"}, wantStderr: "usage: uvsh tree rm"},
	})
}

// twoFiles adds root's a.txt and another a.txt, hashed, to Events:/2023.
func twoFiles(t *testing.T) (root, other, dsn string) {
	t.Helper()
	root, dsn = scannedTree(t)
	other = filepath.Join(filepath.Dir(root), "other")
	must(t, os.Mkdir(other, 0o755))
	must(t, os.WriteFile(filepath.Join(other, "a.txt"), []byte("other"), 0o644))
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{{"scan", "run", "-db", dsn, other}, {"hash", "run", "-db", dsn, "-full", other}} {
		if err := run(t.Context(), append([]string{"uvsh"}, args...), &stdout, &stderr); err != nil {
			t.Fatalf("%v: %v, stderr = %q", args, err, stderr.String())
		}
	}
	must(t, tree(t, "create", "-db", dsn, "Events"))
	must(t, tree(t, "mkdir", "-db", dsn, "Events:/2023"))
	must(t, tree(t, "add", "-db", dsn, "Events:/2023", root+"/a.txt", other+"/a.txt", root+"/sub"))
	return root, other, dsn
}

func TestTreeRm(t *testing.T) {
	root, other, dsn := twoFiles(t)
	var stdout, stderr bytes.Buffer
	err := run(t.Context(), []string{"uvsh", "tree", "rm", "-db", dsn, "Events:/2023/a.txt"}, &stdout, &stderr)
	if !errors.Is(err, errAmbiguous) {
		t.Fatalf("an ambiguous name: error = %v, want errAmbiguous", err)
	}
	// Each candidate, as ls -ids lists it, with its hash when it has one.
	lines := strings.Split(strings.TrimSuffix(stderr.String(), "\n"), "\n")
	want := []string{
		`^file\t3\t\S+\ta\.txt\t` + regexp.QuoteMeta(root) + `/a\.txt\tpresent\t[0-9]+\t-$`,
		`^file\t5\t\S+\ta\.txt\t` + regexp.QuoteMeta(other) + `/a\.txt\tpresent\t([0-9]+)\tsha1:[0-9a-f]{40}$`,
	}
	if len(lines) != 2 || !regexp.MustCompile(want[0]).MatchString(lines[0]) || !regexp.MustCompile(want[1]).MatchString(lines[1]) {
		t.Fatalf("stderr = %q, want the two candidates", stderr.String())
	}
	id := regexp.MustCompile(want[1]).FindStringSubmatch(lines[1])[1]

	must(t, tree(t, "rm", "-db", dsn, "-id", id))
	must(t, tree(t, "rm", "-db", dsn, "Events:/2023/a.txt"))
	if err := tree(t, "rm", "-db", dsn, "Events:/2023/sub"); !errors.Is(err, catalog.ErrNotEmpty) {
		t.Errorf("a folder with a file: error = %v, want ErrNotEmpty", err)
	}
	must(t, tree(t, "rm", "-db", dsn, "-r", "Events:/2023/sub"))
	if got, err := ls(t, "-db", dsn, "Events:/2023"); err != nil || got != "" {
		t.Errorf("ls Events:/2023 = %q, %v; want it empty", got, err)
	}
	if err := tree(t, "rm", "-db", dsn, "-id", id); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("removing twice: error = %v, want ErrNotFound", err)
	}
	if err := tree(t, "rm", "-db", dsn, "Events:/"); !errors.Is(err, catalog.ErrIsTop) {
		t.Errorf("the top: error = %v, want ErrIsTop", err)
	}
}
