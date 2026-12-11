package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// cloneFile makes dst an APFS clone of src, which shares src's blocks
// until either is written, with mode perm. It fails where the two are on
// different volumes.
func cloneFile(src, dst string, perm os.FileMode) error {
	if err := unix.Clonefile(src, dst, unix.CLONE_NOFOLLOW); err != nil {
		return err
	}
	return os.Chmod(dst, perm)
}
