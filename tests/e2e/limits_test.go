//go:build e2e && darwin

package e2e

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// Past its memory limit a container's largest process is killed, as the
// kernel's OOM killer kills in a cgroup, and the container reports it.
func TestMemoryLimit(t *testing.T) {
	const name = "fws-e2e-oom"
	defer docker(t, "rm", "-f", name)
	_, err := docker(t, "run", "--name", name, "--memory", "32m", "fws/toolbox:1", "alloc", "512")
	if err == nil || !strings.Contains(err.Error(), "exit status 137") {
		t.Fatalf("a container past its memory limit ran on: %v", err)
	}
	if s := strings.TrimSpace(mustDocker(t, "inspect", "-f", "{{.State.ExitCode}} {{.State.OOMKilled}}", name)); s != "137 true" {
		t.Fatalf("the container's state reads %q, want an OOM kill", s)
	}
	// Under the limit the same program runs.
	id := strings.TrimSpace(mustDocker(t, "run", "--rm", "-d", "--memory", "256m", "fws/toolbox:1", "alloc", "16"))
	if id == "" {
		t.Fatal("no container ID")
	}
	defer docker(t, "rm", "-f", id)
	// The kernel holds each running process to the limit it started
	// under, so a running container's limit can be lowered, not raised.
	if _, err := docker(t, "update", "--memory", "512m", id); err == nil || !strings.Contains(err.Error(), "raising the memory limit of a running container is not supported") {
		t.Fatalf("raising a running container's memory limit: %v", err)
	}
	mustDocker(t, "update", "--memory", "128m", id)
	if s := strings.TrimSpace(mustDocker(t, "inspect", "-f", "{{.HostConfig.Memory}}", id)); s != "134217728" {
		t.Fatalf("the memory limit after lowering it reads %s", s)
	}
}

// A CPU quota holds a busy container to its share of a CPU.
func TestCPUQuota(t *testing.T) {
	const name = "fws-e2e-cpus"
	mustDocker(t, "run", "-d", "--name", name, "--cpus", "0.5", "fws/toolbox:1", "burn", "4s")
	defer docker(t, "rm", "-f", name)
	waitLog(t, name, "cpu ")
	var ms int
	if _, err := fmt.Sscanf(strings.TrimSpace(mustDocker(t, "logs", name)), "cpu %d", &ms); err != nil {
		t.Fatal(err)
	}
	// Half a CPU for four seconds is two seconds of CPU time; unthrottled
	// the loop takes four.
	if ms < 1200 || ms > 2800 {
		t.Fatalf("a container at half a CPU used %dms of CPU in 4s", ms)
	}
	out := mustDocker(t, "stats", "--no-stream", "--format", "{{.CPUPerc}}", name)
	if !strings.HasSuffix(strings.TrimSpace(out), "%") {
		t.Fatalf("docker stats: %q", out)
	}
	if s := strings.TrimSpace(mustDocker(t, "inspect", "-f", "{{.HostConfig.NanoCpus}}", name)); s != "500000000" {
		t.Fatalf("inspect reports %s CPUs", s)
	}
}

// A fork past the pids limit fails with EAGAIN, as under a pids cgroup,
// and a raised limit lets the container fork again.
func TestPidsLimit(t *testing.T) {
	const name = "fws-e2e-pids"
	// The image's health check, an exec each second, would count against
	// the limit and fail a fork of the container's own.
	mustDocker(t, "run", "-d", "--name", name, "--pids-limit", "6", "--no-healthcheck", "fws/toolbox:1", "forkmany", "20")
	defer docker(t, "rm", "-f", name)
	waitLog(t, name, "fork 6 failed")
	if logs := mustDocker(t, "logs", name); !strings.Contains(logs, "resource temporarily unavailable") {
		t.Fatalf("the failed fork logged %q", logs)
	}
	if n := strings.TrimSpace(mustDocker(t, "stats", "--no-stream", "--format", "{{.PIDs}}", name)); n != "6" {
		t.Fatalf("the container runs %s processes, want its limit of 6", n)
	}
	mustDocker(t, "update", "--pids-limit", "8", name)
	if out, err := docker(t, "exec", name, "/toolbox", "echo", "forked"); err != nil || strings.TrimSpace(out) != "forked" {
		t.Fatalf("an exec under a raised limit: %q, %v", out, err)
	}
}

