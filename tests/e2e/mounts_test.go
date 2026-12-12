//go:build e2e && darwin

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A local volume with o=bind binds a host directory, as Compose's
// driver_opts { type: none, o: bind, device: … } asks.
func TestBindVolume(t *testing.T) {
	home, _ := os.UserHomeDir()
	host, err := os.MkdirTemp(home, ".bindvol")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(host)
	if err := os.WriteFile(filepath.Join(host, "seed"), []byte("from the host\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const vol = "fws-e2e-bindvol"
	mustDocker(t, "volume", "create", "--opt", "type=none", "--opt", "o=bind", "--opt", "device="+host, vol)
	defer docker(t, "volume", "rm", "-f", vol)
	if s := strings.TrimSpace(mustDocker(t, "volume", "inspect", "-f", "{{.Options.device}}", vol)); s != host {
		t.Fatalf("volume options show device %q", s)
	}
	if out := mustDocker(t, "run", "--rm", "-v", vol+":/data", "fws/toolbox:1", "cat", "/data/seed"); out != "from the host\n" {
		t.Fatalf("the container read %q from the bound directory", out)
	}
	mustDocker(t, "run", "--rm", "-v", vol+":/data", "fws/toolbox:1", "put", "/data/written", "by the container")
	if b, err := os.ReadFile(filepath.Join(host, "written")); err != nil || string(b) != "by the container\n" {
		t.Fatalf("the host directory holds %q, %v", b, err)
	}
	if _, err := docker(t, "volume", "create", "--opt", "type=nfs", "--opt", "device=:/x", "fws-e2e-nfs"); err == nil || !strings.Contains(err.Error(), "needs root") {
		t.Fatalf("an nfs volume: %v", err)
	}
}

// A tmpfs volume starts empty each time a container first mounts it. A
// tmpfs mount's and a tmpfs volume's uid, gid and mode options hold, as the
// container sees its directory.
func TestTmpfsVolume(t *testing.T) {
	const vol = "fws-e2e-tmpfsvol"
	mustDocker(t, "volume", "create", "--opt", "type=tmpfs", "--opt", "device=tmpfs", vol)
	defer docker(t, "volume", "rm", "-f", vol)
	mustDocker(t, "run", "--rm", "-v", vol+":/t", "fws/toolbox:1", "put", "/t/f", "x")
	if _, err := docker(t, "run", "--rm", "-v", vol+":/t", "fws/toolbox:1", "cat", "/t/f"); err == nil {
		t.Fatal("a tmpfs volume kept a file across mounts")
	}
	if out := mustDocker(t, "run", "--rm", "--tmpfs", "/scratch:uid=1000,gid=50,mode=750", "fws/busybox:1", "stat", "-c", "%u:%g %a", "/scratch"); out != "1000:50 750\n" {
		t.Errorf("a tmpfs mount with uid, gid and mode: %q", out)
	}
	const owned = "fws-e2e-tmpfsvol-owned"
	mustDocker(t, "volume", "create", "--opt", "type=tmpfs", "--opt", "device=tmpfs", "--opt", "o=uid=1000,gid=1000,mode=700", owned)
	defer docker(t, "volume", "rm", "-f", owned)
	if out := mustDocker(t, "run", "--rm", "-v", owned+":/t", "fws/busybox:1", "stat", "-c", "%u:%g %a", "/t"); out != "1000:1000 700\n" {
		t.Errorf("a tmpfs volume with uid, gid and mode: %q", out)
	}
}

// A tmpfs mount, volume or BuildKit RUN mount of a size holds its writes
// to it: past it a write fails with ENOSPC. It starts empty at each start,
// and its disk image is detached as its container is removed.
func TestTmpfsSize(t *testing.T) {
	// fill writes 4 MiB, which fits in 8, then 6 more, which do not.
	const fill = `df -k /t; dd if=/dev/zero of=/t/a bs=1048576 count=4 2>/dev/null && ` +
		`if dd if=/dev/zero of=/t/b bs=1048576 count=6 2>/dev/null; then echo wrote past the size; else echo full; fi`
	check := func(what string, args ...string) {
		t.Helper()
		out, err := docker(t, append(append([]string{"run", "--rm"}, args...), "sh", "-c", fill)...)
		t.Logf("%s: %s", what, out)
		if err != nil || !strings.HasSuffix(out, "full\n") {
			t.Errorf("%s: %q, %v; want 4MiB written and 6MiB more refused", what, out, err)
		}
	}
	check("--tmpfs size=8m", "--tmpfs", "/t:size=8m,mode=1777", "fws/busybox:1")
	check("--mount tmpfs-size", "--mount", "type=tmpfs,dst=/t,tmpfs-size=8388608", "fws/busybox:1")
	const vol = "fws-e2e-tmpfs-sized"
	mustDocker(t, "volume", "create", "--opt", "type=tmpfs", "--opt", "device=tmpfs", "--opt", "o=size=8m,uid=1000", vol)
	defer docker(t, "volume", "rm", "-f", vol)
	check("a tmpfs volume of o=size=8m", "-v", vol+":/t", "fws/busybox:1")
	if out := mustDocker(t, "run", "--rm", "-v", vol+":/t", "fws/busybox:1", "sh", "-c", "stat -c %u /t; ls /t"); out != "1000\n" {
		t.Errorf("a sized tmpfs volume mounted again holds %q, want it empty and owned by 1000", out)
	}

	// The mount is emptied as the container starts again, and its disk
	// image goes with the container.
	const name = "fws-e2e-tmpfs-sized"
	mustDocker(t, "run", "-d", "--name", name, "--tmpfs", "/t:size=16m", "fws/busybox:1", "sleep", "600")
	defer docker(t, "rm", "-f", name)
	mustDocker(t, "exec", name, "touch", "/t/kept")
	mustDocker(t, "restart", "-t", "0", name)
	if out := mustDocker(t, "exec", name, "ls", "/t"); out != "" {
		t.Errorf("the tmpfs holds %q after a restart", out)
	}
	// The engine keeps a container's files in a directory named for its
	// short ID, and its tmpfs mounts in tmpfs/ there.
	id := strings.TrimSpace(mustDocker(t, "inspect", "-f", "{{.Id}}", name))
	at := "/c/" + id[:12] + "/tmpfs/"
	attached := func() bool {
		out, err := exec.Command("mount").Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(string(out), at)
	}
	if !attached() {
		t.Fatal("no disk image is attached for the running container's sized tmpfs")
	}
	mustDocker(t, "rm", "-f", name)
	if attached() {
		t.Error("the sized tmpfs's disk image is still attached after its container was removed")
	}

	// BuildKit's RUN --mount=type=tmpfs holds its size as well.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM fws/busybox:1\n"+
		"RUN --mount=type=tmpfs,target=/t,size=8m sh -c '"+fill+" > /result'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("docker", "buildx", "build", "--no-cache", "--progress", "plain", "--load", "-t", "e2e/tmpfs-size:1", dir).CombinedOutput(); err != nil {
		t.Fatalf("docker buildx build: %v\n%s", err, out)
	}
	defer docker(t, "rmi", "e2e/tmpfs-size:1")
	if out := mustDocker(t, "run", "--rm", "e2e/tmpfs-size:1", "sh", "-c", "tail -n 1 /result; ls /t 2>/dev/null; true"); out != "full\n" {
		t.Errorf("RUN --mount=type=tmpfs,size=8m: %q, want 4MiB written, 6MiB more refused and nothing left in the image", out)
	}

	if _, err := docker(t, "run", "--rm", "--tmpfs", "/t:size=8m,nr_inodes=1k", "fws/busybox:1", "true"); err == nil || !strings.Contains(err.Error(), "no inode count") {
		t.Errorf("nr_inodes: %v", err)
	}
	if _, err := docker(t, "run", "--rm", "--tmpfs", "/t:size=8q", "fws/busybox:1", "true"); err == nil || !strings.Contains(err.Error(), "invalid tmpfs size") {
		t.Errorf("a bad size: %v", err)
	}
}

func TestVolumeSubpathAndNoCopy(t *testing.T) {
	const vol = "fws-e2e-subvol"
	mustDocker(t, "run", "--rm", "-v", vol+":/v", "fws/toolbox:1", "put", "/v/inner/f", "inside")
	defer docker(t, "volume", "rm", "-f", vol)
	if out := mustDocker(t, "run", "--rm", "--mount", "type=volume,src="+vol+",dst=/sub,volume-subpath=inner", "fws/toolbox:1", "cat", "/sub/f"); out != "inside\n" {
		t.Fatalf("the subpath mount shows %q", out)
	}
	if _, err := docker(t, "run", "--rm", "--mount", "type=volume,src="+vol+",dst=/sub,volume-subpath=missing", "fws/toolbox:1", "echo"); err == nil {
		t.Fatal("a missing subpath mounted")
	}
	// Without nocopy a new volume takes the image's content at its mount
	// point; with it the volume starts empty.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte(`FROM fws/toolbox:1
RUN ["/toolbox", "put", "/seeded/f", "from the image"]
`), 0o644); err != nil {
		t.Fatal(err)
	}
	classicBuild(t, "-t", "e2e/seeded:1", dir)
	defer docker(t, "rmi", "e2e/seeded:1")
	const empty, copied = "fws-e2e-nocopy", "fws-e2e-copyup"
	mustDocker(t, "run", "--rm", "--mount", "type=volume,src="+empty+",dst=/seeded,volume-nocopy", "e2e/seeded:1", "echo")
	defer docker(t, "volume", "rm", "-f", empty)
	mustDocker(t, "run", "--rm", "--mount", "type=volume,src="+copied+",dst=/seeded", "e2e/seeded:1", "echo")
	defer docker(t, "volume", "rm", "-f", copied)
	list := func(vol string) string {
		return strings.TrimSpace(mustDocker(t, "run", "--rm", "-v", vol+":/look", "fws/toolbox:1", "ls", "/look"))
	}
	if got := list(empty); got != "" {
		t.Errorf("a nocopy volume holds %q", got)
	}
	if got := list(copied); got != "f" {
		t.Errorf("a new volume holds %q, want the image's f", got)
	}
}

// An image mount shows another image's root, read-only, and keeps the
// image from removal.
func TestImageMount(t *testing.T) {
	mustDocker(t, "tag", "fws/toolbox:1", "e2e/mounted:1")
	defer docker(t, "rmi", "-f", "e2e/mounted:1")
	const name = "fws-e2e-imgmount"
	mustDocker(t, "run", "-d", "--name", name, "--mount", "type=image,src=e2e/mounted:1,dst=/img", "fws/toolbox:1", "hold")
	defer docker(t, "rm", "-f", name)
	if out := mustDocker(t, "exec", name, "/toolbox", "ls", "/img"); !strings.Contains(out, "toolbox") {
		t.Fatalf("the image mount lists %q", out)
	}
	if _, err := docker(t, "exec", name, "/toolbox", "put", "/img/written", "x"); err == nil {
		t.Fatal("a container wrote into an image mount")
	}
	if s := strings.TrimSpace(mustDocker(t, "inspect", "-f", "{{range .Mounts}}{{.Type}} {{.RW}}{{end}}", name)); s != "image false" {
		t.Fatalf("inspect shows the mount as %q", s)
	}
}
