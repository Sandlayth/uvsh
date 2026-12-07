package main

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
)

func TestTreeMkdirUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "tree", "mkdir", "Events:/2023"}, wantErr: errUsage, wantStderr: "usage: uvsh tree mkdir"},
		{name: "requires a path", args: []string{"uvsh", "tree", "mkdir", "-db", "sqlite:x.db"}, wantErr: errUsage, wantStderr: "usage: uvsh tree mkdir"},
		{name: "rejects a disk path", args: []string{"uvsh", "tree", "mkdir", "-db", "sqlite:x.db", "/data/2023"}, wantErr: errUsage, wantStderr: "usage: uvsh tree mkdir"},
		{name: "rejects two paths", args: []string{"uvsh", "tree", "mkdir", "-db", "sqlite:x.db", "Events:/a", "Events:/b"}, wantErr: errUsage, wantStderr: "usage: uvsh tree mkdir"},
		{name: "help", args: []string{"uvsh", "tree", "mkdir", "-h"}, wantStderr: "usage: uvsh tree mkdir"},
	})
}

func TestTreeMkdir(t *testing.T) {
	dsn := "sqlite:" + filepath.Join(t.TempDir(), "catalog.db")
	must(t, tree(t, "create", "-db", dsn, "Events"))
	must(t, tree(t, "mkdir", "-db", dsn, "Events:/2023"))
	must(t, tree(t, "mkdir", "-db", dsn, "Events:2023/Japan/"))
	if err := tree(t, "mkdir", "-db", dsn, "Events:/2023/Japan"); !errors.Is(err, catalog.ErrExists) {
		t.Errorf("making 2023/Japan twice: error = %v, want ErrExists", err)
	}
	if err := tree(t, "mkdir", "-db", dsn, "Events:/2024/May"); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("without its parent: error = %v, want ErrNotFound", err)
	}
	must(t, tree(t, "mkdir", "-db", dsn, "-p", "Events:/2024/May"))
	must(t, tree(t, "mkdir", "-db", dsn, "-p", "Events:/2023/Japan"))
	if err := tree(t, "mkdir", "-db", dsn, "Events:/2024/May"); !errors.Is(err, catalog.ErrExists) {
		t.Errorf("-p made 2024/May: error = %v, want ErrExists", err)
	}
	if err := tree(t, "mkdir", "-db", dsn, "Albums:/2023"); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("unknown tree: error = %v, want ErrNotFound", err)
	}
}
