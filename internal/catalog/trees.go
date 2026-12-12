package catalog

import (
	"fmt"
	"strings"
	"time"

	"github.com/sandlayth/uvsh/internal/uvsh"
)

// Tree is a virtual tree: folders made by the user, holding files and
// folders of the roots.
type Tree struct {
	Name    string
	Created time.Time
}

// TreeEntry is a node of a tree: a folder, dated when it was made, or a
// file, as the catalog last saw it on disk.
type TreeEntry struct {
	uvsh.Entry
	ID      int64  // the node's
	Source  string // the file's disk path; "" for a folder
	Missing bool   // the file went missing from the disk
}

// TreeCursor is where a listing of a folder stopped: names repeat, so the
// node's id goes with it.
type TreeCursor struct {
	Name string
	ID   int64
}

// AddStats counts what AddToTree or CopyInTree added, what it skipped as
// already there, and the links it left out.
type AddStats struct {
	Folders, Files, Skipped, Links int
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
