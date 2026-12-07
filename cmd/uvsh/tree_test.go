package main

import (
	"bytes"
	"testing"
)

// tree runs uvsh tree with args.
func tree(t *testing.T, args ...string) error {
	t.Helper()
	var stdout, stderr bytes.Buffer
	return run(t.Context(), append([]string{"uvsh", "tree"}, args...), &stdout, &stderr)
}

func TestTreePath(t *testing.T) {
	for _, tt := range []struct {
		in, tree, p string
		ok          bool
	}{
		{"Events:", "Events", ".", true},
		{"Events:/", "Events", ".", true},
		{"Events:/2023/Japan", "Events", "2023/Japan", true},
		{"Events:2023/Japan/", "Events", "2023/Japan", true},
		{"Events://2023/./x/..", "Events", "2023", true},
		{"Events:/a:b", "Events", "a:b", true},
		{"my trip:/x", "my trip", "x", true},
		{"/data/a:b", "", "", false},
		{"./foo:", "", "", false},
		{"C:/data", "", "", false},
		{":/x", "", "", false},
		{"Events", "", "", false},
	} {
		tree, p, ok := treePath(tt.in)
		if tree != tt.tree || p != tt.p || ok != tt.ok {
			t.Errorf("treePath(%q) = %q, %q, %v; want %q, %q, %v", tt.in, tree, p, ok, tt.tree, tt.p, tt.ok)
		}
	}
}
