package diskimage

import (
	"errors"
	"testing"
	"time"
)

const mib = 1 << 20

// fake is a disk image whose volume keeps overhead(n) of an image of n
// bytes for its own.
type fake struct {
	overhead func(n int64) int64
	free     int64 // the last image's free bytes
	made     int
}

func (f *fake) make(n int64) (int64, error) {
	f.made++
	f.free = max(n-f.overhead(n), 0)
	return f.free, nil
}

func TestFitLinearOverhead(t *testing.T) {
	f := &fake{overhead: func(n int64) int64 { return 3*mib + n/50 }}
	pad, err := fit(64*mib, Pad, f.make)
	if err != nil {
		t.Fatal(err)
	}
	if f.free < 64*mib || f.free-64*mib >= mib {
		t.Errorf("free %d, want 64 MiB to within a megabyte", f.free)
	}
	// The pad found makes the same image at once.
	g := &fake{overhead: f.overhead}
	if _, err := fit(64*mib, pad, g.make); err != nil || g.made != 1 || g.free != f.free {
		t.Errorf("from the pad found: %d made, %d free, %v; want 1 made, %d free", g.made, g.free, err, f.free)
	}
}

// A 4 MiB tmpfs came out short on macOS: the image made smaller by the
// overhead measured at 36 MiB kept more of itself than that one did.
func TestFitOverheadThatGrowsAsTheVolumeShrinks(t *testing.T) {
	f := &fake{overhead: func(n int64) int64 {
		if n < 16*mib {
			return 6 * mib
		}
		return 2 * mib
	}}
	if _, err := fit(4*mib, Pad, f.make); err != nil {
		t.Fatal(err)
	}
	if f.free < 4*mib || f.free-4*mib >= mib {
		t.Errorf("free %d, want 4 MiB to within a megabyte", f.free)
	}
}

func TestFitNeverShort(t *testing.T) {
	overheads := map[string]func(n int64) int64{
		"fixed":     func(int64) int64 { return 5 * mib },
		"step":      func(n int64) int64 { return map[bool]int64{true: 9 * mib, false: mib}[n < 40*mib] },
		"inverse":   func(n int64) int64 { return 2*mib + (64*mib*mib)/max(n, 1) },
		"quantized": func(n int64) int64 { return n - (n-4*mib)/(3*mib)*(3*mib) },
	}
	for name, o := range overheads {
		for size := int64(mib); size <= 64*mib; size += mib / 2 {
			f := &fake{overhead: o}
			if _, err := fit(size, Pad, f.make); err != nil {
				t.Errorf("%s, %d: %v", name, size, err)
				continue
			}
			if f.free < size {
				t.Errorf("%s, %d: %d free, short of the size", name, size, f.free)
			}
		}
	}
}

func TestFitError(t *testing.T) {
	want := errors.New("hdiutil failed")
	if _, err := fit(mib, Pad, func(int64) (int64, error) { return 0, want }); !errors.Is(err, want) {
		t.Errorf("err %v, want %v", err, want)
	}
	// An image that never holds the size is an error, not a short volume.
	if _, err := fit(8*mib, Pad, func(int64) (int64, error) { return mib, nil }); err == nil {
		t.Error("a volume that never holds the size: no error")
	}
}

func TestWhileBusy(t *testing.T) {
	defer func(w time.Duration) { busyWait = w }(busyWait)
	busyWait = 0
	errBusy := errors.New("busy")
	tries := 0
	if err := whileBusy(func() (bool, error) {
		tries++
		if tries < 3 {
			return true, errBusy
		}
		return false, nil
	}); err != nil || tries != 3 {
		t.Errorf("busy twice: %v after %d tries, want none after 3", err, tries)
	}
	tries = 0
	if err := whileBusy(func() (bool, error) { tries++; return true, errBusy }); err != errBusy || tries != 10 {
		t.Errorf("always busy: %v after %d tries, want busy after 10", err, tries)
	}
	tries = 0
	other := errors.New("other")
	if err := whileBusy(func() (bool, error) { tries++; return false, other }); err != other || tries != 1 {
		t.Errorf("another error: %v after %d tries, want it after 1", err, tries)
	}
}
