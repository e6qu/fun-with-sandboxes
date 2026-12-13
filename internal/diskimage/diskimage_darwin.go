package diskimage

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

// hdiutil runs hdiutil with args, one at a time for the user: a create,
// attach or detach beside another, as a daemon's parallel containers and
// the tests' parallel daemons make them, has failed with nothing said or
// found the device busy. A lock on a file in the user's temporary
// directory holds each run. The output is what hdiutil said, errors
// included.
func hdiutil(args ...string) ([]byte, error) {
	lock, err := os.OpenFile(filepath.Join(os.TempDir(), "fws-hdiutil.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return nil, fmt.Errorf("lock %s: %w", lock.Name(), err)
	}
	return exec.Command("hdiutil", args...).CombinedOutput()
}

// Create creates a sparse APFS disk image, img, of size bytes, whose volume
// is named volname. It takes space only as its volume's files do. hdiutil
// can find a resource busy as it makes the image's volume, as it has on a
// CI runner just after another image was detached: it is tried again, for
// a few seconds, from no image, before that is an error.
func Create(img, volname string, size int64) error {
	var out []byte
	err := whileBusy(func() (bool, error) {
		var err error
		// hdiutil's "b" is a 512-byte sector, not a byte: the size goes
		// in kilobytes.
		out, err = hdiutil("create", "-type", "SPARSE", "-fs", "APFS", "-volname", volname,
			"-size", strconv.FormatInt((size+1023)/1024, 10)+"k", img)
		if err == nil || !bytes.Contains(out, []byte("Resource busy")) {
			return false, err
		}
		if rmErr := os.Remove(img); rmErr != nil && !os.IsNotExist(rmErr) {
			return false, errors.Join(err, rmErr)
		}
		return true, err
	})
	if err != nil {
		return fmt.Errorf("create disk image %s: %v: %s", img, err, out)
	}
	return nil
}

// Attach attaches disk image img at dir, out of the Finder's sight, with
// its files' owners kept.
func Attach(img, dir string) error {
	if out, err := hdiutil("attach", "-nobrowse", "-noautoopen", "-owners", "on",
		"-mountpoint", dir, img); err != nil {
		return fmt.Errorf("attach disk image %s: %v: %s", img, err, out)
	}
	return nil
}

// Detach detaches the disk image attached at dir. hdiutil can find the
// device busy, exiting with EBUSY even when forced, as it has on a CI
// runner: it is tried again, for a few seconds, before that is an error. A
// detach that failed so can still finish after hdiutil exits, and the next
// then finds no such file: an image no longer mounted at dir is detached,
// whatever hdiutil reported.
func Detach(dir string) error {
	var out []byte
	err := whileBusy(func() (bool, error) {
		var err error
		out, err = hdiutil("detach", "-force", dir)
		if err != nil && !MountedAt(dir) {
			return false, nil
		}
		var exit *exec.ExitError
		return errors.As(err, &exit) && exit.ExitCode() == int(syscall.EBUSY), err
	})
	if err != nil {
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
// volume's disk image of it keeps for its own, as measured.
var overhead sync.Map

// FreshSized attaches at dir a new disk image, img, whose volume takes
// size bytes of files, to within a megabyte and never fewer (fit). APFS
// keeps room of its own beyond what statfs reports as used: a volume that
// reports 4 MiB free has refused a 3 MiB write. So the first image of a
// size is measured by what preallocation gives a file (room), from Pad
// beside the size, and made again, empty of the measuring, with the
// overhead found; later ones of the size are made so at once.
func FreshSized(img, dir, volname string, size int64) error {
	if o, ok := overhead.Load(size); ok {
		return Fresh(img, dir, volname, size+o.(int64))
	}
	pad, err := fit(size, Pad, func(n int64) (int64, error) {
		if err := Fresh(img, dir, volname, n); err != nil {
			return 0, err
		}
		return room(dir)
	})
	if err != nil {
		return err
	}
	overhead.Store(size, pad)
	return Fresh(img, dir, volname, size+pad)
}

// room reports the bytes the volume at dir gives a file, to within 64 KiB:
// what preallocation takes for a new file, in steps from the free bytes
// statfs reports, each halved as it fails with ENOSPC. Preallocation
// takes no data's writes, so a sparse image does not grow by it.
func room(dir string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	free := int64(st.Bavail) * int64(st.Bsize)
	f, err := os.CreateTemp(dir, ".room")
	if err != nil {
		return 0, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	var total int64
	for step := free; step >= 64<<10; {
		fst := unix.Fstore_t{Flags: unix.F_ALLOCATEALL, Posmode: unix.F_PEOFPOSMODE, Length: step}
		switch err := unix.FcntlFstore(f.Fd(), unix.F_PREALLOCATE, &fst); {
		case err == nil && fst.Bytesalloc > 0:
			total += fst.Bytesalloc
		case err == nil || errors.Is(err, unix.ENOSPC):
			step /= 2
		default:
			return 0, fmt.Errorf("preallocate in %s: %w", dir, err)
		}
		if total > 2*free+(1<<20) {
			return 0, fmt.Errorf("preallocation in %s gave %d bytes, past the %d free", dir, total, free)
		}
	}
	return total, nil
}
