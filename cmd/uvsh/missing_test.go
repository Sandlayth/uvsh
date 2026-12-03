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

func TestMissingUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "missing", "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh missing"},
		{name: "requires a path", args: []string{"uvsh", "missing", "-db", "sqlite:x.db"}, wantErr: errUsage, wantStderr: "usage: uvsh missing"},
		{name: "rejects a negative scan", args: []string{"uvsh", "missing", "-db", "sqlite:x.db", "-scan", "-1", "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh missing"},
		{name: "rejects an unknown algorithm", args: []string{"uvsh", "missing", "-db", "sqlite:x.db", "-algo", "md5", "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh missing"},
		{name: "help", args: []string{"uvsh", "missing", "-h"}, wantStderr: "usage: uvsh missing"},
	})
}

func TestMissing(t *testing.T) {
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	root := filepath.Join(tmp, "data")
	must(t, os.MkdirAll(root, 0o755))
	for name, content := range map[string]string{"a.txt": "alpha", "b.txt": "bravo-1", "c.txt": "charlie unique", "keep.txt": "bravo-1"} {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(content), 0o644))
	}
	dsn := "sqlite:" + filepath.Join(t.TempDir(), "catalog.db")
	cli := func(args ...string) (string, string, error) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		err := run(t.Context(), append([]string{"uvsh"}, args...), &stdout, &stderr)
		return stdout.String(), stderr.String(), err
	}
	cliOK := func(args ...string) string {
		t.Helper()
		stdout, stderr, err := cli(args...)
		if err != nil {
			t.Fatalf("%q: %v, stderr = %q", args, err, stderr)
		}
		return stdout
	}
	// b.txt and keep.txt are longer than the partial size: only their first
	// bytes are compared.
	cliOK("init", "-db", dsn, "-partial-size", "6")
	cliOK("scan", "-db", dsn, root)
	cliOK("hash", "-db", dsn)
	must(t, os.Rename(filepath.Join(root, "a.txt"), filepath.Join(root, "a2.txt")))
	must(t, os.Remove(filepath.Join(root, "b.txt")))
	must(t, os.Remove(filepath.Join(root, "c.txt")))
	cliOK("scan", "-db", dsn, root)

	// a2.txt isn't hashed yet: it may hold a.txt's content.
	stdout, stderr, err := cli("missing", "-db", dsn, "-page", "1", root)
	want := "unknown\t-\t" + filepath.Join(root, "a.txt") + "\t-\n" +
		"copied\tmaybe\t" + filepath.Join(root, "b.txt") + "\t" + filepath.Join(root, "keep.txt") + "\n" +
		"gone\t-\t" + filepath.Join(root, "c.txt") + "\t-\n"
	if err != nil || stdout != want || !strings.Contains(stderr, "moved=0 copied=1 gone=1 unknown=1") || !strings.Contains(stderr, "hash, then look again") {
		t.Errorf("before hashing: stdout = %q, stderr = %q, err = %v; want %q", stdout, stderr, err, want)
	}

	cliOK("hash", "-db", dsn)
	want = "moved\tsame\t" + filepath.Join(root, "a.txt") + "\t" + filepath.Join(root, "a2.txt") + "\n" + want[strings.Index(want, "copied"):]
	if got := cliOK("missing", "-db", dsn, filepath.Join(root, "a2.txt")); got != want {
		t.Errorf("after hashing:\n got %q\nwant %q", got, want)
	}
	if got := cliOK("missing", "-db", dsn, "-scan", "1", root); got != "" {
		t.Errorf("the first scan found %q missing, want nothing", got)
	}
	if _, _, err := cli("missing", "-db", dsn, "-scan", "99", root); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("an unknown scan: error = %v, want ErrNotFound", err)
	}
}
