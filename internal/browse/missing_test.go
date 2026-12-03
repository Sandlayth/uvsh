package browse

import (
	"errors"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/index"
)

func TestLastCompleteScan(t *testing.T) {
	root, c := disk(t), open(t)
	if _, err := index.Record(t.Context(), c, root, index.Options{BatchSize: 1000}); err != nil {
		t.Fatal(err)
	}
	complete, err := LastCompleteScan(t.Context(), c, root, 1)
	must(t, err)

	// Newer scans that never finished, or stopped early, are passed over.
	w, err := c.BeginScan(t.Context(), root, catalog.ScanOptions{BatchSize: 1})
	must(t, err)
	w.Abort()
	w, err = c.BeginScan(t.Context(), root, catalog.ScanOptions{BatchSize: 1})
	must(t, err)
	_, err = w.Finish(t.Context(), false)
	must(t, err)
	if got, err := LastCompleteScan(t.Context(), c, root, 1); err != nil || got != complete {
		t.Errorf("LastCompleteScan = %d, %v; want %d", got, err, complete)
	}

	if _, err := LastCompleteScan(t.Context(), c, t.TempDir(), 1); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("unknown root: error = %v, want ErrNotFound", err)
	}
}
