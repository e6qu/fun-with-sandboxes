# History

What the project built, in order, and what the bugs along the way taught.
[PLAN](../PLAN.md) has the status; [DESIGN](DESIGN.md) describes the
design as it stands. Figures are measurements of their day.

## The first milestone

Two independent Compose stacks (`postgres` + `redis` + a small app each)
run concurrently on a macOS CI runner, serve queries on different assigned
ports, cannot reach each other's ports or paths, and `down` on one leaves
the other working and frees its ports. Later pull requests widened the
Docker API, Compose and Testcontainers surface, each tested on the macOS
runner.

## Kubernetes in Docker (KinD)

kind starts each node as a privileged container from a node image, whose
kubelet runs pods as containers. The official `kindest/node` image is
Linux, so the project built the same contract from macOS parts:

1. **Nested engines and `fws/dind`** ([#48](https://github.com/e6qu/fun-with-sandboxes/pull/48)): a privileged container gets an
   engine of its own, whose containers run in sandboxes the outer engine
   applies.
2. **Podman's API** ([#48](https://github.com/e6qu/fun-with-sandboxes/pull/48)): kind's `podman` provider and `podman-compose`
   drive fwsd as its `docker` provider does.
3. **A control plane for darwin** ([#50](https://github.com/e6qu/fun-with-sandboxes/pull/50)): `etcd`, `kube-apiserver`,
   `kube-controller-manager`, `kube-scheduler`, `kubectl` and `kubeadm`,
   built with Nix from upstream's sources (`images/kubernetes`).
4. **A kubelet for macOS** ([#50](https://github.com/e6qu/fun-with-sandboxes/pull/50)): upstream's kubelet with the darwin parts
   its tree lacks (`images/kubernetes/kubelet-darwin.patch`): machine and
   node statistics from macOS's kernel, a container manager without
   cgroups, and the static pod watcher on kqueue. fwsd serves CRI
   (`internal/cri`); pod sandboxes are `fws/pause` containers.
5. **Cluster networking and Services** ([#53](https://github.com/e6qu/fun-with-sandboxes/pull/53)): pod addresses from the
   engine's IPAM, `fws-kube-proxy` mapping Services onto the engine,
   cluster names answered by the container library's resolver (no
   CoreDNS), and nested engines on a shared network handing one another
   their pods.
6. **`fws/kind-node`** ([#54](https://github.com/e6qu/fun-with-sandboxes/pull/54)): the node image kind expects, with kubeadm's
   phases run in place of systemd units, so `kind create cluster --image
   fws/kind-node` brings up single- and multi-node clusters.
7. **Tests**: `TestKindCluster` creates a two-node cluster, loads images,
   reaches a Deployment through its Service and NodePort, exports logs and
   deletes the cluster; `TestK3sModule` runs Testcontainers' k3s module on
   `fws/k3s`, built from `fws/kind-node`'s parts.

Bringing up the kubelet took darwin implementations of Kubernetes'
`hostutil`, `mount-utils` and `subpath` packages (one mount namespace, so
every mount is in effect `rshared`; `getfsstat` for the mount table; a
memory-backed `emptyDir` is a directory on disk), `/etc/resolv.conf`
written as Docker writes it, and a CRI stream listener that opens on first
use.

## Light, steady, general ([#58](https://github.com/e6qu/fun-with-sandboxes/pull/58)–[#66](https://github.com/e6qu/fun-with-sandboxes/pull/66))

The aim: containers lighter than a VM's, whose limits keep the machine
standing, with more of what Docker users write working.

- **A faster test loop.** A round took about three hours. `images` now
  waits for the unit tests; the end-to-end suite runs in shards balanced by
  recorded durations; `fwsd -image-archives` loads an archive only when a
  test first asks for one of its images; `fws-mkimage -reuse` keeps each
  archive whose inputs are unchanged; and entry programs import small
  packages rather than the runtime, so a runtime change no longer rebuilds
  the catalog.
- **Limits the kernel enforces**: a QoS clamp on every container process,
  a fork ceiling below `kern.maxprocperuid`, and machine guards that pause
  the heaviest container under memory pressure or low disk.
- **Scale without cliffs**: event-driven process tracking, so an idle
  container costs nothing; clones and deletions outside the engine's lock.
  Port blocks that grow with a stack were dropped: a profile cannot change
  once applied, so a running container could not reach a block added
  later.
- **Set aside**: mapping Linux package installs (`apt-get install`) to Nix,
  and a converter of Linux images ([PLAN](../PLAN.md#non-goals)).

## Dev containers, GUI apps, DNS and IPv6 clusters ([#67](https://github.com/e6qu/fun-with-sandboxes/pull/67)–[#78](https://github.com/e6qu/fun-with-sandboxes/pull/78))

- **Dev containers and GUI apps** ([#67](https://github.com/e6qu/fun-with-sandboxes/pull/67), [#68](https://github.com/e6qu/fun-with-sandboxes/pull/68), [#77](https://github.com/e6qu/fun-with-sandboxes/pull/77)): the Dev Containers CLI,
  VS Code's server and VS Code itself run in containers, and
  `--security-opt seatbelt=gui` grants the login session's services.
  Programs signed with the hardened runtime are re-signed ad hoc so the
  container library loads into them. The engine writes `/etc/os-release`
  with `ID=darwin`, so VS Code downloads its macOS server, a zip piped to
  `tar -xz` that only libarchive's tar unpacks.
- **Memory limits in the kernel** ([#71](https://github.com/e6qu/fun-with-sandboxes/pull/71)): CI's jetsam experiment showed that
  an unprivileged parent can set a child's fatal footprint limit with
  `posix_spawnattr_setjetsam_ext`, that it survives no fork or exec, and
  that no process can read or change it afterwards. Hence the limit set on
  every program a container starts, and no raising it by `docker update`.
- **What the library costs a start** ([#72](https://github.com/e6qu/fun-with-sandboxes/pull/72)): `BenchmarkStartCost`, run in
  interleaved rounds since a runner's speed drifts more than the parts
  differ, put any inserted library at about 3.5 ms and `fwsroot`'s
  interposing at about 4 ms more, spread evenly over its functions, so no
  few are worth cutting.
- **DNS** ([#72](https://github.com/e6qu/fun-with-sandboxes/pull/72)–[#74](https://github.com/e6qu/fun-with-sandboxes/pull/74)): queries a program sends itself go to the router;
  Network.framework's private dnssd client is answered by the library,
  since a container reaches no mDNSResponder.
- **IPv6 clusters and kind's registry mirrors** ([#75](https://github.com/e6qu/fun-with-sandboxes/pull/75), [#76](https://github.com/e6qu/fun-with-sandboxes/pull/76)).
- **No second sandbox** ([#78](https://github.com/e6qu/fun-with-sandboxes/pull/78)): on macOS 15 and 26 a process under any
  Seatbelt profile, even `(allow default)`, is refused another, so Chromium
  keeps `--no-sandbox` (`TestSecondSandboxRefused`).

## The end of the roadmap and enforced isolation ([#79](https://github.com/e6qu/fun-with-sandboxes/pull/79)–[#85](https://github.com/e6qu/fun-with-sandboxes/pull/85))

- **Presentation** ([#79](https://github.com/e6qu/fun-with-sandboxes/pull/79)): the library presents `PATH` and `HOME` as the
  container's own, and `docker top` a command's paths. The roadmap was
  given an end, and version updates made upkeep.
- **The last gaps** ([#80](https://github.com/e6qu/fun-with-sandboxes/pull/80)): the kubelet's pod limits, a stack's own DNS
  server, Podman's `kube play`.
- **Upkeep** ([#81](https://github.com/e6qu/fun-with-sandboxes/pull/81)–[#83](https://github.com/e6qu/fun-with-sandboxes/pull/83)): Kubernetes 1.37.2, etcd 3.7.4, kind 0.33.0 and the
  catalog at its newest releases, closer to upstream's defaults.
- **Enforced isolation** ([#84](https://github.com/e6qu/fun-with-sandboxes/pull/84)): Seatbelt allow-lists a container's reads,
  as chroot would, instead of denying a list of host roots. A container
  connects over TCP only to its own ports, its router and the egress
  proxy, and the router carries a connection to another member only when
  the two share a network, so network membership is enforced rather than
  presented. The process table's listings are denied; the shim answers the
  library with the container's own processes.
- **Limits macOS can enforce** ([#85](https://github.com/e6qu/fun-with-sandboxes/pull/85)): cpusets, a root size quota on a
  sparse disk image (hdiutil's `b` suffix is a 512-byte sector, which first
  made every quota 512 times its size), and bandwidth. A deadlock, Inspect
  taking a container's lock before the engine's, against Create's order,
  hung kind's clusters on `main`; a test now holds every function to the
  engine's lock first.

## Networks, images, two reviews and the docs ([#86](https://github.com/e6qu/fun-with-sandboxes/pull/86)–[#90](https://github.com/e6qu/fun-with-sandboxes/pull/90))

- **[#86](https://github.com/e6qu/fun-with-sandboxes/pull/86)**: egress and ingress allow lists; bridge options that hold, and
  refusal of those that do not; the container's own routes in the routing
  sysctl; Python, Node.js and Lambda images; `fws catalog`. A review of the
  whole codebase found security holes (a layer's hard link to its own
  symlink linked a host file into the root, since macOS `link(2)` follows
  a symlink source; whiteouts of `.` and `..`; clients without proxy
  credentials skipping allow lists), a nested-network deadlock, races of
  `docker update` with starts, and leaks. CI gained `scripts/lint.sh`, and
  stricter warnings and clang's analyzer for the C library.
- **[#87](https://github.com/e6qu/fun-with-sandboxes/pull/87)**: unparam, unconvert, deadcode and gosec joined the lint. gosec
  gates on a subset of its rules: its unchecked error (G104), integer
  conversion (G115), decompression (G110) and walk (G122) findings were
  read one by one and the two real conversions fixed; the rules left out
  flag what the engine exists to do, running and opening what containers
  ask for. nilaway was tried and what it found fixed, but its remaining
  reports are correlations it cannot follow, with no per-line suppression
  to gate on. Fixed besides: a `COPY` wildcard followed a context link to
  the host, and a git build context's ref could be a `git fetch` option.
  Testcontainers for Go, Java, Python, Node, Bun and Rust came under test,
  with these changes:
  - A mount's unowned files are the looking user's, not root's, so a
    non-root dev container user's Git accepts its workspace.
  - A process's `HOME` is its user's home from `/etc/passwd` where nothing
    names one.
  - A TCP connection to a loopback port outside the container's reach
    fails with `ECONNREFUSED`, as in a network namespace, not with
    Seatbelt's `EPERM`, which programs waiting for a server did not retry.
  - Testcontainers for Java refuses any engine whose OSType is not
    `linux`, but accepts a blank one, which `/info` now gives it.
  - `SetServices` closed old ports before binding new ones, so a node port
    another process held left a network half updated; it now changes
    everything or nothing.
  - `fws-mkimage` refuses an image path in a tree the library leaves to
    the host, where no container would see it.
  - A path the root lacks down to its parent is missing, as under chroot,
    not the host's path that Seatbelt refused; a privileged container's
    engine socket and syslog's stay the host's.
  - Firefox starts AppKit even headless, which aborts without the window
    server and Launch Services, so it runs under `seatbelt=gui`.
- **[#88](https://github.com/e6qu/fun-with-sandboxes/pull/88)**: usage and image-authoring guides, each image's reference, and
  the docs restructured so each fact lives in one place. Images honour or
  refuse what they are given: nginx substitutes only variables that are
  set and passes its arguments on, as rabbitmq-server does; fws/k3s refuses
  the flags it cannot honour; MariaDB reads its configuration directories.
  `fws-mkimage` relocates and verifies every Mach-O file it adds and gives
  accounts their homes. Slow image unpacks and BuildKit commits say where
  their time goes.
- **[#89](https://github.com/e6qu/fun-with-sandboxes/pull/89)**: faster loads, with uncached layers unpacking on twice as many
  workers as there are CPUs; a test that a container without `TZ` or an
  `/etc/localtime` of its own keeps UTC (`TestNoTimeZoneIsUTC`); the
  architecture map ([ARCHITECTURE](ARCHITECTURE.md)) and worked use cases,
  since moved to [USE-CASES](USE-CASES.md).
- **[#90](https://github.com/e6qu/fun-with-sandboxes/pull/90)**: the docs' instructions checked against the code and fixed.

## The second roadmap: what real projects write ([#92](https://github.com/e6qu/fun-with-sandboxes/pull/92))

With the first roadmap finished, [PLAN](../PLAN.md) took a second one: the
gaps a project meets in its own Compose files, Dockerfiles and tests.

- **Go and Java toolchains**: `fws/golang` (1.27, 1.26), with clang for
  cgo; `fws/eclipse-temurin` (17, 21, 25); `fws/maven` and `fws/gradle`
  on Temurin 21 and 25. Each is the vendor's darwin release, as nixpkgs
  lags, re-signed in the container as its hardened binaries first run.
  The JVM reads no proxy variables, so the egress proxy reaches Maven
  through settings generated by `/etc/mavenrc` and Gradle through an init
  script, each from `HTTPS_PROXY` and `NO_PROXY`.
- **The C toolchain's SDK**: the toolchain of `fws/node`, `fws/rust` and
  `fws/golang` built with nixpkgs' macOS SDK, from which nixpkgs takes the
  libraries it builds itself (libresolv, zlib, libiconv, libxml2, SQLite
  and some forty more) and hands them to its own builds alone. A cgo
  program failed to link in `fws/golang`, as Go's net package asks for
  `-lresolv`, and so did anything linking `-lz`. The images' SDK
  (`images/macos-sdk.nix`) puts back Apple's stubs and headers, which
  name the libraries every macOS carries, so what is built runs on any
  Mac; the compiler's wrapper reads it from `DEVELOPER_DIR_` and its
  target, which the images set beside `SDKROOT`, as it ignores
  `SDKROOT`.
- **`java.util.prefs` in files**: the macOS JDK keeps preferences in
  cfprefsd, which the sandbox lets only a GUI container reach, as it
  writes the host user's `~/Library/Preferences`. jshell, which keeps its
  history there, failed as it exited, and from 21 on hung. Its natives
  for the Linux JDK's file store are not built for macOS, and
  CoreFoundation's switch to bypass the daemon is reported ignored on
  macOS 15 and 26, so the image links a module of its own, `fws.prefs`,
  into the JDK's runtime image: a `PreferencesFactory` that java.prefs
  finds ahead of the platform's, keeping each tree in one file below the
  home, under a lock other JVMs take. The JDK is linked from Adoptium's
  jmods and its class-data-sharing archives made again; a setting the
  JVM reads from the environment would have printed itself at each
  start.
- **`--memory-reservation`** is held rather than refused: the memory guard
  pauses first the container furthest past its reservation. Where no
  guard runs, with `-machine-guard=false` or in a nested engine, it is
  refused.
- **tmpfs `size`** is held rather than refused: a sized mount or tmpfs
  volume is a sparse APFS disk image of its own, made new at each start.
  A RAM disk was considered: it would hold the mount in memory, as Linux
  does, but out of the machine guard's sight, while disk images were
  already proven by root quotas. APFS keeps room of its own that grows
  with the volume, so the engine measures it for each size and makes the
  image so that the volume has the size free. That room does not shrink
  in step with a small volume: a 4 MiB tmpfs, made again smaller by what
  a 36 MiB image had kept, came out with less than 4 MiB free, and was
  taken as close enough. An image short of the size is now made larger
  again until it holds it.
  Then a 4 MiB tmpfs that statfs reported with more than 4 MiB free
  refused a 3 MiB write: APFS keeps more for its own than it reports as
  used. The engine now measures a volume by what preallocation gives a
  file, which writes no data, and makes it again, empty, at the size
  measured; a macOS unit test fills volumes of each size to check it.
  Volumes so made take their size a megabyte at a time, but still refuse
  one write of their size: APFS sets aside more than a write's bytes for
  it. That is a limitation, and the test writes a megabyte at a time.
  The new test found `hdiutil detach -force` failing now and then with
  `EBUSY` while other tests attached and detached images beside it; a
  busy detach is now tried again for a few seconds, for containers' tmpfs
  and roots too. A detach that reported the device busy can still finish
  after hdiutil exits, so the next found no such file: a directory no
  longer mounted is now taken as detached. A compose service's sized
  tmpfs later failed at `hdiutil create`, which said nothing under
  `-quiet`, while the end-to-end tests' daemons made images beside it:
  fws's `hdiutil` runs now take a lock in the user's temporary directory,
  one at a time, and print what hdiutil says when one fails. With the
  lock held, a unit test's `hdiutil create` still found a resource busy
  just after its last image was detached, as a detach that hdiutil
  reported can still be finishing: a create that says so is now tried
  again for a few seconds, from no image, as a busy detach is.
- The toolbox image printed that it was listening before it bound its
  port, so the live-restore test, which asks the moment the line shows,
  had its first request reset; the port is now bound first.
- The toolchain images lacked `dsymutil`, which Go's linker runs after a
  link through clang, as cgo's are: a cgo build failed in `fws/golang`.
  LLVM's, from the bintools behind the compiler's wrappers, is now on
  `PATH` in each of them, as Xcode's is.
- BuildKit's `RUN --mount=type=tmpfs,size=` dropped its size; it is now
  held the same way.
- A tmpfs mount's directory took its destination with `/` made `_`, so
  `/a/b` and `/a_b` shared one; the destination is now escaped.
- With the nine new images, the image build's runner failed reads and
  writes with `EILSEQ`, the runner's own log included, at the same point
  of the build twice, the second time with 67 GB shown free: what ran out
  is room for what the build writes, which deleting files did not give
  back. fws-mkimage wrote each image some three times over: a copy of its
  closure, each layer's tar, and that tar compressed. It now stages the
  closure as APFS clones on the store's volume, which write none of the
  data, and compresses each layer as it writes it. CI logs the room left
  and the disks' writes every ten minutes, and fws-mkimage names each
  image it makes, and the one that fails. A later run's build failed and
  its runner, stuck as the job ended, sent no log at all: the build's
  output and Nix's logs are now kept on the store's volume and uploaded
  when it fails, and the JDKs, whose build checks what it changes, are
  built ahead of the images. The fault came back as a read: fws-mkimage
  read the whole of every file of each image's closure to look for a
  `#!` line, the toolchain images' macOS SDK included, and the read of a
  header that the images before it had read failed with `EILSEQ`. It now
  reads a file's first bytes, and the rest only of a script. The next
  run's store lost a file itself, which no image had yet failed to read,
  and the runner's log on 2026-12-11 had failed to write too: the disk,
  not the files fws-mkimage touches. What the build could cut was what it
  wrote, and some 30 GB of it was waste: Go stamped every binary the
  build made with its commit, fws-mkimage among them, whose digest is an
  input of every archive, so no build ever kept an earlier archive, yet
  each restored and unpacked the earlier catalog first. The build now
  makes the same binaries from the same sources, and CI restores only a
  catalog the same fws-mkimage made. Then a kind node image came out
  with `kubeadm`, `kubectl` and the kubelet the right size and all
  zeros, and its clusters failed with `exec format error`, though
  `kubeadm` had run from the store just before: Nix had fetched both
  packages moments earlier, and the clones took blocks the disk did not
  yet hold their data in. fws-mkimage flushed each file before cloning
  it and read every clone back against its source; the run after found
  no clone that differed in the whole catalog, but lost a file from the
  store again, a derivation that Nix had written and still listed as
  valid, so that evaluating Kubernetes took it as written and failed to
  read it. A Nix build that fails so is now tried again with `--repair`,
  which writes such derivations anew. In the next, the clones of all
  3161 files of a Python that Nix had fetched 15 seconds before read
  otherwise than their sources, flushed or not, and a header of the macOS
  SDK, which images before had read, failed to read with `EILSEQ`. A
  flush of every file of every image, each a whole disk's, and a read of
  every clone, the SDK's included, were load the runner's disk did
  without before: fws-mkimage now flushes nothing and reads back the
  clones of files changed in the last ten minutes, and an image whose
  read of the store fails with `EILSEQ` is made again once
  `nix-store --repair-path` has fetched those paths anew. The run after
  read the whole catalog without a fault until the Bun image found a file
  of Apple's libiconv, fetched an hour before and listed by its
  directory, gone: a store file that is missing is fetched anew the same
  way, and an image is made up to three times. On `main`, a whole store
  path of OpenSSL, which the images before had read, went missing,
  and the refetch failed: the daemon has no `--repair-path`. A build in
  repair mode, `nix-store --realise --repair`, which the daemon does for
  a trusted user, fetches the path anew instead.
- InfluxDB's entrypoint, as the official script does, took the setup
  server as up once `influx ping` answered, which `/health` does as soon
  as influxd listens: on a slow start, setup asked while the migrations
  still ran got 503 and the container exited. It now waits for `/ready`
  as well.

## Investigations

Findings still worth knowing, each with what the code does since.

**Processes outliving their container.** PostgreSQL's `pg_ctl` starts the
server in a session of its own, and the server overwrites its arguments and
environment, so neither the process group nor an environment tag found its
children. The kernel's lasting mark is the *responsible process*: the main
process is spawned with responsibility disclaimed, so macOS holds it
responsible for everything started under it, and the shim follows those
processes.

**ClickHouse's exit code 134.** Three darwin differences:

- ClickHouse listens on `::` and then `0.0.0.0` at one port, which the
  library binds to one socket file; it now refuses the second bind with
  `EADDRINUSE`, as Linux does.
- Darwin fails `getpeername` and `setsockopt` with `EINVAL` on a socket
  shut down both ways, where Linux succeeds, so the library sets
  `SONPX_SETOPTSHUT` on every listener.
- `pthread_setname_np` names a thread through `proc_info` of `getpid()`,
  which the library made 1, the kernel's launchd; `getpid` returns the
  host pid in that call.

**Create raced Testcontainers' reaper.** Cloning a large root under the
engine's lock took 10 s, long enough for the previous subtest's reaper to
remove the new container. Create clones before taking the lock, and
removal moves a root to a trash directory.

**Links in an image resolved on the host.** Mount points, hosts files, the
home directory, a build's `COPY` and volume copy-up followed absolute links
to host paths, so `/data -> /Users/me` with a volume at `/data/x` wrote the
host's `/Users/me/x`. Each now resolves inside the root, as a chroot would.

**`docker compose up --build` stalls.** BuildKit's snapshotter measured
each committed snapshot by walking every file of all layers below, 6 to 7 s
per layer of a Nix image. It now measures only what a snapshot adds, when
BuildKit first asks. CRI's `ImageFsInfo` likewise walked every root on each
call; roots are now measured once at unpack, container roots at most every
30 s.

**Per-call overhead.** Each `stat` read two extended attributes at about
9 µs apiece; the library now reads them only from files marked
`UF_NODUMP`, which `stat` returns anyway, and tries a call on the
container's file first with the kernel refusing links on the way. `stat`
and `open` of a file the container holds run within about a microsecond of
native.

**Container start cost.** A start took 1.15 s because the suite built
`fws-shim` with the race detector, and a race-built Go binary takes about
half a second to start on macOS. Of the remaining ~20 ms, compiling the
profile took about 15 ms while applying bytecode takes 35 µs, so profiles
are compiled once and kept. The Go spawn helper gave way to the C helper,
which forks the exec anchor itself.

**MongoDB's `ECONNREFUSED 127.0.0.1:65535`.** A router request began with
the port, and `0xffff` marked a relay, so `mongosh`'s SOCKS5 tunnel on an
ephemeral port 65535 was refused, one run in 16384. Requests now lead with
a byte naming their kind.

**The pids limit's cost.** Every `fork` listed every process of the user to
count the container's. The shim now reads a fork's children from the
kernel's per-parent list and answers the library's count on a socket.
