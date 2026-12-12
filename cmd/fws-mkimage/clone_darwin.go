package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// cloneFile makes dst an APFS clone of src, which shares src's blocks
// until either is written, with mode perm. It fails where the two are on
// different volumes. src's data is flushed to the disk first: a clone
// takes the blocks the disk holds, and a store file whose data was still
// only in memory came out of a CI runner's clone the right size and all
// zeros.
func cloneFile(src, dst string, perm os.FileMode) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	err = f.Sync()
	f.Close()
	if err != nil {
		return err
	}
	if err := unix.Clonefile(src, dst, unix.CLONE_NOFOLLOW); err != nil {
		return err
	}
	return os.Chmod(dst, perm)
}
