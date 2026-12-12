// Package diskimage makes, attaches and detaches the sparse APFS disk
// images that hold a size on macOS without root: a container root's quota
// and a tmpfs mount's size.
package diskimage

import (
	"errors"
	"fmt"
	"path/filepath"
	"syscall"
	"time"
)

// Pad is room enough for what an APFS volume of a disk image keeps for its
// own, given beyond the size its files may take.
const Pad = 32 << 20

// ErrUnsupported is the error where macOS's disk images are not at hand.
var ErrUnsupported = errors.New("a size needs macOS's disk images")

// Mounted reports whether dir is a mount point below parent.
func Mounted(parent, dir string) bool {
	var a, b syscall.Stat_t
	return syscall.Stat(parent, &a) == nil && syscall.Stat(dir, &b) == nil && a.Dev != b.Dev
}

// MountedAt reports whether dir is a mount point.
func MountedAt(dir string) bool { return Mounted(filepath.Dir(dir), dir) }

// fit finds the overhead beside size at which a disk image's volume takes
// size bytes, to within a megabyte, and never fewer, starting from pad:
// make makes the image of the bytes it is given, in place of the one
// before, and returns the bytes its volume takes. APFS keeps room of its own
// that does not shrink in step with a small volume, so an image made
// smaller by the overhead measured can come out short: it is made larger
// again, a megabyte past the shortfall, and after a few tries one with
// more than a megabyte to spare is taken rather than none short.
func fit(size, pad int64, make func(int64) (int64, error)) (int64, error) {
	for try := 0; ; try++ {
		free, err := make(size + pad)
		if err != nil {
			return 0, err
		}
		if free >= size && (free-size < 1<<20 || try >= 3) {
			return pad, nil
		}
		if try == 7 {
			return 0, fmt.Errorf("a disk image of %d bytes has %d free, short of %d", size+pad, free, size)
		}
		pad += size - free
		if free < size {
			pad += 1 << 20
		}
	}
}

// busyWait is the first wait of whileBusy, which grows by as much at each
// try: ten tries wait 4.5 seconds in all.
var busyWait = 100 * time.Millisecond

// whileBusy runs try until it reports no busy resource, ten times at most,
// and returns its last error.
func whileBusy(try func() (busy bool, err error)) error {
	for i := 1; ; i++ {
		busy, err := try()
		if !busy || i == 10 {
			return err
		}
		time.Sleep(time.Duration(i) * busyWait)
	}
}
