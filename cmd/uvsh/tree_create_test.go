package main

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
)

func TestTreeCreateUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "requires -db", args: []string{"uvsh", "tree", "create", "Events"}, wantErr: errUsage, wantStderr: "usage: uvsh tree create"},
		{name: "requires a name", args: []string{"uvsh", "tree", "create", "-db", "sqlite:x.db"}, wantErr: errUsage, wantStderr: "usage: uvsh tree create"},
		{name: "rejects two names", args: []string{"uvsh", "tree", "create", "-db", "sqlite:x.db", "a1", "b2"}, wantErr: errUsage, wantStderr: "usage: uvsh tree create"},
		{name: "help", args: []string{"uvsh", "tree", "create", "-h"}, wantStderr: "usage: uvsh tree create"},
	})
}

func TestTreeCreate(t *testing.T) {
	dsn := "sqlite:" + filepath.Join(t.TempDir(), "catalog.db")
	must(t, tree(t, "create", "-db", dsn, "Events"))
	if err := tree(t, "create", "-db", dsn, "Events"); !errors.Is(err, catalog.ErrExists) {
		t.Errorf("creating Events twice: error = %v, want ErrExists", err)
	}
	if err := tree(t, "create", "-db", dsn, "a:b"); !errors.Is(err, catalog.ErrInvalidName) {
		t.Errorf("a:b: error = %v, want ErrInvalidName", err)
	}
}
