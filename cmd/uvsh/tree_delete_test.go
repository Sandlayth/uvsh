package main

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
)

func TestTreeDeleteUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "tree", "delete", "Events"}, wantErr: errUsage, wantStderr: "usage: uvsh tree delete"},
		{name: "requires a name", args: []string{"uvsh", "tree", "delete", "-db", "sqlite:x.db"}, wantErr: errUsage, wantStderr: "usage: uvsh tree delete"},
		{name: "rejects two names", args: []string{"uvsh", "tree", "delete", "-db", "sqlite:x.db", "a1", "b2"}, wantErr: errUsage, wantStderr: "usage: uvsh tree delete"},
		{name: "help", args: []string{"uvsh", "tree", "delete", "-h"}, wantStderr: "usage: uvsh tree delete"},
	})
}

func TestTreeDelete(t *testing.T) {
	dsn := "sqlite:" + filepath.Join(t.TempDir(), "catalog.db")
	must(t, tree(t, "create", "-db", dsn, "Events"))
	must(t, tree(t, "create", "-db", dsn, "Albums"))
	must(t, tree(t, "mkdir", "-db", dsn, "Events:/2023"))
	if err := tree(t, "delete", "-db", dsn, "Events"); !errors.Is(err, catalog.ErrNotEmpty) {
		t.Errorf("deleting Events with a folder: error = %v, want ErrNotEmpty", err)
	}
	must(t, tree(t, "delete", "-db", dsn, "-force", "Events"))
	must(t, tree(t, "delete", "-db", dsn, "Albums"))
	if err := tree(t, "delete", "-db", dsn, "Events"); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("deleting Events twice: error = %v, want ErrNotFound", err)
	}
	if got, err := ls(t, "-db", dsn); err != nil || got != "" {
		t.Errorf("ls = %q, %v; want no tree left", got, err)
	}
}
