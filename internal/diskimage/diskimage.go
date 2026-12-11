// Package diskimage makes, attaches and detaches the sparse APFS disk
// images that hold a size on macOS without root: a container root's quota
// and a tmpfs mount's size.
package diskimage

import (
	"errors"
	"path/filepath"
	"syscall"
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
