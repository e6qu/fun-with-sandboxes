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

// A sized volume takes its size in files written a megabyte at a time,
// and refuses a megabyte past it, as a Linux tmpfs of the size does: a
// 4 MiB tmpfs takes 3 MiB and refuses 2 MiB more. Each size is made twice,
// the second time with the overhead the first measured.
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
		}
	}
}

// How large one write to a new file a sized volume takes, to within
// 256 KiB, beside its size and its room: APFS has refused one write of a
// volume's size with room to spare. Each write that fits is tried on a
// volume of its own, so that what it took and freed is not left to the
// next.
func TestSingleWriteExperiment(t *testing.T) {
	for _, size := range []int64{4 * mib, 64 * mib} {
		dir := fresh(t, size)
		r, err := room(dir)
		if err != nil {
			t.Fatal(err)
		}
		lo, hi := int64(0), r+mib // one write of lo fits; one of hi does not
		for hi-lo > 256<<10 {
			n := (lo + hi) / 2 &^ 4095
			f, err := os.CreateTemp(dir, "one")
			if err != nil {
				t.Fatal(err)
			}
			w, err := f.Write(make([]byte, n))
			f.Close()
			switch {
			case err == nil:
				lo = n
				dir = fresh(t, size)
			case errors.Is(err, syscall.ENOSPC) && w == 0:
				hi = n
				os.Remove(f.Name())
			default:
				t.Fatalf("%d MiB: one write of %d wrote %d: %v", size/mib, n, w, err)
			}
		}
		t.Logf("%d MiB: room %d; one write of %d fits, of %d does not (%.2f of the room)",
			size/mib, r, lo, hi, float64(lo)/float64(r))
	}
}