func TestUlimits(t *testing.T) {
	if _, err := docker(t, "run", "--rm", "--ulimit", "nofile=64:64", "fws/toolbox:1", "openfiles", "100"); err == nil || !strings.Contains(err.Error(), "too many open files") {
		t.Fatalf("100 files under a limit of 64: %v", err)
	}
	if out := mustDocker(t, "run", "--rm", "--ulimit", "nofile=256:256", "fws/toolbox:1", "openfiles", "100"); !strings.Contains(out, "opened 100") {
		t.Fatalf("100 files under a limit of 256: %q", out)
	}
	if _, err := docker(t, "run", "--rm", "--ulimit", "nproc=10", "fws/toolbox:1", "echo"); err == nil || !strings.Contains(err.Error(), "nproc is not supported") {
		t.Fatalf("ulimit nproc: %v", err)
	}
}

// A cpuset of efficiency cores alone, which fws numbers after the
// performance cores, runs the container under the background QoS clamp,
// which places it on them; one with a performance core does not. A
// running container's cpuset cannot change, and one past the Mac's CPUs is
// refused.
func TestCpuset(t *testing.T) {
	priority := func(args ...string) int {
		t.Helper()
		out := mustDocker(t, append(append([]string{"run", "--rm"}, args...), "fws/toolbox:1", "priority")...)
		var p int
		if _, err := fmt.Sscanf(out, "priority %d", &p); err != nil {
			t.Fatalf("priority printed %q", out)
		}
		return p
	}
	perf, err := unix.SysctlUint32("hw.perflevel0.logicalcpu")
	if err != nil {
		perf = uint32(goruntime.NumCPU())
	}
	eff, _ := unix.SysctlUint32("hw.perflevel1.logicalcpu")
	if p := priority("--cpuset-cpus", "0"); p <= 4 {
		t.Errorf("a performance core's container ran at priority %d, as on efficiency cores", p)
	}
	if eff > 0 {
		if p := priority("--cpuset-cpus", fmt.Sprintf("%d-%d", perf, perf+eff-1)); p > 4 {
			t.Errorf("an efficiency cores' container ran at priority %d, above background's 4", p)
		}
	} else {
		t.Log("the Mac reports no efficiency cores")
	}
	if _, err := docker(t, "run", "--rm", "--cpuset-cpus", "4096", "fws/toolbox:1", "echo"); err == nil || !strings.Contains(err.Error(), "Requested CPUs are not available") {
		t.Errorf("a cpuset past the CPUs: %v", err)
	}
	const name = "fws-e2e-cpuset"
	mustDocker(t, "run", "-d", "--name", name, "--cpuset-cpus", "0", "fws/toolbox:1", "hold")
	t.Cleanup(func() { docker(t, "rm", "-f", name) })
	if _, err := docker(t, "update", "--cpuset-cpus", "0-1", name); err == nil || !strings.Contains(err.Error(), "cpuset of a running container") {
		t.Errorf("updating a running container's cpuset: %v", err)
	}
	if got := strings.TrimSpace(mustDocker(t, "inspect", "-f", "{{.HostConfig.CpusetCpus}}", name)); got != "0" {
		t.Errorf("inspect reports the cpuset as %q", got)
	}
}

// A root of a size quota takes writes up to the size beyond its image's
// files, as overlay2's quota bounds the writable layer, and fails past it
// with ENOSPC; the quota survives a stop and start, and the root goes with
// the container.
func TestStorageQuota(t *testing.T) {
	const name = "fws-e2e-quota"
	mustDocker(t, "run", "-d", "--name", name, "--storage-opt", "size=100M", "fws/python:3.14", "python3", "-c", "import time; time.sleep(600)")
	t.Cleanup(func() { docker(t, "rm", "-f", name) })
	write := func(mib int) error {
		_, err := docker(t, "exec", name, "python3", "-c", fmt.Sprintf("open('/tmp/f%d', 'wb').write(b'0' * (%d << 20))", mib, mib))
		return err
	}
	if err := write(60); err != nil {
		t.Fatalf("60 MiB under a 100 MiB quota: %v", err)
	}
	if err := write(150); err == nil || !strings.Contains(err.Error(), "No space left on device") {
		t.Errorf("150 MiB more under a 100 MiB quota: %v", err)
	}
	mustDocker(t, "restart", "-t", "1", name)
	if out := mustDocker(t, "exec", name, "python3", "-c", "import os; print(os.path.getsize('/tmp/f60') >> 20)"); out != "60\n" {
		t.Errorf("the root after a restart: %q", out)
	}
	if _, err := docker(t, "run", "--rm", "--storage-opt", "inodes=10", "fws/toolbox:1", "echo"); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Errorf("an inode quota: %v", err)
	}
}

