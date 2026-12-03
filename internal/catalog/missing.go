package catalog

import "time"

// MissingStatus says where a missing file's content is now.
type MissingStatus int

const (
	Moved   MissingStatus = iota + 1 // in a file that appeared in the same scan
	Copied                           // in a file that was there before
	Gone                             // in no present file
	Unknown                          // can't tell yet
)

func (s MissingStatus) String() string {
	switch s {
	case Moved:
		return "moved"
	case Copied:
		return "copied"
	case Gone:
		return "gone"
	case Unknown:
		return "unknown"
	}
	return "invalid"
}

// Missing is a file a scan found missing, as that scan last saw it.
type Missing struct {
	ID      int64
	Path    string // absolute
	Size    int64
	ModTime time.Time
	Since   int64 // the scan that found it missing
	Status  MissingStatus
	Same    bool   // Moved or Copied by full digest; otherwise by size and first bytes
	Where   string // Moved or Copied: one present file with the content, absolute
}
