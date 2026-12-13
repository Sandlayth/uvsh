package digest

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

const partialSize = 64

// setup writes files into a new dir and returns it opened as a root.
func setup(t *testing.T, files map[string][]byte) (*os.Root, string) {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r, dir
}

// hashFile hashes name as it is on disk now.
func hashFile(t *testing.T, h *Hasher, r *os.Root, name string) ([]byte, error) {
	t.Helper()
	fi, err := r.Lstat(name)
	if err != nil {
		t.Fatal(err)
	}
	return h.File(t.Context(), r, name, fi.Size(), fi.ModTime())
}

func newHasher(t *testing.T, algo string, full bool, bufSize int) *Hasher {
	t.Helper()
	h, err := New(algo, partialSize, full, bufSize)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestFile(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789"), 100)
	files := map[string][]byte{
		"empty": {},
		"short": data[:10],
		"exact": data[:partialSize],
		"long":  data,
	}
	r, _ := setup(t, files)
	sums := map[string]func([]byte) []byte{
		"sha1":   func(b []byte) []byte { s := sha1.Sum(b); return s[:] },
		"sha256": func(b []byte) []byte { s := sha256.Sum256(b); return s[:] },
	}
	for algo, sum := range sums {
		for _, full := range []bool{false, true} {
			// A buffer smaller than the prefix makes reads stop mid-way.
			h := newHasher(t, algo, full, 7)
			for name, content := range files { // map order: the Hasher must reset between files
				want := content
				if !full {
					want = content[:min(len(content), partialSize)]
				}
				got, err := hashFile(t, h, r, name)
				if err != nil {
					t.Fatalf("%s full=%v %s: %v", algo, full, name, err)
				}
				if !bytes.Equal(got, sum(want)) {
					t.Errorf("%s full=%v %s: got %x, want %x", algo, full, name, got, sum(want))
				}
			}
		}
	}
}

func TestNewRejects(t *testing.T) {
	for _, tt := range []struct {
		algo         string
		partial, buf int
	}{{"md5", 1, 1}, {"", 1, 1}, {"sha1", 0, 1}, {"sha1", 1, 0}} {
		if _, err := New(tt.algo, int64(tt.partial), false, tt.buf); err == nil {
			t.Errorf("New(%q, %d, %d) succeeded", tt.algo, tt.partial, tt.buf)
		}
	}
	if got := Algorithms(); !slices.Contains(got, Default) {
		t.Errorf("Algorithms() = %q, missing the default %q", got, Default)
	}
}

// The file must still be what the scan saw.

func TestFileChanged(t *testing.T) {
	r, dir := setup(t, map[string][]byte{"f": []byte("hello"), "other": []byte("hello, world")})
	fi, err := os.Stat(filepath.Join(dir, "f"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	// What a scan would have recorded, had these been files.
	as := func(name string) os.FileInfo {
		fi, err := r.Lstat(name)
		if err != nil {
			t.Fatal(err)
		}
		return fi
	}
	dirFI, fifoFI := as("dir"), as("fifo")
	h := newHasher(t, Default, true, 1024)
	for _, tt := range []struct {
		name, path string
		size       int64
		mtime      time.Time
	}{
		{"size", "f", fi.Size() + 1, fi.ModTime()},
		{"mtime", "f", fi.Size(), fi.ModTime().Add(time.Nanosecond)},
		{"now a link", "link", fi.Size(), fi.ModTime()},
		{"now a dir", "dir", dirFI.Size(), dirFI.ModTime()},
		{"now a fifo", "fifo", fifoFI.Size(), fifoFI.ModTime()}, // must not block waiting for a writer
	} {
		if _, err := h.File(t.Context(), r, tt.path, tt.size, tt.mtime); !errors.Is(err, ErrChanged) {
			t.Errorf("%s: error = %v, want ErrChanged", tt.name, err)
		}
	}
}

func TestFileStaysInRoot(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, dir := setup(t, nil)
	if err := os.Symlink(outside, filepath.Join(dir, "escape")); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(outside)
	if err != nil {
		t.Fatal(err)
	}
	h := newHasher(t, Default, true, 1024)
	if _, err := h.File(t.Context(), r, "escape", fi.Size(), fi.ModTime()); err == nil || errors.Is(err, ErrChanged) {
		t.Errorf("error = %v, want the root to refuse", err)
	}
}

func TestFileCancelled(t *testing.T) {
	r, _ := setup(t, map[string][]byte{"f": make([]byte, 1000)})
	fi, err := r.Stat("f")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	h := newHasher(t, Default, true, 10)
	if _, err := h.File(ctx, r, "f", fi.Size(), fi.ModTime()); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}

func TestSize(t *testing.T) {
	for algo, want := range map[string]int{"sha1": sha1.Size, "sha256": sha256.Size, "md5": 0} {
		if got := Size(algo); got != want {
			t.Errorf("Size(%s) = %d, want %d", algo, got, want)
		}
	}
}

// A file past 2 GiB must open on 32-bit systems too: os.Root's openat
// doesn't add O_LARGEFILE there, and the kernel then refuses with EOVERFLOW.
func TestLargeFile(t *testing.T) {
	r, dir := setup(t, nil)
	f, err := os.Create(filepath.Join(dir, "big"))
	if err != nil {
		t.Fatal(err)
	}
	// Sparse: it takes no space, and its first bytes read as zeros.
	if err := f.Truncate(3 << 30); err != nil {
		f.Close()
		t.Skipf("no sparse file here: %v", err)
	}
	f.Close()
	h, err := New("sha1", partialSize, false, 4096)
	if err != nil {
		t.Fatal(err)
	}
	got, err := hashFile(t, h, r, "big")
	if err != nil {
		t.Fatalf("hashing a 3 GiB file: %v", err)
	}
	if want := sha1.Sum(make([]byte, partialSize)); !bytes.Equal(got, want[:]) {
		t.Errorf("digest = %x, want %x", got, want)
	}
}
