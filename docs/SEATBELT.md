# Seatbelt

Seatbelt is the macOS sandbox (`Sandbox.kext`, `libsandbox`,
`sandbox-exec`) that App Sandbox, Safari and most system daemons run
inside; GhostPack's *Seatbelt* is an unrelated Windows tool. It is the one
confinement macOS gives an unprivileged process, so fws confines every
container with it. This page covers what Seatbelt does, how to write and
test a profile by hand, and the profile fws renders for each container.

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.rfc-editor.org/info/rfc2119).

## How it works

A kernel extension checks each operation a sandboxed process makes against
the process's profile. The operations cover:

- reading and writing files;
- binding and connecting sockets;
- looking up and registering Mach services;
- POSIX and System V IPC;
- opening IOKit user clients;
- executing programs;
- signalling other processes.

The profile allows or denies each operation, and a denied one fails with
`EPERM` (`Operation not permitted`).

A process enters a sandbox once and cannot leave it:

- `sandbox-exec -f profile.sb command` runs a command under a profile.
- A program can sandbox itself with `sandbox_init` or
  `sandbox_init_with_parameters` from `libsandbox`.
- Every child the process forks or executes inherits the sandbox.
- A sandboxed process cannot enter a second one: macOS refuses
  `sandbox_init` and `sandbox_apply` with `EPERM` to a process under any
  profile, even `(allow default)`, on macOS 15 and 26
  (`TestSecondSandboxRefused`).
- No root is needed for any of it.

Apple marks `sandbox-exec` deprecated and leaves the profile language
undocumented, but both keep working, and macOS's own services depend on
them. The best references are Apple's profiles in
`/System/Library/Sandbox/Profiles/` and `/usr/share/sandbox/`.

## The profile language

Profiles are written in SBPL, a small Scheme dialect. A profile is a version
line followed by rules:

```scheme
(version 1)
(deny default)
(import "system.sb")
(allow file-read* (subpath "/usr") (literal "/etc/hosts"))
(allow file-write* (subpath "/tmp/work"))
(allow network-bind (local ip "localhost:8080"))
(allow network-outbound (remote ip "localhost:5432"))
```

- **`(deny default)`** denies every operation the profile does not allow;
  `(allow default)` allows every one it does not deny.
- **`(import "system.sb")`** pulls in Apple's baseline, the operations
  `dyld` and libSystem need to start any process at all.
- **Operations** are named, and a trailing `*` names a family:
  - `file-read*` covers `file-read-data` and `file-read-metadata`;
  - `file-write*` covers create, unlink, xattr and the rest.
  - others fws's profile uses: `process-exec*`, `network-bind`,
    `network-outbound`, `mach-lookup`, `mach-register`, `ipc-posix-shm*`,
    `ipc-sysv*`, `iokit-open`, `signal`, `process-info*`, `sysctl-read`.
- **Filters** narrow a rule:
  - `(literal "/path")` matches one path, and `(subpath "/dir")` a directory
    and everything in it.
  - `(regex #"^/dev/ttys[0-9]+$")` matches a pattern.
  - `(local ip "localhost:8080")` and `(remote ip "localhost:5432")` match
    addresses; `localhost` matches `127.0.0.1` and `::1`.
  - `(global-name "com.apple.foo")` and `(global-name-prefix "fws.")` match
    Mach service names.
  - `(ipc-posix-name-prefix "fws1234.")` matches POSIX shared memory and
    semaphore names.
- **Parameters** keep paths out of the profile text: `(param "ROOT")` reads
  a value that `sandbox-exec -D ROOT=/some/dir` or
  `sandbox_init_with_parameters` supplies.

Two rules of precedence matter:

1. **Among rules for the same operation, the last one that matches wins.**
   So a profile denies broadly and then allows what it owns:

   ```scheme
   (deny file-write*)
   (allow file-write* (subpath "/tmp/work"))
   ```

2. **An `allow` with no filter outranks every filtered rule for its
   operation, wherever it stands.** `(allow file-read*)` would undo any
   later `(deny file-read* (subpath ...))`. To allow broadly and still deny
   within, give the broad rule a filter of its own: `(allow file-read*
   (subpath "/"))`. A `deny` with no filter has no such rank: the filtered
   `allow` after it in rule 1's example still wins.

