package index

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/digest"
)

// diskFiles are the regular files disk writes, each holding its own path.
var diskFiles = []string{"a/b/c/deep.txt", "a/b/x.txt", "a/m.txt", "a/z/last.txt", "B.txt", "b.txt", "new\nline/f", "\xff.bin"}

func scanned(t *testing.T) (string, catalog.Catalog) {
	t.Helper()
	root, c := disk(t), open(t)
	_, err := Record(t.Context(), c, root, Options{BatchSize: 1000})
	must(t, err)
	return root, c
}

func hashOpts(full bool, workers int) HashOptions {
	return HashOptions{Algo: digest.Default, Full: full, Workers: workers, BufSize: 4, BatchSize: 3}
}

// checkHashes compares the stored hash of each file with one computed from
// its content, so a digest recorded on the wrong entry shows up.
func checkHashes(t *testing.T, c catalog.Catalog, root, algo string, full bool, files []string) {
	t.Helper()
	info, err := c.Info(t.Context())
	must(t, err)
	sum := map[string]func([]byte) []byte{
		"sha1":   func(b []byte) []byte { s := sha1.Sum(b); return s[:] },
		"sha256": func(b []byte) []byte { s := sha256.Sum256(b); return s[:] },
	}[algo]
	for _, f := range files {
		content, err := os.ReadFile(filepath.Join(root, f))
		must(t, err)
		h, err := c.HashOf(t.Context(), filepath.Join(root, f), algo)
		if err != nil {
			t.Errorf("%q: %v", f, err)
			continue
		}
		got := h.FullDigest
		if !full && int64(len(content)) > info.PartialSize {
			got, content = h.PartialDigest, content[:info.PartialSize]
		}
		if !bytes.Equal(got, sum(content)) {
			t.Errorf("%q: stored %x, want %x", f, got, sum(content))
		}
	}
}

// checkRun compares the catalog's record of rep's run with what it was asked
// and what it reported.
func checkRun(t *testing.T, c catalog.Catalog, rep HashReport, dir string, opts HashOptions, complete bool) {
	t.Helper()
	runs, err := c.HashRuns(t.Context(), rep.Root, 0, 1)
	must(t, err)
	want := catalog.HashRunOptions{Dir: dir, Algo: opts.Algo, Full: opts.Full, Workers: opts.Workers}
	if len(runs) != 1 || runs[0].ID != rep.Run || runs[0].Options != want || runs[0].Complete != complete ||
		runs[0].Finished.IsZero() || runs[0].Stats != rep.HashStats {
		t.Errorf("recorded runs = %+v; want run %d with %+v, complete %v and %+v", runs, rep.Run, want, complete, rep.HashStats)
	}
}

func TestHash(t *testing.T) {
	root, c := scanned(t)
	const partialSize = 4 // shorter than every file
	must(t, c.SetPartialSize(t.Context(), partialSize))
	for _, tt := range []struct {
		algo    string
		full    bool
		workers int
	}{{"sha1", false, 1}, {"sha256", true, 4}} {
		opts := hashOpts(tt.full, tt.workers)
		opts.Algo = tt.algo
		rep, err := Hash(t.Context(), c, root, opts)
		must(t, err)
		var bytes int64
		for _, f := range diskFiles {
			if tt.full {
				bytes += int64(len(f))
			} else {
				bytes += partialSize
			}
		}
		if rep.Hashed != len(diskFiles) || rep.Changed != 0 || rep.Failed != 0 || rep.Bytes != bytes {
			t.Errorf("%+v: report = %+v, want %d files and %d bytes", tt, rep, len(diskFiles), bytes)
		}
		checkHashes(t, c, root, tt.algo, tt.full, diskFiles)
		checkRun(t, c, rep, ".", opts, true)

		rep, err = Hash(t.Context(), c, root, opts)
		must(t, err)
		if rep.Hashed != 0 {
			t.Errorf("%+v: second run hashed %d, want 0", tt, rep.Hashed)
		}
	}
}

// A partial hash of a file no longer than the partial size covers it all, so
// it is recorded as full and a full run doesn't read the file again.

