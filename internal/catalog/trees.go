package catalog

import (
	"fmt"
	"strings"
	"time"
)

// Tree is a virtual tree: folders made by the user, holding files and
// folders of the roots.
type Tree struct {
	Name    string
	Created time.Time
}

// CheckTreeName enforces what "name:/path" needs to stay unambiguous: at
// least two characters, so a drive letter is never a tree, and no '/' or ':'.
func CheckTreeName(name string) error {
	if len(name) < 2 || strings.ContainsAny(name, "/:") {
		return fmt.Errorf("tree name %q: %w", name, ErrInvalidName)
	}
	return nil
}

// SplitTreePath checks p, a slash-separated path below a tree's top ("." for
// the top itself), and returns its names.
func SplitTreePath(p string) ([]string, error) {
	if p == "." {
		return nil, nil
	}
	names := strings.Split(p, "/")
	for _, name := range names {
		if name == "" || name == "." || name == ".." {
			return nil, fmt.Errorf("tree path %q: %w", p, ErrInvalidName)
		}
	}
	return names, nil
}
