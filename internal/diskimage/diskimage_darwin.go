package diskimage

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
)

// Create creates a sparse APFS disk image, img, of size bytes, whose volume
// is named volname. It takes space only as its volume's files do.
func Create(img, volname string, size int64) error {
	// hdiutil's "b" is a 512-byte sector, not a byte: the size goes in
	// kilobytes.
	if out, err := exec.Command("hdiutil", "create", "-quiet", "-type", "SPARSE", "-fs", "APFS", "-volname", volname,
		"-size", strconv.FormatInt((size+1023)/1024, 10)+"k", img).CombinedOutput(); err != nil {
		return fmt.Errorf("create disk image %s: %v: %s", img, err, out)
	}
	return nil
}

// Attach attaches disk image img at dir, out of the Finder's sight, with
// its files' owners kept.
func Attach(img, dir string) error {
	if out, err := exec.Command("hdiutil", "attach", "-quiet", "-nobrowse", "-noautoopen", "-owners", "on",
		"-mountpoint", dir, img).CombinedOutput(); err != nil {
		return fmt.Errorf("attach disk image %s: %v: %s", img, err, out)
	}
	return nil
}

// Detach detaches the disk image attached at dir.
func Detach(dir string) error {
	if out, err := exec.Command("hdiutil", "detach", "-quiet", "-force", dir).CombinedOutput(); err != nil {
		return fmt.Errorf("detach the disk image at %s: %v: %s", dir, err, out)
	}
	return nil
}

// Fresh attaches at dir a new, empty disk image, img, of size bytes, in
// place of any it held before.
func Fresh(img, dir, volname string, size int64) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if MountedAt(dir) {
		if err := Detach(dir); err != nil {
			return err
		}
	}
	if err := os.Remove(img); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := Create(img, volname, size); err != nil {
		return err
	}
	return Attach(img, dir)
}

// overhead holds, for each size of a sized volume, the bytes a new
// volume's disk image of it keeps for its own, as last measured.
var overhead sync.Map

// FreshSized attaches at dir a new disk image, img, whose volume has size
// bytes free, to within a megabyte. APFS keeps room of its own, which
// grows with the volume: the first image of a size is made with room to
// spare, its overhead measured, and the image made again with that
// overhead beside the size; later ones of the size are made so at once.
func FreshSized(img, dir, volname string, size int64) error {
	pad := int64(Pad)
	if o, ok := overhead.Load(size); ok {
		pad = o.(int64)
	}
	for try := 0; ; try++ {
		if err := Fresh(img, dir, volname, size+pad); err != nil {
			return err
		}
		var st syscall.Statfs_t
		if err := syscall.Statfs(dir, &st); err != nil {
			return err
		}
		free := int64(st.Bavail) * int64(st.Bsize)
		if free >= size && free-size < 1<<20 {
			overhead.Store(size, pad)
			return nil
		}
		pad += size - free
		if try == 1 {
			// Close enough: the next image of the size is made with the
			// overhead measured now, and a block more.
			overhead.Store(size, pad+4096)
			return nil
		}
	}
}
