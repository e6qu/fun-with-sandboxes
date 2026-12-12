package engine

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/e6qu/fun-with-sandboxes/internal/diskimage"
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
	if err := diskimage.Create(quotaImage(dir), "fws-root", used+quota+diskimage.Pad); err != nil {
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
	if diskimage.Mounted(dir, root) {
		return nil
	}
	if err := diskimage.Attach(quotaImage(dir), root); err != nil {
		return fmt.Errorf("attach the root's disk image: %v", err)
	}
	return nil
}

// detachQuotaRoot detaches the disk image at root.
func detachQuotaRoot(root string) error {
	if err := diskimage.Detach(root); err != nil {
		return fmt.Errorf("detach the root's disk image: %v", err)
	}
	return nil
}
