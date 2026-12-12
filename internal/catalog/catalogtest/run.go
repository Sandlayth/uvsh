// Package catalogtest checks that a catalog.Catalog behaves as the interface
// documents, the way testing/slogtest checks a slog.Handler. The backend
// package's tests run it against every registered engine.
package catalogtest

import (
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
)

// Opener returns a new, empty catalog that is closed when t ends.
type Opener func(t *testing.T) catalog.Catalog

func Run(t *testing.T, open Opener) {
	for _, tt := range []struct {
		name string
		test func(*testing.T, Opener)
	}{
		{"ScanWritesTree", testScanWritesTree},
		{"ScanBatches", testScanBatches},
		{"Rescan", testRescan},
		{"ScanRootsAreSeparate", testScanRootsAreSeparate},
		{"ScanAbortDiscardsOpenBatch", testScanAbortDiscardsOpenBatch},
		{"ScanFinishAfterCancel", testScanFinishAfterCancel},
		{"ScanRejects", testScanRejects},
		{"ScanLinks", testScanLinks},
		{"ScanKindChange", testScanKindChange},

		{"Missing", testMissing},
		{"MissingNeedsCompleteScan", testMissingNeedsCompleteScan},
		{"SkipKeepsWhatWasRecorded", testSkipKeepsWhatWasRecorded},
		{"ListMissing", testListMissing},
		{"ListMissingRejects", testListMissingRejects},

		{"ScanRootOverlap", testScanRootOverlap},
		{"ScanRootOverlapConcurrent", testScanRootOverlapConcurrent},
		{"Roots", testRoots},
		{"Scans", testScans},
		{"ScansRejects", testScansRejects},

		{"ListPages", testListPages},
		{"ListInsertBeforeCursor", testListInsertBeforeCursor},
		{"ListRejects", testListRejects},
		{"Stat", testStat},
		{"ReadSnapshot", testReadSnapshot},

		{"PartialSize", testPartialSize},
		{"ListUnhashedPages", testListUnhashedPages},
		{"ListUnhashedRejects", testListUnhashedRejects},
		{"HashLevels", testHashLevels},
		{"HashStale", testHashStale},
		{"HashMissing", testHashMissing},
		{"RecordHashesRejects", testRecordHashesRejects},
		{"HashOf", testHashOf},
		{"HashRuns", testHashRuns},
		{"HashRunsRejects", testHashRunsRejects},
		{"FindDuplicates", testFindDuplicates},
		{"FindDuplicatesRejects", testFindDuplicatesRejects},
		{"FindDigest", testFindDigest},
		{"CountUnconfirmed", testCountUnconfirmed},
		{"FindName", testFindName},
		{"ListDups", testListDups},
		{"StatDups", testStatDups},

		{"Trees", testTrees},
		{"MakeDir", testMakeDir},
		{"MakeDirParents", testMakeDirParents},
		{"AddToTree", testAddToTree},
		{"ListTree", testListTree},
		{"RemoveFromTree", testRemoveFromTree},
		{"MoveInTree", testMoveInTree},
		{"CopyInTree", testCopyInTree},
	} {
		t.Run(tt.name, func(t *testing.T) { tt.test(t, open) })
	}
}
