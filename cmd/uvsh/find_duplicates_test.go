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

func TestFindDuplicatesUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "find-duplicates", "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh find-duplicates"},
		{name: "requires a path", args: []string{"uvsh", "find-duplicates", "-db", "sqlite:x.db"}, wantErr: errUsage, wantStderr: "usage: uvsh find-duplicates"},
		{name: "rejects an unknown algorithm", args: []string{"uvsh", "find-duplicates", "-db", "sqlite:x.db", "-algo", "md5", "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh find-duplicates"},
		{name: "rejects page below 1", args: []string{"uvsh", "find-duplicates", "-db", "sqlite:x.db", "-page", "0", "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh find-duplicates"},
		{name: "help", args: []string{"uvsh", "find-duplicates", "-h"}, wantStderr: "usage: uvsh find-duplicates"},
	})
}

func TestFindDuplicates(t *testing.T) {
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	dsn := "sqlite:" + filepath.Join(t.TempDir(), "catalog.db")
	one, two := filepath.Join(tmp, "one"), filepath.Join(tmp, "two")
	for dir, files := range map[string]map[string]string{
		one: {"a.txt": "same", "b.txt": "same", "empty": "", "other.txt": "x"},
		two: {"a.txt": "same", "empty": ""},
	} {
		must(t, os.MkdirAll(dir, 0o755))
		for name, content := range files {
			must(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
		}
	}
	cli := func(args ...string) (stdout, stderr string, err error) {
		t.Helper()
		var o, e bytes.Buffer
		err = run(t.Context(), append([]string{"uvsh"}, args...), &o, &e)
		return o.String(), e.String(), err
	}
	for _, args := range [][]string{{"scan", "-db", dsn, one}, {"scan", "-db", dsn, two}, {"hash", "-db", dsn}} {
		if _, stderr, err := cli(args...); err != nil {
			t.Fatalf("%q: %v, stderr = %q", args, err, stderr)
		}
	}

	for _, tt := range []struct {
		name       string
		args       []string
		want       string
		wantStderr string
	}{
		{"internal and external", []string{filepath.Join(one, "a.txt")},
			"same\tinternal\t" + filepath.Join(one, "b.txt") + "\nsame\texternal\t" + filepath.Join(two, "a.txt") + "\n", ""},
		{"same name only", []string{"-enforce-name-matching", filepath.Join(one, "a.txt")},
			"same\texternal\t" + filepath.Join(two, "a.txt") + "\n", ""},
		{"none", []string{filepath.Join(one, "other.txt")}, "", ""},
		{"empty", []string{filepath.Join(one, "empty")}, "", "empty file"},
	} {
		stdout, stderr, err := cli(append([]string{"find-duplicates", "-db", dsn, "-page", "1"}, tt.args...)...)
		if err != nil || stdout != tt.want || !strings.Contains(stderr, tt.wantStderr) {
			t.Errorf("%s: stdout = %q, stderr = %q, err = %v; want %q", tt.name, stdout, stderr, err, tt.want)
		}
	}

	_, _, err = cli("find-duplicates", "-db", dsn, "-algo", "sha256", filepath.Join(one, "a.txt"))
	if !errors.Is(err, catalog.ErrNotHashed) || !strings.Contains(err.Error(), "uvsh hash") {
		t.Errorf("not hashed with sha256: error = %v, want ErrNotHashed and a hint", err)
	}
}
