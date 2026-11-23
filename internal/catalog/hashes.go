package catalog

import "time"

// HashSpec says which hash a run wants. A full hash also satisfies a partial
// one.
type HashSpec struct {
	Algo string
	Full bool
}

// HashJob is a file that needs hashing, as the catalog last saw it.
type HashJob struct {
	ID      int64
	Path    string // relative to the root
	Size    int64
	ModTime time.Time
}

// Hash is what reading a file produced: one digest, partial or full. Size
// and ModTime are the file's when it was read: the hash counts only while
// they match its entry.
type Hash struct {
	EntryID       int64
	Algo          string
	PartialDigest []byte
	FullDigest    []byte
	Size          int64
	ModTime       time.Time
}
