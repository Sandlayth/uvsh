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

func TestInitUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "init"}, wantErr: errUsage, wantStderr: "usage: uvsh init"},
		{name: "rejects a negative partial size", args: []string{"uvsh", "init", "-db", "x.db", "-partial-size", "-1"}, wantErr: errUsage, wantStderr: "usage: uvsh init"},
		{name: "rejects extra args", args: []string{"uvsh", "init", "-db", "x.db", "extra"}, wantErr: errUsage, wantStderr: "usage: uvsh init"},
		{name: "help", args: []string{"uvsh", "init", "-h"}, wantStderr: "usage: uvsh init"},
		{name: "help lists backends", args: []string{"uvsh", "init", "-h"}, wantStderr: "backends: sqlite"},
	})
}

func TestInit(t *testing.T) {
	dsn := "sqlite:" + filepath.Join(t.TempDir(), "catalog.db")

	// Twice: the first run creates the catalog, the second must find it up to date.
	for range 2 {
		var stdout, stderr bytes.Buffer
		if err := run(t.Context(), []string{"uvsh", "init", "-db", dsn}, &stdout, &stderr); err != nil {
			t.Fatalf("run() error = %v, stderr = %q", err, stderr.String())
		}
		if !regexp.MustCompile(`schema v[0-9]+, partial hashes of 65536 bytes\n`).MatchString(stdout.String()) {
			t.Errorf("stdout = %q, want a schema version and the default partial size", stdout.String())
		}
	}
}

func TestInitPartialSize(t *testing.T) {
	dsn := "sqlite:" + filepath.Join(t.TempDir(), "catalog.db")
	cli := func(args ...string) (string, error) {
		var stdout, stderr bytes.Buffer
		err := run(t.Context(), append([]string{"uvsh"}, args...), &stdout, &stderr)
		return stdout.String(), err
	}
	if out, err := cli("init", "-db", dsn, "-partial-size", "4096"); err != nil || !strings.Contains(out, "of 4096 bytes") {
		t.Fatalf("init -partial-size 4096: %q, %v", out, err)
	}
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o644))
	for _, args := range [][]string{{"scan", "run", "-db", dsn, dir}, {"hash", "run", "-db", dsn}} {
		if _, err := cli(args...); err != nil {
			t.Fatalf("%q: %v", args, err)
		}
	}
	if _, err := cli("init", "-db", dsn, "-partial-size", "8192"); !errors.Is(err, catalog.ErrHashed) {
		t.Errorf("changing it after hashing: error = %v, want ErrHashed", err)
	}
	if out, err := cli("init", "-db", dsn); err != nil || !strings.Contains(out, "of 4096 bytes") {
		t.Errorf("init without the flag: %q, %v; want 4096 kept", out, err)
	}
}

func TestInitMissingDirectory(t *testing.T) {
	dsn := "sqlite:" + filepath.Join(t.TempDir(), "missing", "catalog.db")
	var stdout, stderr bytes.Buffer
	err := run(t.Context(), []string{"uvsh", "init", "-db", dsn}, &stdout, &stderr)
	if err == nil || errors.Is(err, errUsage) {
		t.Fatalf("run() error = %v, want a non-usage error", err)
	}
}

func TestInitUnsupportedBackend(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run(t.Context(), []string{"uvsh", "init", "-db", "thallaja://localhost/uvsh"}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "supported: sqlite") {
		t.Fatalf("run() error = %v, want an unsupported-backend error listing sqlite", err)
	}
}