Matching uses resolved paths. `/var` is a symbolic link to `/private/var`
and `/tmp` to `/private/tmp`, so a rule MUST name `/private/tmp/work` to
cover a file a program opens as `/tmp/work/file`.

## Tutorial

Each step runs on any Mac, as your own user, with nothing to install. Keep
a second terminal open to watch denials as they happen:

```bash
log stream --style compact --predicate 'sender == "Sandbox"'
```

### 1. Writes confined to one directory

Make a directory, resolved, and a profile that lets a process write there
and nowhere else:

```bash
mkdir -p /tmp/sb-tutorial/work && cd /tmp/sb-tutorial
```

```bash
cat > writes.sb <<'EOF'
(version 1)
(allow default)
(deny file-write*)
(allow file-write* (subpath (param "WORK")) (literal "/dev/null"))
EOF
```

```bash
sandbox-exec -f writes.sb -D WORK=/private/tmp/sb-tutorial/work sh -c 'echo ok > /tmp/sb-tutorial/work/inside && echo wrote inside'
```

```bash
sandbox-exec -f writes.sb -D WORK=/private/tmp/sb-tutorial/work sh -c 'echo no > ~/outside'
```

The first command prints `wrote inside`. The second fails with `Operation
not permitted`, and the log stream shows a line like `sh(4242) deny(1)
file-write-create /Users/you/outside`.

### 2. Reads denied below an allowed tree

Allow reading everything, then deny one directory, and give the broad rule
a filter so the deny can take effect:

```bash
cat > reads.sb <<'EOF'
(version 1)
(allow default)
(allow file-read* (subpath "/"))
(deny file-read* (subpath (param "SECRET")))
EOF
```

```bash
mkdir -p secret && echo hidden > secret/file
```

```bash
sandbox-exec -f reads.sb -D SECRET=/private/tmp/sb-tutorial/secret cat secret/file
```

```bash
sandbox-exec -f reads.sb -D SECRET=/private/tmp/sb-tutorial/secret cat writes.sb
```

The first `cat` is denied, and the second reads `writes.sb`. Replace the
third line of `reads.sb` with a bare `(allow file-read*)` and both reads
succeed: the unfiltered rule outranks the deny below it.

### 3. Network confined to one port

Let a server listen on loopback port 8080 alone:

```bash
cat > net.sb <<'EOF'
(version 1)
(allow default)
(deny network-bind)
(allow network-bind (local ip "localhost:8080"))
EOF
```

```bash
sandbox-exec -f net.sb python3 -m http.server 8080 --bind 127.0.0.1
```

```bash
sandbox-exec -f net.sb python3 -m http.server 8081 --bind 127.0.0.1
```

The first server starts and serves `http://127.0.0.1:8080`. The second
fails with `PermissionError: [Errno 1] Operation not permitted`. Binding
`0.0.0.0:8080` fails too, because the rule names loopback alone.

### 4. Children inherit the sandbox

```bash
sandbox-exec -f writes.sb -D WORK=/private/tmp/sb-tutorial/work sh -c 'sh -c "echo nested > ~/outside"'
```

The inner shell is denied as its parent was. Nothing it executes, and no
environment it sets, takes it out of the sandbox.

### 5. Clean up

```bash
rm -rf /tmp/sb-tutorial
```

## How fws uses it

