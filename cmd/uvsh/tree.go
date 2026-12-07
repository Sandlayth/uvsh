package main

import (
	"path"
	"strings"

	"github.com/sandlayth/uvsh/internal/catalog"
)

// treePath splits "name:/path" into a tree's name and a path below its top,
// as catalog.SplitTreePath takes it. ok is false for anything else: a disk
// path, which a folder named "foo:" can still be through "./foo:".
func treePath(s string) (tree, p string, ok bool) {
	tree, rest, ok := strings.Cut(s, ":")
	if !ok || catalog.CheckTreeName(tree) != nil {
		return "", "", false
	}
	if p = path.Clean("/" + rest)[1:]; p == "" {
		p = "."
	}
	return tree, p, true
}
