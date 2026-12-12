// Package catalog is the contract between UVSH and its storage engines: the
// interface each engine implements and the rules all of them enforce (see the
// backend, sqlite and catalogtest subpackages).
package catalog

import (
	"context"
	"errors"
	"time"

	"github.com/sandlayth/uvsh/internal/uvsh"
)

var (
	ErrSchemaTooNew = errors.New("catalog schema is newer than this binary")
	ErrNotFound     = errors.New("not in the catalog")
	ErrNotDir       = errors.New("not a directory")
	ErrRootOverlap  = errors.New("overlaps the registered root")
	ErrHashed       = errors.New("catalog already holds hashes")
	ErrNotHashed    = errors.New("no valid hash")
	ErrNotFile      = errors.New("not a file")
	ErrExists       = errors.New("already exists")
	ErrInvalidName  = errors.New("invalid name")
	ErrNotEmpty     = errors.New("not empty")
	ErrIsLink       = errors.New("is a symlink")
	ErrIsTop        = errors.New("is a tree's top folder")
	ErrOtherTree    = errors.New("in another tree")
	ErrIntoItself   = errors.New("would go inside itself")
)

// Catalog is what every storage engine provides.
type Catalog interface {
	Info(ctx context.Context) (Info, error)
	// BeginScan registers root (an absolute path) and returns a writer for one
	// walk of it.
	BeginScan(ctx context.Context, root string, opts ScanOptions) (ScanWriter, error)
	Roots(ctx context.Context) ([]Root, error)
	// Scans returns up to limit scans of root, or of every root if it is "",
	// with ids below before (0: no bound), newest first.
	Scans(ctx context.Context, root string, before int64, limit int) ([]Scan, error)
	// Stat returns the entry at path. Its Path is its base name.
	Stat(ctx context.Context, path string) (uvsh.Entry, error)
	// List returns up to limit entries of the dir at path whose names sort
	// after after, in byte order. Their Path is their name.
	List(ctx context.Context, path string, after string, limit int) ([]uvsh.Entry, error)
	// Read runs fn with lookups that all see one snapshot of the catalog, so
	// a multi-step read can't straddle a scan's commit. The Lookup is only
	// valid during fn.
	Read(ctx context.Context, fn func(Lookup) error) error
	// SetPartialSize sets how many leading bytes a partial hash covers. Once
	// any hash is recorded, changing it fails with ErrHashed: partials of
	// different sizes can't be compared.
	SetPartialSize(ctx context.Context, n int64) error
	// ListUnhashed returns up to limit present files of root, with ids above
	// after, in id order, that have no valid hash for spec.
	ListUnhashed(ctx context.Context, root string, spec HashSpec, after int64, limit int) ([]HashJob, error)
	// RecordHashes stores hs in one transaction, replacing each file's
	// previous hash for the same algorithm.
	RecordHashes(ctx context.Context, hs []Hash) error
	// BeginHashRun records the start of a hash run of root and returns its id.
	BeginHashRun(ctx context.Context, root string, opts HashRunOptions) (int64, error)
	// FinishHashRun records the end of the hash run id. Like ScanWriter.Finish,
	// it must still work after a Ctrl-C: callers pass a ctx that isn't cancelled.
	FinishHashRun(ctx context.Context, id int64, complete bool, stats HashStats) error
	// HashRuns returns up to limit hash runs of root, or of every root if it is
	// "", with ids below before (0: no bound), newest first.
	HashRuns(ctx context.Context, root string, before int64, limit int) ([]HashRun, error)
	// HashOf returns the valid hash for algo of the file at path, or
	// ErrNotHashed if it has none.
	HashOf(ctx context.Context, path, algo string) (Hash, error)
	// FindDigest returns up to limit present files, with ids above after, in
	// id order, whose valid full digest for algo is digest.
	FindDigest(ctx context.Context, algo string, digest []byte, after int64, limit int) ([]Found, error)
	// FindName returns up to limit present entries of any kind, with ids
	// above after, in id order, whose name matches pattern, in path.Match
	// syntax like scan excludes.
	FindName(ctx context.Context, pattern string, after int64, limit int) ([]Found, error)
	// CountUnconfirmed returns how many present non-empty files have no valid
	// full digest for algo: FindDigest can't tell whether they match.
	CountUnconfirmed(ctx context.Context, algo string) (int, error)
	// ListDups is List with, for each non-empty file, how many duplicates
	// under spec it has in its own root and in the others.
	ListDups(ctx context.Context, path string, spec DuplicateSpec, after string, limit int) ([]DupEntry, error)
	// StatDups is Stat with the same counts.
	StatDups(ctx context.Context, path string, spec DuplicateSpec) (DupEntry, error)
	// ListMissing returns up to limit non-empty files of root, with ids above
	// after, in id order, that the complete scan with id scan found missing,
	// each with where its content is now under spec.
	ListMissing(ctx context.Context, root string, scan int64, spec DuplicateSpec, after int64, limit int) ([]Missing, error)
	// FindDuplicates returns up to limit present files, with ids above after,
	// in id order, whose content matches the file at path under spec.
	FindDuplicates(ctx context.Context, path string, spec DuplicateSpec, after int64, limit int) ([]Duplicate, error)
	// CreateTree makes an empty tree, named as CheckTreeName requires.
	CreateTree(ctx context.Context, name string) error
	// DeleteTree removes the tree. Unless force, one that holds anything
	// fails with ErrNotEmpty. The entries it showed stay in the catalog.
	DeleteTree(ctx context.Context, name string, force bool) error
	// Trees returns every tree, by name.
	Trees(ctx context.Context) ([]Tree, error)
	// MakeDir makes a folder at p in tree, a path as SplitTreePath takes it.
	// Its parent must already be a folder made in the tree, and p must not
	// exist; with parents, the missing parents are made too, and a folder
	// already at p is fine.
	MakeDir(ctx context.Context, tree, p string, parents bool) error
	// AddToTree adds the file at path, an absolute disk path in the catalog,
	// to the folder dir of tree, under its own name. A dir becomes a folder
	// of the same name, holding in turn what the dir holds; links in it are
	// skipped. What is already there fails with ErrExists, unless merge:
	// existing folders are then reused, and the files already in them skipped.
	AddToTree(ctx context.Context, tree, dir, path string, merge bool) (AddStats, error)
	// StatTree returns every node at p in tree: the folder of that name
	// first, if there is one, then the files of that name in id order. Their
	// Path is their name, or "." for the top.
	StatTree(ctx context.Context, tree, p string) ([]TreeEntry, error)
	// ListTree returns up to limit nodes of the folder at p in tree that
	// sort after after, by name then id. Files whose entry went missing are
	// listed too.
	ListTree(ctx context.Context, tree, p string, after TreeCursor, limit int) ([]TreeEntry, error)
	// RemoveFromTree removes the node id from its tree. A folder that holds
	// anything fails with ErrNotEmpty, unless recursive: then all it holds
	// goes too. Disks and entries are left as they are.
	RemoveFromTree(ctx context.Context, id int64, recursive bool) error
	// MoveInTree puts the node id in the folder to, of the same tree, under
	// the same name. A folder of that name, or the same file, already there
	// fails with ErrExists, unless merge: a folder is then merged in, and a
	// file already there is dropped from where it was.
	MoveInTree(ctx context.Context, id, to int64, merge bool) error
	// CopyInTree copies the node id, and all a folder holds, into the folder
	// to, of any tree, under the same name. What is already there fails
	// with ErrExists, unless merge: as for AddToTree, existing folders are
	// then reused, and the files already in them skipped.
	CopyInTree(ctx context.Context, id, to int64, merge bool) (AddStats, error)
	Close() error
}

