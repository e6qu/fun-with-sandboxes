package diskimage

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// fill writes zeros to a new file in dir in writes of chunk bytes until
// one fails, and returns the bytes written and the error that stopped it.
func fill(t *testing.T, dir string, chunk int) (int64, error) {
	t.Helper()
	f, err := os.CreateTemp(dir, "fill")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	buf := make([]byte, chunk)
	var total int64
	for {
		n, err := f.Write(buf)
		total += int64(n)
		if err != nil {
			return total, err
		}
		if total > 1<<30 {
			t.Fatalf("wrote %d bytes and no write failed", total)
		}
	}
}

// fresh attaches a sized volume in a directory of the test's own, detached
// as the test ends.
func fresh(t *testing.T, size int64) string {
	t.Helper()
	d := t.TempDir()
	dir := filepath.Join(d, "v")
	t.Cleanup(func() {
		if MountedAt(dir) {
			if err := Detach(dir); err != nil {
				t.Error(err)
			}
		}
	})
	if err := FreshSized(filepath.Join(d, "v.sparseimage"), dir, "fws-test", size); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A sized volume takes its size in files, in one write or in many, and
// refuses a megabyte past it, as a Linux tmpfs of the size does: a 4 MiB
// tmpfs takes a 3 MiB file and refuses 2 MiB more. Each size is made
// twice, the second time with the overhead the first measured.
//
// It logs, for each, what statfs reports free, what room measures and what
// the writes took.
func TestFreshSizedHoldsItsSize(t *testing.T) {
	for _, size := range []int64{1 * mib, 4 * mib, 8 * mib, 64 * mib} {
		for i := range 2 {
			// Each measure on a volume of its own: what room allocates and
			// frees is not left to the writes.
			dir := fresh(t, size)
			var st syscall.Statfs_t
			if err := syscall.Statfs(dir, &st); err != nil {
				t.Fatal(err)
			}
			free := int64(st.Bavail) * int64(st.Bsize)
			r, err := room(dir)
			if err != nil {
				t.Fatal(err)
			}
			written, err := fill(t, fresh(t, size), mib)
			o, _ := overhead.Load(size)
			t.Logf("%d MiB, image %d: overhead %d, statfs free %d, room %d, written in 1 MiB writes %d (%v)",
				size/mib, i, o, free, r, written, err)
			if !errors.Is(err, syscall.ENOSPC) {
				t.Errorf("%d MiB: a write failed with %v, not ENOSPC", size/mib, err)
			}
			if written < size || written > size+mib {
				t.Errorf("%d MiB: the volume took %d bytes, want from %d to %d", size/mib, written, size, size+mib)
			}

			dir = fresh(t, size)
			f, err := os.Create(filepath.Join(dir, "one"))
			if err != nil {
				t.Fatal(err)
			}
			if n, err := f.Write(make([]byte, size)); err != nil {
				t.Errorf("%d MiB: one write of the size wrote %d bytes: %v", size/mib, n, err)
			}
			f.Close()
		}
	}
}