// A container's kubernetes.io/ingress-bandwidth label holds what it
// receives through its router to the rate, as the bandwidth plugin holds a
// pod's; another container on the network is not held. A rate that is no
// quantity is refused.
func TestBandwidthLabels(t *testing.T) {
	const network, server = "e2e-bandwidth", "e2e-bandwidth-server"
	docker(t, "network", "rm", network)
	mustDocker(t, "network", "create", network)
	t.Cleanup(func() { docker(t, "rm", "-f", server); docker(t, "network", "rm", network) })
	mustDocker(t, "run", "-d", "--name", server, "--network", network, "fws/python:3.14", "python3", "-c", `import http.server
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Length", str(400_000))
        self.end_headers()
        self.wfile.write(b"x" * 400_000)
print("ready", flush=True)
http.server.HTTPServer(("0.0.0.0", 8000), H).serve_forever()`)
	waitLog(t, server, "ready")
	// 1600k bits a second is 200 kB a second: 400 kB take two seconds.
	fetch := `import os, time, urllib.request
os.environ.pop("http_proxy", None); os.environ.pop("HTTP_PROXY", None)
start = time.time()
n = len(urllib.request.urlopen("http://` + server + `:8000").read())
print(n, round(time.time() - start, 1))`
	elapsed := func(args ...string) float64 {
		t.Helper()
		out := mustDocker(t, append(append([]string{"run", "--rm", "--network", network}, args...), "fws/python:3.14", "python3", "-c", fetch)...)
		var n int
		var secs float64
		if _, err := fmt.Sscanf(out, "%d %g", &n, &secs); err != nil || n != 400_000 {
			t.Fatalf("the client printed %q", out)
		}
		return secs
	}
	if s := elapsed("--label", "kubernetes.io/ingress-bandwidth=1600k"); s < 1.5 {
		t.Errorf("400 kB at 200 kB a second took %gs", s)
	}
	if s := elapsed(); s > 1.5 {
		t.Errorf("400 kB without a rate took %gs", s)
	}
	if _, err := docker(t, "run", "--rm", "--label", "kubernetes.io/egress-bandwidth=fast", "fws/toolbox:1", "echo"); err == nil || !strings.Contains(err.Error(), "kubernetes.io/egress-bandwidth") {
		t.Errorf("a rate that is no quantity: %v", err)
	}
}

func TestReadOnlyRoot(t *testing.T) {
	if _, err := docker(t, "run", "--rm", "--read-only", "fws/toolbox:1", "put", "/written", "x"); err == nil {
		t.Fatal("a container wrote to its read-only root")
	}
	mustDocker(t, "run", "--rm", "--read-only", "--tmpfs", "/scratch", "fws/toolbox:1", "put", "/scratch/f", "x")
	mustDocker(t, "run", "--rm", "fws/toolbox:1", "put", "/written", "x")
}

func TestCapabilitiesAndSecurityOptions(t *testing.T) {
	mustDocker(t, "run", "--rm", "--cap-drop", "ALL", "--cap-add", "CHOWN", "--security-opt", "no-new-privileges", "fws/toolbox:1", "echo")
	if _, err := docker(t, "run", "--rm", "--cap-add", "SYS_ADMIN", "fws/toolbox:1", "echo"); err == nil || !strings.Contains(err.Error(), "needs root") {
		t.Fatalf("cap-add SYS_ADMIN: %v", err)
	}
	// --privileged gives a container an engine of its own (dind_test.go),
	// and no more of the host.
	if out, err := docker(t, "run", "--rm", "--privileged", "fws/toolbox:1", "cat", filepath.Join(stateRoot, "alloc.json")); err == nil {
		t.Errorf("a privileged container read the engine's state: %q", out)
	}
	if _, err := docker(t, "run", "--rm", "--security-opt", "seccomp=/dev/null", "fws/toolbox:1", "echo"); err == nil {
		t.Fatal("a seccomp profile was accepted")
	}
}

