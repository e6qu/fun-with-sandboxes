//go:build !darwin

package main

import (
	"errors"
	"os"
)

// cloneFile clones only on darwin.
func cloneFile(src, dst string, perm os.FileMode) error {
	return errors.ErrUnsupported
}
