package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sandlayth/uvsh/internal/catalog"
)

// scannedTree records a small tree with fixed mtimes and returns its root and dsn.
func scannedTree(t *testing.T) (root, dsn string) {
	t.Helper()
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	root = filepath.Join(tmp, "data")
	stamp := time.Date(2023, 1, 15, 12, 30, 0, 0, time.UTC)
	must(t, os.MkdirAll(filepath.Join(root, "sub"), 0o755))
	for name, content := range map[string]string{"a.txt": "aaa", "new\nline.txt": "n", "sub/b.txt": "b", "z.txt": "zz"} {
		must(t, os.WriteFile(filepath.Join(root, name), []byte(content), 0o644))
	}
	must(t, os.Symlink("a.txt", filepath.Join(root, "y")))
	for _, p := range []string{"a.txt", "new\nline.txt", "sub/b.txt", "z.txt", "sub", "."} {
		must(t, os.Chtimes(filepath.Join(root, p), stamp, stamp))
	}
	dsn = "sqlite:" + filepath.Join(t.TempDir(), "catalog.db")
	var stdout, stderr bytes.Buffer
	if err := run(t.Context(), []string{"uvsh", "scan", "run", "-db", dsn, root}, &stdout, &stderr); err != nil {
		t.Fatalf("scan: %v, stderr = %q", err, stderr.String())
	}
	return root, dsn
}

func ls(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	err := run(t.Context(), append([]string{"uvsh", "ls"}, args...), &stdout, &stderr)
	return stdout.String(), err
}

func TestLsUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "ls", "/data"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects page below 1", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-page", "0", "/data"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects negative limit", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-limit", "-1", "/data"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects two paths", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "/a", "/b"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects paging the roots", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-limit", "1"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects -R without a path", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-R"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects -R with -limit", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-R", "-limit", "1", "/data"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects -R with -after", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-R", "-after", "a", "/data"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "help", args: []string{"uvsh", "ls", "-h"}, wantStderr: "usage: uvsh ls"},
	})
}

func TestLs(t *testing.T) {
	root, dsn := scannedTree(t)
	// os.Chtimes follows links, so the link keeps its creation time.
	y, err := os.Lstat(filepath.Join(root, "y"))
	must(t, err)
	link := "link\t-\t" + y.ModTime().UTC().Format(time.RFC3339) + "\ty -> a.txt\t[file]\n"
	full := "file\t3\t2023-01-15T12:30:00Z\ta.txt\n" +
		"file\t1\t2023-01-15T12:30:00Z\t\"new\\nline.txt\"\n" +
		"dir\t-\t2023-01-15T12:30:00Z\tsub\n" + link +
		"file\t2\t2023-01-15T12:30:00Z\tz.txt\n"

	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{"dir", []string{root}, full},
		{"one entry per page", []string{"-page", "1", root}, full},
		{"limit", []string{"-limit", "2", "-page", "1", root}, "file\t3\t2023-01-15T12:30:00Z\ta.txt\n" +
			"file\t1\t2023-01-15T12:30:00Z\t\"new\\nline.txt\"\n"},
		{"after", []string{"-after", "sub", root}, link + "file\t2\t2023-01-15T12:30:00Z\tz.txt\n"},
		{"after a link", []string{"-after", "y", root}, "file\t2\t2023-01-15T12:30:00Z\tz.txt\n"},
		{"link", []string{root + "/y"}, link},
		{"subdir", []string{root + "/sub"}, "file\t1\t2023-01-15T12:30:00Z\tb.txt\n"},
		{"file", []string{root + "/a.txt"}, "file\t3\t2023-01-15T12:30:00Z\ta.txt\n"},
		{"recursive", []string{"-R", "-page", "1", root}, "dir\t-\t2023-01-15T12:30:00Z\t.\n" +
			"file\t3\t2023-01-15T12:30:00Z\ta.txt\n" +
			"file\t1\t2023-01-15T12:30:00Z\t\"new\\nline.txt\"\n" +
			"dir\t-\t2023-01-15T12:30:00Z\tsub\n" +
			"file\t1\t2023-01-15T12:30:00Z\tsub/b.txt\n" + link +
			"file\t2\t2023-01-15T12:30:00Z\tz.txt\n"},
		{"recursive on a file", []string{"-R", root + "/a.txt"}, "file\t3\t2023-01-15T12:30:00Z\ta.txt\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ls(t, append([]string{"-db", dsn}, tt.args...)...)
			if err != nil {
				t.Fatalf("ls: %v", err)
			}
			if got != tt.want {
				t.Errorf("stdout =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestLsRoots(t *testing.T) {
	root, dsn := scannedTree(t)
	for _, name := range []string{"my trip", "Events"} {
		must(t, tree(t, "create", "-db", dsn, name))
	}
	got, err := ls(t, "-db", dsn)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(got, "\n")
	want := []string{"\t" + root + "\n", "\tEvents:\n", "\tmy trip:\n", ""}
	if len(lines) != len(want) {
		t.Fatalf("stdout = %q, want the root, then the trees by name", got)
	}
	for i, kind := range []string{"root", "tree", "tree"} {
		if !strings.HasPrefix(lines[i], kind+"\t-\t") || !strings.HasSuffix(lines[i], want[i]) {
			t.Errorf("line %d = %q, want a %s line ending in %q", i, lines[i], kind, want[i])
		}
	}
}

func TestLsRelativePath(t *testing.T) {
	root, dsn := scannedTree(t)
	t.Chdir(root)
	got, err := ls(t, "-db", dsn, "sub")
	if err != nil || got != "file\t1\t2023-01-15T12:30:00Z\tb.txt\n" {
		t.Errorf("ls sub = %q, %v", got, err)
	}
}

func TestLsNotFound(t *testing.T) {
	root, dsn := scannedTree(t)
	for _, p := range []string{root + "/nope", "/elsewhere", root + "/a.txt/below"} {
		if _, err := ls(t, "-db", dsn, p); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("ls %s: error = %v, want ErrNotFound", p, err)
		}
	}
}

func TestLsDupsUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "rejects -dups without a path", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-dups"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects -algo without -dups", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-algo", "sha256", "/data"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects name matching without -dups", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-enforce-name-matching", "/data"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects an unknown algorithm", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-dups", "-algo", "md5", "/data"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects a negative maximum", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-max-dups", "-2", "/data"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
	})
}

