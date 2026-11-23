package digest

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// With relatime, the default mount option, reading a file whose atime is
// older than its mtime updates the atime; O_NOATIME must prevent it.
func TestFileKeepsAtime(t *testing.T) {
	r, dir := setup(t, map[string][]byte{"f": []byte("hello")})
	path := filepath.Join(dir, "f")
	old := time.Now().Add(-48 * time.Hour)
	atime := func() time.Time {
		t.Helper()
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return time.Unix(fi.Sys().(*syscall.Stat_t).Atim.Unix())
	}
	setOld := func() {
		t.Helper()
		if err := os.Chtimes(path, old, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	setOld()
	if _, err := os.ReadFile(path); err != nil {
		t.Fatal(err)
	}
	if atime().Equal(old) {
		t.Skip("this filesystem doesn't update atime on read (noatime?)")
	}
	setOld()
	if _, err := hashFile(t, newHasher(t, Default, true, 1024), r, "f"); err != nil {
		t.Fatal(err)
	}
	if got := atime(); !got.Equal(old) {
		t.Errorf("atime = %v, want %v kept", got, old)
	}
}
