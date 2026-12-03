// Package pathmap builds fwsroot, the library the engine loads into every
// container process to give it the container's view of paths, identity,
// users and groups, hostname, processes and network: ports, interfaces,
// routes and names (see src/fwsroot.c). The engine compiles it
// from the source it embeds, with the host's C compiler, once per version.
package pathmap

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

//go:embed src/fwsroot.c
var source []byte

//go:embed src/spawn.c
var spawnSource []byte

// hardenedSource is the header both include (src/hardened.h).
//
//go:embed src/hardened.h
var hardenedSource []byte

// asyncSource is the library's asynchronous lookups, which it includes
// (src/resolve_async.h).
//
//go:embed src/resolve_async.h
var asyncSource []byte

// HostnameVar names the hostname the library presents; package identity
// names the user and group.
const HostnameVar = "FWS_HOSTNAME"

// DomainnameVar names the NIS domain name the library presents with the
// hostname.
const DomainnameVar = "FWS_DOMAINNAME"

// PortDirVar names the directory where the library listens, with Unix
// sockets, on the container's TCP ports that have no host port; RouterVar
// names the port of the container's router (package router), through which
// its own processes reach them.
const (
	PortDirVar = "FWS_PORTDIR"
	RouterVar  = "FWS_ROUTER"
)

// PidsVar names the file of the container's pids limit, which the engine
// rewrites as the limit changes: the library fails a fork with EAGAIN once
// the container runs as many processes.
const PidsVar = "FWS_PIDS"

// IOPolicyFile names the file, beside the pids limit's, of the disk I/O
// policy tier (libsystem.IOPolicy*) the engine writes as an update changes
// a container's block I/O weight: the library sets each process the
// container starts after it to the tier, as the library loads in the
// process or as the process forks.
const IOPolicyFile = "iopolicy"

// MemoryFile names the file, beside the pids limit's, of the container's
// memory limit in MiB, or "max" for none, which the engine rewrites as an
// update lowers it: the library sets it as the kernel's limit, jetsam's,
// on each program a container process starts or executes.
const MemoryFile = "memory.max"

// PidsSocketVar names the socket the container's supervisor answers on with
// how many processes the container runs, which the library compares with
// the limit before a fork.
const PidsSocketVar = "FWS_PIDS_SOCKET"

// PidNSVar is "host" for a container on the host's PID namespace: the
// library presents no pid 1 and lists every process the host does. For a
// container on another's PID namespace it is the host pid of that
// namespace's pid 1.
const PidNSVar = "FWS_PIDNS"

// PidNSFileVar names the file of the container's PID namespace, and
// ProcsVar the socket its shim answers on about it (package pidns).
const (
	PidNSFileVar = "FWS_PIDNSFILE"
	ProcsVar     = "FWS_PROCS"
)

// HelperVar names the engine's helper binary, as a process listing shows
// it: the library leaves the container's exec anchor out of listings.
const HelperVar = "FWS_HELPER"

// NetworkVar names the stack's network file, which lists its members'
// addresses, names and host ports; AddressVar names the container's own
// member address.
const (
	NetworkVar = "FWS_NETWORK"
	AddressVar = "FWS_ADDRESS"
)

// DNSVar is set for a container with DNS servers, search domains or
// options of its own: the library resolves a name its /etc/hosts and its
// stack's members do not answer through the container's router
// (router.Resolve) rather than the host's resolver.
const DNSVar = "FWS_DNS"

// Mount is a volume or bind mount: Dest in the container, and Source, the
// host directory or file behind it.
type Mount struct{ Dest, Source string }

// MountsVar is the variable that presents mounts at their destinations, or
// "" when there are none. Each source is resolved, as the kernel reports a
// working directory inside it.
func MountsVar(ms []Mount) (string, error) {
	var lines []string
	for _, m := range ms {
		src, err := filepath.EvalSymlinks(m.Source)
		if err != nil {
			return "", err
		}
		if strings.ContainsAny(m.Dest+src, "\t\n") {
			return "", fmt.Errorf("mount %s at %s: a tab or newline in a path", src, m.Dest)
		}
		lines = append(lines, filepath.Clean(m.Dest)+"\t"+src)
	}
	if len(lines) == 0 {
		return "", nil
	}
	return "FWS_MOUNTS=" + strings.Join(lines, "\n"), nil
}