// Private IPC gives each container POSIX shared memory names of its own;
// container:<name> shares another's; none denies IPC.
func TestIPCModes(t *testing.T) {
	mustDocker(t, "run", "--rm", "fws/toolbox:1", "shm", "+own")
	mustDocker(t, "run", "--rm", "fws/toolbox:1", "shm", "/plain")
	mustDocker(t, "run", "--rm", "--ipc", "host", "fws/toolbox:1", "shm", "fwshost.e2e")
	if _, err := docker(t, "run", "--rm", "--ipc", "none", "fws/toolbox:1", "shm", "+own"); err == nil {
		t.Fatal("a container without IPC opened shared memory")
	}
	const owner = "fws-e2e-ipc-owner"
	mustDocker(t, "run", "-d", "--name", owner, "--ipc", "shareable", "fws/toolbox:1", "hold")
	defer docker(t, "rm", "-f", owner)
	mustDocker(t, "exec", owner, "/toolbox", "shmmake", "/e2e.shared")
	if _, err := docker(t, "run", "--rm", "fws/toolbox:1", "shmopen", "/e2e.shared"); err == nil {
		t.Fatal("a container with private IPC opened another's shared memory")
	}
	mustDocker(t, "run", "--rm", "--ipc", "container:"+owner, "fws/toolbox:1", "shmopen", "/e2e.shared")
}

// liveDaemon is an engine of the test's own.
type liveDaemon struct {
	t    *testing.T
	root string
	sock string
	host string
	cmd  *exec.Cmd
}

func startLiveDaemon(t *testing.T, root, sock string) *liveDaemon {
	return startDaemon(t, root, sock, "-live-restore")
}

func startDaemon(t *testing.T, root, sock string, args ...string) *liveDaemon {
	t.Helper()
	d := &liveDaemon{t: t, root: root, sock: sock, host: "unix://" + sock}
	d.cmd = exec.Command(fwsdBin, append([]string{"-root", root, "-socket", sock,
		"-port-base", "31000", "-port-limit", "31500", "-block-size", "50", "-buildkit=false"}, args...)...)
	d.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	stderr, err := d.cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := d.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	go func() {
		sc := bufio.NewScanner(stderr)
		announced := false
		for sc.Scan() {
			line := sc.Text()
			t.Log("live fwsd:", line)
			if crashLine(line) {
				t.Errorf("the engine crashed: %s", line)
			}
			if !announced && strings.Contains(line, "serving the Docker API") {
				announced = true
				close(ready)
			}
		}
	}()
	select {
	case <-ready:
	case <-time.After(30 * time.Second):
		t.Fatal("the live-restore engine did not start")
	}
	return d
}

func (d *liveDaemon) stop() {
	d.cmd.Process.Signal(syscall.SIGTERM)
	if err := d.cmd.Wait(); err != nil {
		d.t.Fatalf("the engine exited with %v", err)
	}
}

func (d *liveDaemon) docker(args ...string) string {
	d.t.Helper()
	out, err := dockerAt(d.t, d.host, args...)
	if err != nil {
		d.t.Fatal(err)
	}
	return out
}

// With live restore a container runs on while the engine stops, keeps its
// published port, and the next engine takes it back.
func TestLiveRestore(t *testing.T) {
	home, _ := os.UserHomeDir()
	root, err := os.MkdirTemp(home, ".lr")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	sock := filepath.Join(home, ".lr.sock")
	d := startLiveDaemon(t, root, sock)
	archive, _ := filepath.Glob(filepath.Join(imagesDir, "*toolbox*.tar"))
	if len(archive) != 1 {
		t.Fatalf("toolbox archive: %v", archive)
	}
	d.docker("load", "-i", archive[0])
	const name = "lr"
	d.docker("run", "-d", "--name", name, "-p", "127.0.0.1::8080", "--memory", "128m", "fws/toolbox:1")
	defer func() {
		dockerAt(t, d.host, "rm", "-f", name)
		d.stop()
	}()
	hostPort := strings.TrimSpace(d.docker("port", name, "8080"))
	pid, _ := strconv.Atoi(strings.TrimSpace(d.docker("inspect", "-f", "{{.State.Pid}}", name)))
	get := func() error {
		c := http.Client{Timeout: 5 * time.Second}
		res, err := c.Get("http://" + hostPort + "/healthz")
		if err != nil {
			return err
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			return fmt.Errorf("healthz: %s", res.Status)
		}
		return nil
	}
	waitLiveLog(t, d.host, name, "toolbox listening")
	if err := get(); err != nil {
		t.Fatal(err)
	}
	waitLiveHealthy(t, d.host, name)
	t.Logf("the container's supervisor holds %d KiB resident", supervisorRSS(t, root))

	d.stop()
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("the container's process %d ended with the engine: %v", pid, err)
	}
	if err := get(); err != nil {
		t.Fatalf("the published port stopped serving while no engine ran: %v", err)
	}

	d = startLiveDaemon(t, root, sock)
	if s := strings.TrimSpace(d.docker("inspect", "-f", "{{.State.Status}} {{.State.Pid}}", name)); s != "running "+strconv.Itoa(pid) {
		t.Fatalf("after the engine restarted the container reads %q, want running as %d", s, pid)
	}
	if err := get(); err != nil {
		t.Fatal(err)
	}
	if s := strings.TrimSpace(d.docker("inspect", "-f", "{{.State.Health.Status}}", name)); s != "healthy" {
		t.Fatalf("after the engine reconnected the container's health reads %q, want healthy", s)
	}
	d.docker("update", "--cpus", "1", name)
	d.docker("stop", "--time", "2", name)
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("the container's process %d outlived docker stop: %v", pid, err)
	}
	if s := strings.TrimSpace(d.docker("inspect", "-f", "{{.State.Status}}", name)); s != "exited" {
		t.Fatalf("after docker stop the container reads %q", s)
	}
	if err := get(); err == nil {
		t.Fatal("the published port still serves after the container stopped")
	}
}

