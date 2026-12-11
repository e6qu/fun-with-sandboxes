package engine

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
)

// makeQuotaRoot puts a root of a size quota on a sparse APFS disk image of
// its own, attached at root, of the image's files' size and the quota
// beside them, and copies the staged root into it: the volume's free space
// is what the container can write.
func makeQuotaRoot(dir, staged, root string, quota int64) error {
	used, err := treeBytes(staged)
	if err != nil {
		return err
	}
	if err := createDiskImage(quotaImage(dir), "fws-root", used+quota+apfsPad); err != nil {
		return fmt.Errorf("create the root's disk image: %v", err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	if err := attachQuotaRoot(dir, root); err != nil {
		return err
	}
	// ditto keeps modes, extended attributes, ACLs and file flags, as the
	// recorded owners and setuid bits are kept in them.
	if out, err := exec.Command("ditto", staged, root).CombinedOutput(); err != nil {
		detachQuotaRoot(root)
		return fmt.Errorf("copy the root into its disk image: %v: %s", err, out)
	}
	return nil
}

// attachQuotaRoot attaches a container's root disk image at root, unless it
// is attached there already, as after an engine restart without a reboot.
func attachQuotaRoot(dir, root string) error {
	if mounted(dir, root) {
		return nil
	}
	if err := attachDiskImage(quotaImage(dir), root); err != nil {
		return fmt.Errorf("attach the root's disk image: %v", err)
	}
	return nil
}

// detachQuotaRoot detaches the disk image at root.
func detachQuotaRoot(root string) error {
	if err := detachDiskImage(root); err != nil {
		return fmt.Errorf("detach the root's disk image: %v", err)
	}
	return nil
}

// freshDiskImage attaches at dir a new, empty sparse APFS disk image, img,
// of size bytes, in place of any it held before.
func freshDiskImage(img, dir, volname string, size int64) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if mountedAt(dir) {
		if err := detachDiskImage(dir); err != nil {
			return err
		}
	}
	if err := os.Remove(img); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := createDiskImage(img, volname, size); err != nil {
		return err
	}
	return attachDiskImage(img, dir)
}

// apfsOverhead holds, for each size of a sized volume, the bytes a new
// volume's disk image of it keeps for its own, as last measured.
var apfsOverhead sync.Map

// freshSizedVolume attaches at dir a new sparse APFS disk image, img, whose
// volume has size bytes free, to within a megabyte. APFS keeps room of its
// own, which grows with the volume: the first image of a size is made with
// room to spare, its overhead measured, and the image made again with that
// overhead beside the size; later ones of the size are made so at once.
func freshSizedVolume(img, dir, volname string, size int64) error {
	pad := int64(apfsPad)
	if o, ok := apfsOverhead.Load(size); ok {
		pad = o.(int64)
	}
	for try := 0; ; try++ {
		if err := freshDiskImage(img, dir, volname, size+pad); err != nil {
			return err
		}
		var st syscall.Statfs_t
		if err := syscall.Statfs(dir, &st); err != nil {
			return err
		}
		free := int64(st.Bavail) * int64(st.Bsize)
		if free >= size && free-size < 1<<20 {
			apfsOverhead.Store(size, pad)
			return nil
		}
		pad += size - free
		if try == 1 {
			// Close enough: the next image of the size is made with the
			// overhead measured now.
			apfsOverhead.Store(size, pad+apfsBlock)
			return nil
		}
	}
}

// createDiskImage creates a sparse APFS disk image, img, of size bytes. It
// takes space only as its volume's files do.
func createDiskImage(img, volname string, size int64) error {
	// hdiutil's "b" is a 512-byte sector, not a byte: the size goes in
	// kilobytes.
	if out, err := exec.Command("hdiutil", "create", "-quiet", "-type", "SPARSE", "-fs", "APFS", "-volname", volname,
		"-size", strconv.FormatInt((size+1023)/1024, 10)+"k", img).CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	return nil
}

// attachDiskImage attaches disk image img at dir, out of the Finder's
// sight, with its files' owners kept.
func attachDiskImage(img, dir string) error {
	if out, err := exec.Command("hdiutil", "attach", "-quiet", "-nobrowse", "-noautoopen", "-owners", "on",
		"-mountpoint", dir, img).CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	return nil
}

// detachDiskImage detaches the disk image attached at dir.
func detachDiskImage(dir string) error {
	if out, err := exec.Command("hdiutil", "detach", "-quiet", "-force", dir).CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	return nil
}

// mounted reports whether root is a mount point below dir.
func mounted(dir, root string) bool {
	var a, b syscall.Stat_t
	return syscall.Stat(dir, &a) == nil && syscall.Stat(root, &b) == nil && a.Dev != b.Dev
}