// PortsVar is the variable that maps the container's ports, keyed as
// "80/tcp", onto the host ports behind them, or "" when there are none: the
// library binds and reaches a container port through its host port.
func PortsVar(ports map[string]int) (string, error) {
	keys := make([]string, 0, len(ports))
	for k := range ports {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var entries []string
	for _, k := range keys {
		num, proto, _ := strings.Cut(k, "/")
		if proto != "tcp" && proto != "udp" {
			continue
		}
		if _, err := strconv.ParseUint(num, 10, 16); err != nil {
			return "", fmt.Errorf("port %q: %w", k, err)
		}
		entries = append(entries, fmt.Sprintf("%s/%s=%d", num, proto, ports[k]))
	}
	if len(entries) == 0 {
		return "", nil
	}
	return "FWS_PORTS=" + strings.Join(entries, ","), nil
}

// weakSymbols are the linker's flags for the functions the library binds
// weakly: the IOKit functions it stands in for, from whichever image
// provides them, as it links no framework, and the socket calls'
// cancellation-free variants, which no header declares, and the private
// dnssd client Network.framework resolves through, which the SDK's stub
// leaves partly out.
var weakSymbols = []string{
	"-Wl,-U,_IORegisterForSystemPower", "-Wl,-U,_IONotificationPortCreate",
	"-Wl,-U,_connect$NOCANCEL", "-Wl,-U,_sendto$NOCANCEL", "-Wl,-U,_sendmsg$NOCANCEL",
	"-Wl,-U,_recvfrom$NOCANCEL", "-Wl,-U,_recvmsg$NOCANCEL", "-Wl,-U,_accept$NOCANCEL",
	"-Wl,-U,_posix_spawn_file_actions_addchdir",
	"-Wl,-U,_dnssd_getaddrinfo_set_hostname", "-Wl,-U,_dnssd_getaddrinfo_set_queue",
	"-Wl,-U,_dnssd_getaddrinfo_set_result_handler", "-Wl,-U,_dnssd_getaddrinfo_set_event_handler",
	"-Wl,-U,_dnssd_getaddrinfo_set_protocols",
	"-Wl,-U,_dnssd_getaddrinfo_activate", "-Wl,-U,_dnssd_getaddrinfo_invalidate",
	"-Wl,-U,_dnssd_getaddrinfo_result_get_address", "-Wl,-U,_dnssd_getaddrinfo_result_get_hostname",
	"-Wl,-U,_dnssd_getaddrinfo_result_get_actual_hostname", "-Wl,-U,_dnssd_getaddrinfo_result_get_type",
	"-Wl,-U,_dnssd_getaddrinfo_result_get_interface_index", "-Wl,-U,_dnssd_getaddrinfo_result_get_protocol",
	"-Wl,-U,_dnssd_getaddrinfo_result_get_provider_name", "-Wl,-U,_dnssd_getaddrinfo_result_get_tracker_hostname",
	"-Wl,-U,_dnssd_getaddrinfo_result_get_tracker_owner", "-Wl,-U,_dnssd_getaddrinfo_result_get_tracker_is_approved",
	"-Wl,-U,_dnssd_getaddrinfo_result_get_validation_data", "-Wl,-U,_dnssd_getaddrinfo_result_is_from_cache",
	"-Wl,-U,_dnssd_getaddrinfo_result_get_ech_config", "-Wl,-U,_dnssd_getaddrinfo_result_get_negative_reason",
	"-Wl,-U,_dnssd_getaddrinfo_result_enumerate_alpn_values", "-Wl,-U,_dnssd_getaddrinfo_result_get_doh_uri",
}

// archs are the architectures the library is built for, on Apple silicon:
// Apple's own programs are arm64e.
func archs() []string {
	return []string{"-arch", "arm64", "-arch", "arm64e"}
}

// CFlagsVar names clang flags Build adds to both programs, such as CI's
// UndefinedBehaviorSanitizer build, which traps where the C would act
// undefined: -fsanitize=undefined -fsanitize-trap=undefined.
const CFlagsVar = "FWS_CFLAGS"

// Build compiles the library into dir, and the spawn helper beside it as
// Spawner names it, unless a build of these sources and flags is there
// already, and returns the library's path.
func Build(dir string) (string, error) {
	extra := strings.Fields(os.Getenv(CFlagsVar))
	h := sha256.New()
	h.Write(source)
	h.Write(spawnSource)
	h.Write(hardenedSource)
	h.Write(asyncSource)
	h.Write([]byte(strings.Join(extra, "\x00")))
	out := filepath.Join(dir, "fwsroot-"+hex.EncodeToString(h.Sum(nil)[:8])+".dylib")
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(dir, "build-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	src := filepath.Join(work, "fwsroot.c")
	if err := os.WriteFile(src, source, 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(work, "hardened.h"), hardenedSource, 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(work, "resolve_async.h"), asyncSource, 0o644); err != nil {
		return "", err
	}
	lib := filepath.Join(work, "fwsroot.dylib")
	args := append(append([]string{"clang", "-dynamiclib", "-O2", "-Wall", "-Werror"}, weakSymbols...), archs()...)
	if err := clang(append(append(args, extra...), "-o", lib, src)); err != nil {
		return "", err
	}
	spawnSrc := filepath.Join(work, "spawn.c")
	if err := os.WriteFile(spawnSrc, spawnSource, 0o644); err != nil {
		return "", err
	}
	spawn := filepath.Join(work, "spawn")
	if err := clang(append(append([]string{"clang", "-O2", "-Wall", "-Werror"}, extra...), "-o", spawn, spawnSrc, "-lsandbox")); err != nil {
		return "", err
	}
	// Another engine might have built them meanwhile; either build is the
	// same. The library goes last: its presence says the helper is there.
	if err := os.Rename(spawn, Spawner(out)); err != nil {
		return "", err
	}
	if err := os.Rename(lib, out); err != nil {
		return "", err
	}
	return out, nil
}

// Spawner is the spawn helper Build compiled beside the library lib.
func Spawner(lib string) string {
	return strings.TrimSuffix(lib, ".dylib") + "-spawn"
}

func clang(args []string) error {
	cmd := exec.Command("/usr/bin/xcrun", args...)
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build the container library with clang, which the Xcode Command Line Tools provide (xcode-select --install): %v\n%s", err, b)
	}
	return nil
}
