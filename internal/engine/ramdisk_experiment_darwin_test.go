package engine

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// An experiment rather than a check of the engine: whether an unprivileged
// process can give a directory a memory-backed file system of a fixed size,
// as Linux's tmpfs with size= is, and what each step costs. It attaches a
// RAM disk, formats it and mounts it at a directory by each route macOS
// offers, writes past its size, and detaches it; then it times a sparse
// disk image of the same size, the route a root's size quota takes. It logs
// the answers, and fails only when the experiment cannot run.
func TestRAMDiskExperiment(t *testing.T) {
	if _, err := exec.LookPath("hdiutil"); err != nil {
		t.Fatal(err)
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	say := func(format string, a ...any) { fmt.Fprintf(&log, format+"\n", a...) }
	run := func(name string, args ...string) (string, error) {
		start := time.Now()
		out, err := exec.Command(name, args...).CombinedOutput()
		say("$ %s %s (%v): err=%v\n%s", name, strings.Join(args, " "), time.Since(start).Round(time.Millisecond), err, strings.TrimSpace(string(out)))
		return strings.TrimSpace(string(out)), err
	}
	defer func() { t.Logf("RAM disk experiment:\n%s", log.String()) }()

	const size = 16 << 20
	sectors := fmt.Sprint(size / 512)
	for _, fsys := range []struct{ newfs, mount string }{
		{"newfs_apfs", "apfs"},
		{"newfs_hfs", "hfs"},
	} {
		say("== %s", fsys.mount)
		dev, err := run("hdiutil", "attach", "-nomount", "ram://"+sectors)
		if err != nil {
			say("result: no RAM disk")
			continue
		}
		dev = strings.Fields(dev)[0]
		if fi, err := os.Stat(dev); err == nil {
			st := fi.Sys().(*syscall.Stat_t)
			say("%s: mode %v uid %d gid %d (we are %d)", dev, fi.Mode(), st.Uid, st.Gid, os.Getuid())
		}
		if _, err := run("/sbin/"+fsys.newfs, "-v", "fws-tmpfs", dev); err != nil {
			say("result: %s: format refused", fsys.mount)
			run("hdiutil", "detach", "-force", dev)
			continue
		}
		dir := filepath.Join(base, fsys.mount)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		mountedBy := ""
		for _, try := range [][]string{
			{"diskutil", "mount", "-mountPoint", dir, dev},
			{"/sbin/mount", "-t", fsys.mount, "-o", "nobrowse", dev, dir},
			{"/sbin/mount_" + fsys.mount, "-o", "nobrowse", dev, dir},
		} {
			if _, err := run(try[0], try[1:]...); err == nil && mounted(base, dir) {
				mountedBy = try[0]
				break
			}
		}
		if mountedBy == "" {
			say("result: %s: mount refused by every route", fsys.mount)
			run("hdiutil", "detach", "-force", dev)
			continue
		}
		var fs syscall.Statfs_t
		if err := syscall.Statfs(dir, &fs); err == nil {
			say("statfs: %d blocks of %d free, owner %d", fs.Bfree, fs.Bsize, fs.Owner)
		}
		run("/bin/ls", "-la", dir)
		f, err := os.Create(filepath.Join(dir, "fill"))
		if err != nil {
			say("result: %s: mounted by %s, but create failed: %v", fsys.mount, mountedBy, err)
		} else {
			buf := make([]byte, 1<<20)
			n := 0
			for ; n < 64; n++ {
				if _, err = f.Write(buf); err != nil {
					break
				}
			}
			f.Close()
			say("result: %s: mounted by %s; wrote %d MiB of a %d MiB disk, then %v (ENOSPC: %v)",
				fsys.mount, mountedBy, n, size>>20, err, errors.Is(err, syscall.ENOSPC))
		}
		run("hdiutil", "detach", "-force", dir)
		if mounted(base, dir) {
			say("result: %s: still mounted after detach", fsys.mount)
		}
	}

	say("== sparse disk image, as a root's quota")
	img := filepath.Join(base, "t.sparseimage")
	dir := filepath.Join(base, "sparse")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := run("hdiutil", "create", "-quiet", "-type", "SPARSE", "-fs", "APFS", "-volname", "fws-tmpfs", "-size", fmt.Sprint(size/1024)+"k", img); err == nil {
		if _, err := run("hdiutil", "attach", "-quiet", "-nobrowse", "-noautoopen", "-owners", "on", "-mountpoint", dir, img); err == nil {
			run("hdiutil", "detach", "-quiet", "-force", dir)
		}
	}
}
