package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
)

func TestMissingUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "scan", "missing", "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh scan missing"},
		{name: "requires a path", args: []string{"uvsh", "scan", "missing", "-db", "sqlite:x.db"}, wantErr: errUsage, wantStderr: "usage: uvsh scan missing"},
		{name: "rejects a negative scan", args: []string{"uvsh", "scan", "missing", "-db", "sqlite:x.db", "-scan", "-1", "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh scan missing"},
		{name: "rejects an unknown algorithm", args: []string{"uvsh", "scan", "missing", "-db", "sqlite:x.db", "-algo", "md5", "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh scan missing"},
		{name: "help", args: []string{"uvsh", "scan", "missing", "-h"}, wantStderr: "usage: uvsh scan missing"},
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
	cliOK("scan", "run", "-db", dsn, root)
	cliOK("hash", "run", "-db", dsn)
	must(t, os.Rename(filepath.Join(root, "a.txt"), filepath.Join(root, "a2.txt")))
	must(t, os.Remove(filepath.Join(root, "b.txt")))
	must(t, os.Remove(filepath.Join(root, "c.txt")))
	cliOK("scan", "run", "-db", dsn, root)

	// a2.txt isn't hashed yet: it may hold a.txt's content.
	stdout, stderr, err := cli("scan", "missing", "-db", dsn, "-page", "1", root)
	want := "unknown\t-\t" + filepath.Join(root, "a.txt") + "\t-\n" +
		"copied\tmaybe\t" + filepath.Join(root, "b.txt") + "\t" + filepath.Join(root, "keep.txt") + "\n" +
		"gone\t-\t" + filepath.Join(root, "c.txt") + "\t-\n"
	if err != nil || stdout != want || !strings.Contains(stderr, "moved=0 copied=1 gone=1 unknown=1") || !strings.Contains(stderr, "hash run, then look again") {
		t.Errorf("before hashing: stdout = %q, stderr = %q, err = %v; want %q", stdout, stderr, err, want)
	}

	cliOK("hash", "run", "-db", dsn)
	want = "moved\tsame\t" + filepath.Join(root, "a.txt") + "\t" + filepath.Join(root, "a2.txt") + "\n" + want[strings.Index(want, "copied"):]
	if got := cliOK("scan", "missing", "-db", dsn, filepath.Join(root, "a2.txt")); got != want {
		t.Errorf("after hashing:\n got %q\nwant %q", got, want)
	}
	if got := cliOK("scan", "missing", "-db", dsn, "-scan", "1", root); got != "" {
		t.Errorf("the first scan found %q missing, want nothing", got)
	}
	if _, _, err := cli("scan", "missing", "-db", dsn, "-scan", "99", root); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("an unknown scan: error = %v, want ErrNotFound", err)
	}
}

func TestLsMissingUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "rejects -R", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-missing", "-R", "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects -dups", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-missing", "-dups", "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects -limit", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-missing", "-limit", "1", "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "needs a path", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-missing"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "-since needs -missing", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-since", "1", "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "-all needs -missing", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-all", "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects a negative -since", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-missing", "-since", "-1", "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
	})
}

func TestLsMissing(t *testing.T) {
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	root := filepath.Join(tmp, "data")
	must(t, os.MkdirAll(filepath.Join(root, "sub"), 0o755))
	for name, content := range map[string]string{"a.txt": "alpha", "keep.txt": "delta-x", "sub/b.txt": "bravo!", "sub/c.txt": "charlie", "sub/d.txt": "delta-x"} {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(content), 0o644))
	}
	dsn := "sqlite:" + filepath.Join(t.TempDir(), "catalog.db")
	cli := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if err := run(t.Context(), append([]string{"uvsh"}, args...), &stdout, &stderr); err != nil {
			t.Fatalf("%q: %v, stderr = %q", args, err, stderr.String())
		}
		return stdout.String()
	}
	// lsMissing reduces ls -missing to "path size status since" per line.
	lsMissing := func(args ...string) []string {
		t.Helper()
		out := cli(append([]string{"ls", "-db", dsn, "-missing", "-page", "1"}, args...)...)
		var got []string
		for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
			if f := strings.Split(line, "\t"); len(f) == 8 {
				got = append(got, f[3]+" "+f[1]+" "+f[4]+" "+f[7])
			} else if line != "" {
				got = append(got, line)
			}
		}
		return got
	}
	cli("scan", "run", "-db", dsn, root)
	cli("hash", "run", "-db", dsn)
	must(t, os.Remove(filepath.Join(root, "sub/b.txt")))
	must(t, os.Remove(filepath.Join(root, "sub/d.txt"))) // keep.txt has its content
	must(t, os.Rename(filepath.Join(root, "sub/c.txt"), filepath.Join(root, "sub/c2.txt")))
	cli("scan", "run", "-db", dsn, root) // scan 2
	must(t, os.Remove(filepath.Join(root, "a.txt")))
	cli("scan", "run", "-db", dsn, root) // scan 3
	cli("hash", "run", "-db", dsn)

	for _, tt := range []struct {
		args []string
		want []string
	}{
		{[]string{root}, []string{"a.txt 5 gone 3", "sub/b.txt 6 gone 2"}}, // newest scan first
		{[]string{"-all", root}, []string{"a.txt 5 gone 3", "sub/b.txt 6 gone 2", "sub/c.txt 7 moved 2", "sub/d.txt 7 copied 2"}},
		{[]string{"-since", "3", root}, []string{"a.txt 5 gone 3"}},
		{[]string{filepath.Join(root, "sub")}, []string{"b.txt 6 gone 2"}},
		{[]string{filepath.Join(root, "sub/b.txt")}, []string{"b.txt 6 gone 2"}},
		// Nothing hashed with sha256: sizes prove a.txt and b.txt gone, but
		// c2.txt and keep.txt may hold c.txt's and d.txt's content.
		{[]string{"-algo", "sha256", root}, []string{"a.txt 5 gone 3", "sub/b.txt 6 gone 2", "sub/c.txt 7 unknown 2", "sub/d.txt 7 unknown 2"}},
	} {
		if got := lsMissing(tt.args...); !slices.Equal(got, tt.want) {
			t.Errorf("ls -missing %q = %q, want %q", tt.args, got, tt.want)
		}
	}
	// Still listed after a scan that finds nothing new.
	cli("scan", "run", "-db", dsn, root)
	if got := lsMissing(root); len(got) != 2 {
		t.Errorf("after another scan: ls -missing = %q, want the 2 files", got)
	}
}