Every container process runs under a profile that `internal/seatbelt`
renders from the container's spec (`seatbelt.Spec`).
[ARCHITECTURE](ARCHITECTURE.md#security-boundaries) sets out what the
profile enforces beside what the engine's other processes enforce and
what the container library only presents. Each section denies an
operation family and then allows what the container owns:

| Section | Allows |
|---|---|
| Baseline | `(deny default)` with Apple's `system.sb`, then forks, sysctl reads but the process table's listings (`ProcListings`, unless on the host's PID namespace), pseudo-terminals, `file-ioctl`, IPC, inbound network and socket creation, except kernel control and link-layer sockets (domains 32 and 27) |
| File writes | the container's root (unless read-only), its writable volumes, its port directory, files the engine names (such as the shared-memory ledger) and a few devices |
| File reads | nothing, then, as under chroot: the container's root and volumes, its port directory, the container library and helper, its stack's network file and limit files, the system trees every process needs (`SystemReadPaths`), and the host files a root would hold (`HostReadPaths`: the shells, `/private/var/select`, the time zone, `/private/etc/ssl`, `services`, `protocols`). A container granted the user's session reads everything under `/` but the engine's state and the trees that hold user data or other software (`DeniedReadRoots`). Of the files outside the root and the system tree, only the container library can be mapped executable |
| Execution | programs in the root and in volumes not mounted `noexec`, the system shells `popen()` and `system()` hard-code and `/usr/bin/env` for scripts' interpreters (`SystemShells`), and the engine's helper binary `fws-shim`, which starts the exec anchor and runs `fws-memexec` |
| Network | Unix sockets in the root, volumes and port directory, the shim's sockets, a privileged container's nested engine API, and syslog's; binds on the loopback host ports behind the container's ports; connections to those ports, its router's and, with internet access, the egress proxy's; UDP datagrams to its stack's block, where the routers' relays and flow ports lie. Another member is reached only through the container's router, which checks they share a network |
| Mach services | lookups of a fixed list of Apple services (`MachServices`), and registering and looking up the container's own under its IPC prefix |
| IPC | POSIX shared memory and semaphores under the container's IPC prefix, and System V IPC, whose keys the container library keeps apart; `--ipc none` denies both, `--ipc host` leaves POSIX names open |
| Signals and process information | processes in the same sandbox only, and their task name ports; every process with `--pid host` |
| The user's session | nothing, unless the container was created with `--security-opt seatbelt=gui`: then lookups of the window server, pasteboard, Launch Services, fonts, input methods, preferences, audio and GPU services (`GUIMachServices`), the IOKit user clients of surfaces, the GPU, displays and audio (`GUIIOKitClasses`), IOKit properties, preference reads, and the fonts, colour profiles and keyboard layouts under `/Library` (`GUIReadPaths`). The keychain's services stay denied |
| Read-only and masked paths | last, so no allowance above reaches them: writes denied under read-only paths, reads and writes under masked ones |
| IOKit and the rest | nothing: `(deny default)` keeps them denied |

Since the last matching rule wins, a container's read of a file, by its
resolved host path, comes out of the profile's rules
(`internal/seatbelt/profile.go`) as this shows:

```mermaid
flowchart TD
  R["file read, by resolved host path"] --> MASK{"under a masked path?"}
  MASK -->|"yes"| DENY["denied: EPERM"]
  MASK -->|"no"| OWN{"the root, a volume, the port directory, the system tree, the library, a file the engine names?"}
  OWN -->|"yes"| ALLOW["allowed"]
  OWN -->|"no"| GUI{"created with seatbelt=gui?"}
  GUI -->|"yes"| GRP{"under GUIReadPaths: fonts, colour profiles, keyboard layouts?"}
  GRP -->|"yes"| ALLOW
  GRP -->|"no"| DR{"under DeniedReadRoots or the engine's state?"}
  DR -->|"yes"| DENY
  DR -->|"no"| ALLOW
  GUI -->|"no"| HRP{"under HostReadPaths?"}
  HRP -->|"yes"| ALLOW
  HRP -->|"no"| DENY
```

A connection or datagram the container sends comes out of the network
rules so:

```mermaid
flowchart TD
  S["connect or send"] --> UX{"a Unix socket?"}
  UX -->|"yes"| UOK{"in the root, a volume or the port directory, or the shim's, syslog's or a nested engine's socket?"}
  UOK -->|"yes"| ALLOW["allowed"]
  UOK -->|"no"| DENY["denied: EPERM"]
  UX -->|"no"| TCP{"TCP to localhost: a port it binds, its router or its egress proxy?"}
  TCP -->|"yes"| ALLOW
  TCP -->|"no"| UDP{"UDP to localhost, on a port of its stack's block?"}
  UDP -->|"yes"| ALLOW
  UDP -->|"no"| DENY
  DENY -->|"TCP to loopback: the library reports"| REF["ECONNREFUSED"]
```

A denied operation fails with `EPERM`, with one exception the container
library makes: a TCP connection to a loopback port outside the container's
reach, the host's, fails with `ECONNREFUSED`, as it would in a network
namespace where nothing listens there.

The engine applies the profile without `sandbox-exec`
([DESIGN §3a](DESIGN.md#3a-isolation-and-limits-without-cgroups) has the
details):

- `fws-shim`, the container's supervisor, starts the main process through
  the C spawn helper (`internal/pathmap/src/spawn.c`), which applies the
  profile's compiled bytecode with `sandbox_apply` and executes the
  container's program; both builders start each build step the same way. The engine compiles each profile text once, with
  `sandbox_compile_string`, and keeps the bytecode as `profile.bin`; where
  macOS refuses it, the helper compiles the text with `sandbox_init`.
- No Apple-signed binary sits between the helper and the program, so the
  container library reaches every container process: macOS strips
  `DYLD_INSERT_LIBRARIES` from programs Apple signs.
- dyld drops the variable for programs signed with the hardened runtime
  too, as vendors' downloads are. The helper, and the library at every
  exec, replace such a program's signature with an ad hoc one without the
  runtime's flags before it starts (`internal/pathmap/src/hardened.h`),
  where the container's profile lets them write the file.
- No program in a container can sandbox itself further, since macOS
  refuses a second profile; Chromium-based applications therefore run with
  `--no-sandbox`.
- A process can signal only processes of its own sandbox, and a process
  that enters a profile by itself is a sandbox of its own (step 4 of the
  tutorial shows the inheritance). So the main process's helper starts an
  exec anchor inside the sandbox before it executes the program, and
  `docker exec` and health checks start through the anchor, in the same
  sandbox as the main process.

Seatbelt decides what a container can do; the library decides only what it
sees.

### Reading a container's profile

The engine writes each run's profile into the container's state directory,
`profile.sb` for the main process, with its compiled bytecode beside it as
`profile.bin`:

```bash
id=$(docker inspect -f '{{.Id}}' my-container | cut -c1-12)
```

```bash
cat ~/.fws/stacks/*/c/$id/profile.sb
```

Execs and health checks run in the main process's sandbox, through its
anchor, so `profile.sb` confines them too.

To try a command under a container's exact confinement, run it with
`sandbox-exec -f` on that file. It runs without the container library,
though: it sees host paths and ports.

### Finding what a container was denied

Seatbelt logs every denial. While a container runs:

```bash
log stream --style compact --predicate 'sender == "Sandbox"'
```

Afterwards, each distinct denial once, by process:

```bash
log show --last 1h --style compact --predicate 'sender == "Sandbox"' | sed -n 's/.*Sandbox: \([^(]*\)([0-9]*) \(deny.*\)/\1 \2/p' | sort | uniq -c | sort -rn
```

CI prints the same summary whenever an end-to-end run fails.

### Changing the profile

Each rule has a test in `internal/seatbelt`:

- `profile_test.go` checks the rendered text: each rule is present, and in
  the order precedence needs.
- `sandbox_darwin_test.go` runs a probe under the real sandbox on macOS. It
  tries each operation the profile is meant to deny a container, and each
  one it is meant to allow.
- `nested_darwin_test.go` (`TestSecondSandboxRefused`) checks that macOS
  still refuses a second profile, and `bench_darwin_test.go` times compiling
  and applying one.

A new rule ships with a probe that tries to break it. The end-to-end suite
in `tests/e2e` does the same with whole containers and stacks, for example
`TestTwoStacksRunSideBySideInIsolation`.

## Limits

Seatbelt confines a process. It does not virtualise one:

- **The host's view stays visible.** A container shares the host's pids,
  its loopback and its System V IPC keys.
- **Containers run as the engine's user.** Seatbelt stops a container from
  reading or writing what its profile denies. It is still no security
  boundary against code that sets out to attack the host:
  [LIMITATIONS](../LIMITATIONS.md) lists what that leaves open.
- **The interface is undocumented.** Apple can change Seatbelt's operations
  and filters between macOS releases. The rule tests in `internal/seatbelt`
  are what notice.
