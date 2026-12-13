// Package digest hashes file contents without changing the files.
package digest

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"maps"
	"os"
	"slices"
	"syscall"
	"time"
)

const Default = "sha1"

var algorithms = map[string]func() hash.Hash{
	"sha1":   sha1.New,
	"sha256": sha256.New,
}

// Algorithms lists the supported algorithm names.
func Algorithms() []string { return slices.Sorted(maps.Keys(algorithms)) }

// Size returns the length in bytes of algo's digests, or 0 for an unknown one.
func Size(algo string) int {
	if newHash, ok := algorithms[algo]; ok {
		return newHash().Size()
	}
	return 0
}

var ErrChanged = errors.New("changed since scan")

// Hasher hashes one file at a time, reusing its hash state and buffer, so
// each worker needs its own.
type Hasher struct {
	h           hash.Hash
	partialSize int64
	full        bool
	buf         []byte
}

// New returns a Hasher that hashes the first partialSize bytes of each file,
// or the whole file if full, reading bufSize bytes at a time.
func New(algo string, partialSize int64, full bool, bufSize int) (*Hasher, error) {
	newHash, ok := algorithms[algo]
	switch {
	case !ok:
		return nil, fmt.Errorf("unknown hash algorithm %q", algo)
	case partialSize < 1:
		return nil, fmt.Errorf("partial size %d: must be at least 1", partialSize)
	case bufSize < 1:
		return nil, fmt.Errorf("buffer size %d: must be at least 1", bufSize)
	}
	return &Hasher{h: newHash(), partialSize: partialSize, full: full, buf: make([]byte, bufSize)}, nil
}

// File hashes the file at name in root. It fails with ErrChanged unless the
// file is still a regular file of the given size and mtime, as last scanned.
func (h *Hasher) File(ctx context.Context, root *os.Root, name string, size int64, mtime time.Time) ([]byte, error) {
	// O_NONBLOCK: opening a fifo would otherwise wait for a writer.
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|largefile|noatime, 0)
	if errors.Is(err, syscall.EPERM) && noatime != 0 {
		f, err = root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|largefile, 0) // only owners may skip atime
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() != size || !fi.ModTime().Equal(mtime) {
		return nil, fmt.Errorf("%s: %w", name, ErrChanged)
	}

	var src io.Reader = f
	if !h.full {
		src = io.LimitReader(f, h.partialSize)
	}
	h.h.Reset()
	if _, err := io.CopyBuffer(h.h, ctxReader{ctx, src}, h.buf); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return h.h.Sum(nil), nil
}

// ctxReader stops at the next read once ctx is done. It also hides
// *os.File's WriteTo, which would make io.CopyBuffer ignore the buffer.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