// Without live restore an engine that starts ends the containers an
// earlier one left running, here one that died without stopping them. That
// one ran without the machine guard, so it refused a memory reservation.
func TestEngineRestartEndsContainersWithoutLiveRestore(t *testing.T) {
	home, _ := os.UserHomeDir()
	root, err := os.MkdirTemp(home, ".nl")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	sock := filepath.Join(home, ".nl.sock")
	d := startDaemon(t, root, sock, "-machine-guard=false")
	archive, _ := filepath.Glob(filepath.Join(imagesDir, "*toolbox*.tar"))
	if len(archive) != 1 {
		t.Fatalf("toolbox archive: %v", archive)
	}
	d.docker("load", "-i", archive[0])
	// No guard holds a memory reservation, so the engine refuses one.
	if _, err := dockerAt(t, d.host, "create", "--memory-reservation", "64m", "fws/toolbox:1", "hold"); err == nil || !strings.Contains(err.Error(), "memory reservations are not supported without the machine guard") {
		t.Errorf("a memory reservation without the machine guard: %v", err)
	}
	if s := strings.TrimSpace(d.docker("info", "-f", "{{.LiveRestoreEnabled}}")); s != "false" {
		t.Fatalf("docker info reports live restore %s", s)
	}
	const name = "nl"
	d.docker("run", "-d", "--name", name, "fws/toolbox:1", "hold")
	pid, _ := strconv.Atoi(strings.TrimSpace(d.docker("inspect", "-f", "{{.State.Pid}}", name)))
	d.cmd.Process.Kill()
	d.cmd.Wait()
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("the container's process %d did not outlive the engine's crash: %v", pid, err)
	}
	d = startDaemon(t, root, sock)
	defer d.stop()
	if s := strings.TrimSpace(d.docker("inspect", "-f", "{{.State.Status}} {{.State.ExitCode}}", name)); s != "exited 137" {
		t.Fatalf("after the engine restarted the container reads %q, want exited by SIGKILL", s)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("the container's process %d outlived the engine's restart: %v", pid, err)
	}
	d.docker("rm", name)
}

func waitLiveLog(t *testing.T, host, name, text string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "logs", "--follow", name)
	cmd.Env = append(os.Environ(), "DOCKER_HOST="+host)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); cmd.Wait() }()
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		if strings.Contains(sc.Text(), text) {
			return
		}
	}
	t.Fatalf("%s's log ended without %q", name, text)
}

func waitLiveHealthy(t *testing.T, host, name string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "events", "--since", "0",
		"--filter", "container="+name, "--filter", "event=health_status", "--format", "{{.Action}}")
	cmd.Env = append(os.Environ(), "DOCKER_HOST="+host)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); cmd.Wait() }()
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "health_status: healthy" {
			return
		}
	}
	t.Fatalf("%s never reported healthy", name)
}

// supervisorRSS is the resident memory of the shim of the one container
// under the engine root, in KiB, as ps reports it.
func supervisorRSS(t *testing.T, root string) int {
	t.Helper()
	out, err := exec.Command("/bin/ps", "-ax", "-o", "rss=,command=").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) >= 4 && f[2] == "shim" && strings.HasPrefix(f[3], root) {
			kib, _ := strconv.Atoi(f[0])
			return kib
		}
	}
	t.Fatalf("no supervisor runs under %s:\n%s", root, out)
	return 0
}
