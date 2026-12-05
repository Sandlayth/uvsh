package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHashUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "hash", "run"}, wantErr: errUsage, wantStderr: "usage: uvsh hash run"},
		{name: "rejects an unknown algorithm", args: []string{"uvsh", "hash", "run", "-db", "sqlite:x.db", "-algo", "md5"}, wantErr: errUsage, wantStderr: "usage: uvsh hash run"},
		{name: "rejects workers below 1", args: []string{"uvsh", "hash", "run", "-db", "sqlite:x.db", "-workers", "0"}, wantErr: errUsage, wantStderr: "usage: uvsh hash run"},
		{name: "rejects two dirs", args: []string{"uvsh", "hash", "run", "-db", "sqlite:x.db", "a", "b"}, wantErr: errUsage, wantStderr: "usage: uvsh hash run"},
		{name: "help", args: []string{"uvsh", "hash", "run", "-h"}, wantStderr: "usage: uvsh hash run"},
	})
}

func TestHashRoots(t *testing.T) {
	dsn := "sqlite:" + filepath.Join(t.TempDir(), "catalog.db")
	cli := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if err := run(t.Context(), append([]string{"uvsh"}, args...), &stdout, &stderr); err != nil {
			t.Fatalf("%q: error = %v, stderr = %q", args, err, stderr.String())
		}
		if stdout.Len() > 0 {
			t.Errorf("%q: stdout = %q, want nothing", args, stdout.String())
		}
		return stderr.String()
	}
	for _, name := range []string{"one", "two"} {
		dir := filepath.Join(t.TempDir(), name)
		must(t, os.MkdirAll(dir, 0o755))
		must(t, os.WriteFile(filepath.Join(dir, "f"), []byte(name), 0o644))
		cli("scan", "run", "-db", dsn, dir)
	}

	// Without a dir, every root.
	if s := cli("hash", "run", "-db", dsn); !strings.Contains(s, "hashed=2 changed=0 errors=0 bytes=6") {
		t.Errorf("first run summary = %q", s)
	}
	// Files that short were read whole already.
	if s := cli("hash", "run", "-db", dsn, "-full"); !strings.Contains(s, "hashed=0 ") {
		t.Errorf("full run summary = %q", s)
	}
	if s := cli("hash", "run", "-db", dsn, "-algo", "sha256", "-workers", "2"); !strings.Contains(s, "hashed=2 ") {
		t.Errorf("sha256 run summary = %q", s)
	}
	if s := cli("hash", "run", "-db", dsn); !strings.Contains(s, "hashed=0 ") {
		t.Errorf("rerun summary = %q", s)
	}
}
