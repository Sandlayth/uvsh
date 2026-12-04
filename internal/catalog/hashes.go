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

// HashRunOptions are what a hash run was asked to do.
type HashRunOptions struct {
	Dir     string // relative to the root: "." for all of it
	Algo    string
	Full    bool
	Workers int
}

// HashStats count what a hash run did with the files it went through.
type HashStats struct {
	Hashed  int   // recorded in the catalog
	Changed int   // changed since the last scan: rescan, then hash again
	Failed  int   // couldn't be read
	Bytes   int64 // read from disk
}

// HashRun is the record of one hash run of a root.
type HashRun struct {
	ID       int64
	Root     string
	Options  HashRunOptions
	Started  time.Time
	Finished time.Time // zero while running, or if the run never finished
	Complete bool      // it went through every file it had to
	Stats    HashStats // set once finished
}
