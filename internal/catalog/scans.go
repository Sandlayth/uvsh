package catalog

import "time"

// Scan is the record of one scan of a root.
type Scan struct {
	ID       int64
	Root     string
	Started  time.Time
	Finished time.Time // zero while running, or if the scan never finished
	Complete bool      // the whole tree was walked
	Excludes []string
	Stats    ScanStats // set once finished; Batches isn't kept
}