func TestLsDups(t *testing.T) {
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	dsn := "sqlite:" + filepath.Join(t.TempDir(), "catalog.db")
	one, two := filepath.Join(tmp, "one"), filepath.Join(tmp, "two")
	for dir, files := range map[string]map[string]string{
		one: {"a.txt": "same", "b.txt": "same", "c.txt": "pair", "d.txt": "pair", "other.txt": "diff", "empty": "", "solo.txt": "size of its own"},
		two: {"a.txt": "same"},
	} {
		must(t, os.MkdirAll(dir, 0o755))
		for name, content := range files {
			must(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
		}
	}
	cli := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if err := run(t.Context(), append([]string{"uvsh"}, args...), &stdout, &stderr); err != nil {
			t.Fatalf("%q: %v, stderr = %q", args, err, stderr.String())
		}
		return stdout.String()
	}
	// counts reduces ls output to "name internal external" per line.
	counts := func(out string) []string {
		var got []string
		for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
			if f := strings.Split(line, "\t"); len(f) == 6 {
				got = append(got, f[3]+" "+f[4]+" "+f[5])
			} else if line != "" {
				got = append(got, line)
			}
		}
		return got
	}
	cli("scan", "run", "-db", dsn, one)
	cli("scan", "run", "-db", dsn, two)

	// Before hashing, only sizes tell.
	want := []string{"a.txt 0-4 0-1", "b.txt 0-4 0-1", "c.txt 0-4 0-1", "d.txt 0-4 0-1", "empty - -", "other.txt 0-4 0-1", "solo.txt 0 0"}
	if got := counts(cli("ls", "-db", dsn, "-dups", one)); !slices.Equal(got, want) {
		t.Errorf("before hashing:\n got %q\nwant %q", got, want)
	}

	cli("hash", "run", "-db", dsn)
	for _, tt := range []struct {
		name string
		args []string
		want []string
	}{
		{"hashed", []string{"-dups", one}, []string{"a.txt 1 1", "b.txt 1 1", "c.txt 1 0", "d.txt 1 0", "empty - -", "other.txt 0 0", "solo.txt 0 0"}},
		{"same name", []string{"-enforce-name-matching", "-dups", one}, []string{"a.txt 0 1", "b.txt 0 0", "c.txt 0 0", "d.txt 0 0", "empty - -", "other.txt 0 0", "solo.txt 0 0"}},
		{"no copy", []string{"-max-dups", "0", one}, []string{"other.txt 0 0", "solo.txt 0 0"}},
		{"no external copy", []string{"-max-external-dups", "0", one}, []string{"c.txt 1 0", "d.txt 1 0", "other.txt 0 0", "solo.txt 0 0"}},
		{"recursive", []string{"-R", "-max-dups", "0", one}, []string{"other.txt 0 0", "solo.txt 0 0"}},
		{"limit counts what is shown", []string{"-max-dups", "0", "-limit", "1", "-page", "1", one}, []string{"other.txt 0 0"}},
		{"a file", []string{"-dups", filepath.Join(one, "a.txt")}, []string{"a.txt 1 1"}},
		{"a file filtered out", []string{"-max-dups", "0", filepath.Join(one, "a.txt")}, nil},
	} {
		if got := counts(cli(append([]string{"ls", "-db", dsn}, tt.args...)...)); !slices.Equal(got, tt.want) {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, got, tt.want)
		}
	}
}
