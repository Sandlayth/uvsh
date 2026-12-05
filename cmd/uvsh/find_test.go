package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
)

func sha1Hex(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestFindUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "find", "-hash", sha1Hex("")}, wantErr: errUsage, wantStderr: "usage: uvsh find"},
		{name: "requires a criterion", args: []string{"uvsh", "find", "-db", "sqlite:x.db"}, wantErr: errUsage, wantStderr: "usage: uvsh find"},
		{name: "rejects bad hex", args: []string{"uvsh", "find", "-db", "sqlite:x.db", "-hash", "xyz"}, wantErr: errUsage, wantStderr: "usage: uvsh find"},
		{name: "rejects a sha1 digest for sha256", args: []string{"uvsh", "find", "-db", "sqlite:x.db", "-algo", "sha256", "-hash", sha1Hex("")}, wantErr: errUsage, wantStderr: "usage: uvsh find"},
		{name: "rejects an unknown algorithm", args: []string{"uvsh", "find", "-db", "sqlite:x.db", "-algo", "md5", "-hash", sha1Hex("")}, wantErr: errUsage, wantStderr: "usage: uvsh find"},
		{name: "rejects a bad pattern", args: []string{"uvsh", "find", "-db", "sqlite:x.db", "-name", "["}, wantErr: errUsage, wantStderr: "usage: uvsh find"},
		{name: "rejects arguments", args: []string{"uvsh", "find", "-db", "sqlite:x.db", "-hash", sha1Hex(""), "/a"}, wantErr: errUsage, wantStderr: "usage: uvsh find"},
		{name: "help", args: []string{"uvsh", "find", "-h"}, wantStderr: "usage: uvsh find"},
	})
}

func TestFind(t *testing.T) {
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	dsn := "sqlite:" + filepath.Join(t.TempDir(), "catalog.db")
	one, two := filepath.Join(tmp, "one"), filepath.Join(tmp, "two")
	for dir, files := range map[string]map[string]string{
		one: {"a.txt": "same content", "empty": "", "big.bin": "longer than 13"},
		two: {"a.txt": "same content", "empty2": ""},
	} {
		must(t, os.MkdirAll(dir, 0o755))
		for name, content := range files {
			must(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
		}
	}
	cli := func(args ...string) (string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if err := run(t.Context(), append([]string{"uvsh"}, args...), &stdout, &stderr); err != nil {
			t.Fatalf("%q: %v, stderr = %q", args, err, stderr.String())
		}
		return stdout.String(), stderr.String()
	}
	// big.bin is longer than the partial size: only its first bytes are hashed.
	cli("init", "-db", dsn, "-partial-size", "13")
	cli("scan", "run", "-db", dsn, one)
	cli("scan", "run", "-db", dsn, two)
	cli("hash", "run", "-db", dsn)

	for _, tt := range []struct {
		name       string
		args       []string
		want       []string
		uncompared string
	}{
		{"a content in two roots", []string{"-hash", sha1Hex("same content")}, []string{filepath.Join(one, "a.txt"), filepath.Join(two, "a.txt")}, "files=1"},
		{"empty files", []string{"-hash", sha1Hex("")}, []string{filepath.Join(one, "empty"), filepath.Join(two, "empty2")}, "files=1"},
		{"a partial hash isn't compared", []string{"-hash", sha1Hex("longer than 13")}, nil, "files=1"},
		{"nothing hashed with sha256", []string{"-algo", "sha256", "-hash", strings.Repeat("00", 32)}, nil, "files=3"},
		{"by name", []string{"-name", "empty*"}, []string{filepath.Join(one, "empty"), filepath.Join(two, "empty2")}, ""},
		{"a root isn't a match", []string{"-name", "one"}, nil, ""},
		{"by hash and name", []string{"-hash", sha1Hex(""), "-name", "*2"}, []string{filepath.Join(two, "empty2")}, "files=1"},
	} {
		stdout, stderr := cli(append([]string{"find", "-db", dsn, "-page", "1"}, tt.args...)...)
		var got []string
		if stdout != "" {
			got = strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
		}
		// Names alone are always known: nothing to warn about.
		warned := strings.Contains(stderr, "weren't compared")
		if strings.Join(got, "|") != strings.Join(tt.want, "|") || !strings.Contains(stderr, tt.uncompared) || warned != (tt.uncompared != "") {
			t.Errorf("%s: stdout = %q, stderr = %q; want %q and %s not compared", tt.name, stdout, stderr, tt.want, tt.uncompared)
		}
	}
}

func TestFindDuplicatesUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "rejects -duplicates with -hash", args: []string{"uvsh", "find", "-db", "sqlite:x.db", "-duplicates", "/a", "-hash", sha1Hex("")}, wantErr: errUsage, wantStderr: "usage: uvsh find"},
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
	for _, args := range [][]string{{"scan", "run", "-db", dsn, one}, {"scan", "run", "-db", dsn, two}, {"hash", "run", "-db", dsn}} {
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
		{"internal and external", []string{"-duplicates", filepath.Join(one, "a.txt")},
			"same\tinternal\t" + filepath.Join(one, "b.txt") + "\nsame\texternal\t" + filepath.Join(two, "a.txt") + "\n", ""},
		{"same name only", []string{"-duplicates", filepath.Join(one, "a.txt"), "-name", "a.txt"},
			"same\texternal\t" + filepath.Join(two, "a.txt") + "\n", ""},
		{"none", []string{"-duplicates", filepath.Join(one, "other.txt")}, "", ""},
		{"empty", []string{"-duplicates", filepath.Join(one, "empty")}, "", "empty file"},
	} {
		stdout, stderr, err := cli(append([]string{"find", "-db", dsn, "-page", "1"}, tt.args...)...)
		if err != nil || stdout != tt.want || !strings.Contains(stderr, tt.wantStderr) {
			t.Errorf("%s: stdout = %q, stderr = %q, err = %v; want %q", tt.name, stdout, stderr, err, tt.want)
		}
	}

	_, _, err = cli("find", "-db", dsn, "-algo", "sha256", "-duplicates", filepath.Join(one, "a.txt"))
	if !errors.Is(err, catalog.ErrNotHashed) || !strings.Contains(err.Error(), "uvsh hash run") {
		t.Errorf("not hashed with sha256: error = %v, want ErrNotHashed and a hint", err)
	}
}
