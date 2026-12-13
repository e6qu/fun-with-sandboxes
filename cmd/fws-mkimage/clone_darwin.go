package main

import (
	"os"
	"syscall"
	"time"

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

// changed is when fi's file last changed, data or metadata: Nix sets a
// store file's mode and times as it finishes writing it.
func changed(fi os.FileInfo) time.Time {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return time.Time{}
	}
	return time.Unix(st.Ctimespec.Sec, st.Ctimespec.Nsec)
}