type Root struct {
	Path  string
	Added time.Time
}

// Info describes the state of an opened catalog.
type Info struct {
	SchemaVersion int
	PartialSize   int64
}

type ScanOptions struct {
	// BatchSize is how many entries are written per transaction.
	BatchSize int
	// Excludes are the patterns the walk applies, kept with the scan's record.
	Excludes []string
}

// ScanWriter records one walk. Entries must arrive parents first, as a
// depth-first walk yields them, starting with the root dir ".". A catalog
// runs one scan at a time: BeginScan waits for the previous one to end.
type ScanWriter interface {
	// Add records e, whose Path is relative to the scanned root. Other kinds
	// are rejected.
	Add(ctx context.Context, e uvsh.Entry) error
	// Skip reports that the entry at path couldn't be read: what the catalog
	// holds at and below it is kept as is rather than marked missing.
	Skip(ctx context.Context, path string) error
	// Finish commits the last batch and reports what was written. complete
	// says the whole tree was walked; only then are the root's entries this
	// scan didn't see marked missing. It must still commit after the walk's
	// ctx was cancelled (Ctrl-C): callers pass a ctx that isn't, e.g.
	// context.WithoutCancel(walkCtx).
	Finish(ctx context.Context, complete bool) (ScanStats, error)
	// Abort discards the uncommitted batch. It is a no-op after Finish, so it
	// can always be deferred.
	Abort()
}

// ScanStats counts, per kind, entries inserted, changed or back from missing
// (Written) and entries already up to date (Unchanged); then the entries
// newly marked missing, the paths skipped and the committed transactions.
type ScanStats struct {
	Written, Unchanged map[uvsh.Kind]int
	Missing            int
	Skipped            int
	Batches            int
}
