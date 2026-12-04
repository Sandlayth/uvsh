package catalog

import "github.com/sandlayth/uvsh/internal/uvsh"

// DuplicateSpec says what makes two files duplicates. The file searched for
// sets the level: with a full hash, files with the same full digest; with a
// partial one, files of the same size with the same partial digest. Empty
// files have none: they hold no content.
type DuplicateSpec struct {
	Algo     string
	SameName bool // the base names must be equal too
}

type Duplicate struct {
	ID       int64
	Path     string // absolute
	Same     bool   // by full digest; otherwise only the size and first bytes match
	Internal bool   // in the same root as the file searched for
}

// DupEntry is an entry with, for a non-empty file, how many duplicates it
// has in its own root and in the others.
type DupEntry struct {
	uvsh.Entry
	Counted            bool // a non-empty file
	Internal, External Range
}

// Range is a count known to lie between Min and Max. Min counts confirmed
// duplicates: files with the same full digest. Max leaves out the files a
// digest rules out; an empty range proves the file has none.
type Range struct{ Min, Max int }

// Found is an entry a find matched.
type Found struct {
	ID   int64
	Path string // absolute
	Kind uvsh.Kind
}
