//go:build !darwin

package main

import (
	"errors"
	"os"
	"time"
)

// cloneFile clones only on darwin.
func cloneFile(src, dst string, perm os.FileMode) error {
	return errors.ErrUnsupported
}

// changed is when fi's file last changed, which only darwin's clones ask.
func changed(fi os.FileInfo) time.Time {
	return time.Time{}
}