func TestHashSmallFiles(t *testing.T) {
	root, c := scanned(t)
	const partialSize = 9 // a/b/x.txt's length: it and 4 shorter files fit
	must(t, c.SetPartialSize(t.Context(), partialSize))
	rep, err := Hash(t.Context(), c, root, hashOpts(false, 2))
	must(t, err)
	if rep.Hashed != len(diskFiles) || rep.Bytes != 9+7+5+5+5+3*partialSize {
		t.Errorf("partial run: report = %+v, want %d files and %d bytes", rep, len(diskFiles), 9+7+5+5+5+3*partialSize)
	}
	checkHashes(t, c, root, digest.Default, false, diskFiles)

	rep, err = Hash(t.Context(), c, root, hashOpts(true, 2))
	must(t, err)
	if rep.Hashed != 3 || rep.Bytes != 14+12+10 {
		t.Errorf("full run: report = %+v, want the 3 longer files and their %d bytes", rep, 14+12+10)
	}
	checkHashes(t, c, root, digest.Default, true, diskFiles)
}

func TestHashSubdir(t *testing.T) {
	root, c := scanned(t)
	rep, err := Hash(t.Context(), c, filepath.Join(root, "a/b"), hashOpts(false, 2))
	must(t, err)
	checkRun(t, c, rep, "a/b", hashOpts(false, 2), true)
	if rep.Hashed != 2 || rep.Root != root {
		t.Errorf("report = %+v, want a/b's 2 files hashed in root %s", rep, root)
	}
	checkHashes(t, c, root, digest.Default, false, []string{"a/b/c/deep.txt", "a/b/x.txt"})
	if _, err := c.HashOf(t.Context(), filepath.Join(root, "a/m.txt"), digest.Default); !errors.Is(err, catalog.ErrNotHashed) {
		t.Errorf("a/m.txt outside a/b: error = %v, want ErrNotHashed", err)
	}
}

func TestBelow(t *testing.T) {
	for _, tt := range []struct {
		dir, p string
		want   bool
	}{
		{".", "x", true},
		{"a/b", "a/b", true},
		{"a/b", "a/b/c", true},
		{"a/b", "a/bc/d", false},
		{"a/b", "a", false},
	} {
		if got := below(tt.dir, tt.p); got != tt.want {
			t.Errorf("below(%q, %q) = %v, want %v", tt.dir, tt.p, got, tt.want)
		}
	}
}

func TestHashNotScanned(t *testing.T) {
	_, c := scanned(t)
	if _, err := Hash(t.Context(), c, t.TempDir(), hashOpts(false, 1)); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
	if runs, err := c.HashRuns(t.Context(), "", 0, 10); err != nil || len(runs) != 0 {
		t.Errorf("runs = %+v, %v; want none recorded", runs, err)
	}
}

func TestHashChangedSinceScan(t *testing.T) {
	root, c := scanned(t)
	must(t, os.WriteFile(filepath.Join(root, "b.txt"), []byte("longer than before"), 0o644))
	var skipped []error
	opts := hashOpts(false, 2)
	opts.OnSkip = func(err error) { skipped = append(skipped, err) }
	rep, err := Hash(t.Context(), c, root, opts)
	must(t, err)
	if rep.Hashed != len(diskFiles)-1 || rep.Changed != 1 || len(skipped) != 1 || !errors.Is(skipped[0], digest.ErrChanged) {
		t.Errorf("report = %+v, skipped %v; want b.txt changed", rep, skipped)
	}

	_, err = Record(t.Context(), c, root, Options{BatchSize: 1000})
	must(t, err)
	rep, err = Hash(t.Context(), c, root, opts)
	must(t, err)
	if rep.Hashed != 1 {
		t.Errorf("after the rescan: hashed %d, want b.txt", rep.Hashed)
	}
	checkHashes(t, c, root, digest.Default, false, []string{"b.txt"})
}

func TestHashUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses file permissions")
	}
	root, c := scanned(t)
	locked := filepath.Join(root, "a/m.txt")
	must(t, os.Chmod(locked, 0))
	t.Cleanup(func() { os.Chmod(locked, 0o644) })
	rep, err := Hash(t.Context(), c, root, hashOpts(false, 1))
	must(t, err)
	if rep.Failed != 1 || rep.Hashed != len(diskFiles)-1 {
		t.Errorf("report = %+v, want a/m.txt failed and the rest hashed", rep)
	}
}

// interrupting cancels its ctx after the first batch of hashes is recorded,
// as Ctrl-C would.

type interrupting struct {
	catalog.Catalog
	cancel context.CancelFunc
}

func (c *interrupting) RecordHashes(ctx context.Context, hs []catalog.Hash) error {
	err := c.Catalog.RecordHashes(ctx, hs)
	c.cancel()
	return err
}

func TestHashInterrupted(t *testing.T) {
	root, c := scanned(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	rep, err := Hash(ctx, &interrupting{Catalog: c, cancel: cancel}, root, hashOpts(false, 2))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if rep.Hashed < 3 || rep.Hashed == len(diskFiles) || rep.Failed != 0 {
		t.Fatalf("report = %+v, want the first batch of 3 hashed, not everything, and no file blamed", rep)
	}
	checkRun(t, c, rep, ".", hashOpts(false, 2), false)
	// Whatever was reported hashed is in the catalog: the next run does the rest.
	rest, err := Hash(t.Context(), c, root, hashOpts(false, 2))
	must(t, err)
	if rep.Hashed+rest.Hashed != len(diskFiles) {
		t.Errorf("hashed %d then %d, want %d in all", rep.Hashed, rest.Hashed, len(diskFiles))
	}
	checkHashes(t, c, root, digest.Default, false, diskFiles)
}

// Ctrl-C while hashes wait in an unfilled batch: they are still recorded,
// and files cut short by the cancel aren't counted as failures.

func TestHashInterruptedMidBatch(t *testing.T) {
	root, c := scanned(t)
	must(t, os.WriteFile(filepath.Join(root, "a/b/x.txt"), []byte("changed"), 0o644))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	opts := hashOpts(false, 1)
	opts.BatchSize = 1000
	opts.OnSkip = func(error) { cancel() }
	rep, err := Hash(ctx, c, root, opts)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	// One worker hashes in walk order: B.txt and a/b/c/deep.txt come first.
	if rep.Hashed < 2 || rep.Changed != 1 || rep.Failed != 0 {
		t.Errorf("report = %+v, want the 2 files before a/b/x.txt hashed, 1 changed, 0 failed", rep)
	}
	checkHashes(t, c, root, digest.Default, false, []string{"B.txt", "a/b/c/deep.txt"})
}

// A failed write stops the run with that error.

type failingWrites struct{ catalog.Catalog }

var errWrite = errors.New("disk full")

func (failingWrites) RecordHashes(context.Context, []catalog.Hash) error { return errWrite }

func TestHashWriteFails(t *testing.T) {
	root, c := scanned(t)
	rep, err := Hash(t.Context(), failingWrites{c}, root, hashOpts(false, 2))
	if !errors.Is(err, errWrite) || rep.Hashed != 0 {
		t.Errorf("report = %+v, error = %v; want nothing hashed and %v", rep, err, errWrite)
	}
	checkRun(t, c, rep, ".", hashOpts(false, 2), false)
	if !slices.Equal([]int{rep.Changed, rep.Failed}, []int{0, 0}) {
		t.Errorf("report = %+v, want no file blamed", rep)
	}
}

// A run whose end can't be recorded reports it.

type failingFinish struct{ catalog.Catalog }

func (failingFinish) FinishHashRun(context.Context, int64, bool, catalog.HashStats) error {
	return errWrite
}

func TestHashFinishFails(t *testing.T) {
	root, c := scanned(t)
	rep, err := Hash(t.Context(), failingFinish{c}, root, hashOpts(false, 1))
	if !errors.Is(err, errWrite) || rep.Hashed != len(diskFiles) {
		t.Errorf("report = %+v, error = %v; want everything hashed and %v", rep, err, errWrite)
	}
}
