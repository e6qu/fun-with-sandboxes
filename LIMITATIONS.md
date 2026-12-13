# Limitations

Where fws differs from Docker on Linux, and why. Almost every limit follows
from running with no root and no virtual machine, on what macOS offers an
unprivileged process. Non-goals are in [PLAN](PLAN.md#non-goals).

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.rfc-editor.org/info/rfc2119).

- [Isolation](#isolation)
- [Networking](#networking)
- [Resources](#resources)
- [Refused and no-op options](#refused-and-no-op-options)
- [Images and builds](#images-and-builds)
- [Kubernetes](#kubernetes)
- [API surface](#api-surface)

## Isolation

What a container can reach. [SEATBELT](docs/SEATBELT.md#how-fws-uses-it)
shows the profile that enforces it, and
[DESIGN](docs/DESIGN.md#accepted-exceptions) why the system tree and
shells stay readable:

| | Allowed | Denied |
|---|---|---|
| Files | read and write its root and read-write volumes; read the macOS system tree, the shells, the time zone, the CA certificates and the services and protocols databases | write anywhere else; read any other host path: `/Users`, `/private/etc`, `/usr/bin`, `/usr/local`, `/opt`, temp dirs, other stacks |
| Network | listen on its assigned loopback ports; connect to its stack's ports; reach the internet over HTTP(S) or SOCKS5 through its stack's egress proxy | listen on any other port or address; connect to anything else; reach the host through the proxy |
| Processes | exec binaries in its root and volumes, the system shells and `/usr/bin/env`; signal its own processes | exec other host binaries; signal or inspect other sandboxes' processes |
| Mach services | user lookup, notifications, logging, certificate trust evaluation, file-change events; its own, under its IPC prefix | keychain, pasteboard, Launch Services, TCC and everything else |
| IPC | POSIX shared memory and semaphores under its own prefix; System V IPC under keys of its own | other containers' names; all IPC with `--ipc none` |
| Everything else | none | IOKit, preferences, kernel control sockets: Seatbelt denies by default |

- **Not a security boundary against hostile code.** Containers run as the
  engine's user; Seatbelt keeps stacks apart and the host's data out of
  reach, against mistakes rather than attackers
  ([DESIGN](docs/DESIGN.md#what-it-is-not)).
- **`--security-opt seatbelt=gui` grants the user's session** (window
  server, pasteboard, fonts, GPU, audio) for graphical applications. Such
  a container reads the whole host but user data, other software's trees
  and the engine's state.
- **A container's view is presented by the container library, not the
  kernel.** It presents the root at `/`, the user, groups, hostname,
  domain name, `PATH` and `HOME`, so `--user`, `USER`, `exec -u`,
  `--group-add`, `--hostname`, `--domainname` and `-w` behave as in
  Docker. Where that shows:
  - **Paths.** A path names the root's file when the root holds it, or its
    parent; any other path names the host's.
  - **Host trees.** `/System`, `/usr/lib`, `/dev`, `/private/var/db`,
    `/var/db` and `/Library/Apple` are always the host's, as the loader
    and libSystem read them there. An image cannot put files in them:
    `fws-mkimage` refuses such a path, and `npm install -g` in the
    catalog's Node.js images goes to `/usr/local`.
  - **`/proc`** is an empty directory; `readlink /proc/self/ns/mnt` names
    the container's one mount namespace.
  - **Symbolic links** resolve inside the container, as under chroot; a
    link loop fails with `ENOENT`, not `ELOOP`.
  - **Programs that load no library** (signed by Apple, static, or making
    system calls without libSystem) see host paths, pids, ports and
    network. They get `PATH` and `HOME` in the root, where they find the
    container's commands. A program signed with the hardened runtime is
    re-signed ad hoc when a container executes it, so it loads the
    library, except on a read-only mount. Catalog images carry their own
    `/bin/sh` and `/bin/nc`, so `system()`, `popen()` and port checks keep
    the library.
  - **Identity is presented, not enforced.** Every process runs as the
    engine's user. Owners from an image or a `chown` are recorded in an
    extended attribute that `stat` reports; setuid, setgid and sticky bits
    are presented and never take effect. The library reserves the
    `UF_NODUMP` file flag to mark such files.
  - **`#!` interpreters** run from the root when the root holds them, else
    from the host.
- **Chromium-based applications MUST run with `--no-sandbox`.** macOS
  refuses a second Seatbelt profile to a sandboxed process, so Chromium's
  helpers cannot enter their own (`TestSecondSandboxRefused`); the
  container's profile confines them.
- **Processes have host pids, but pid 1.** There is no unprivileged PID
  namespace.
  - Through the library a container lists only its own processes and sees
    its main process as pid 1 (`kill -HUP 1` works).
  - Seatbelt denies signalling or inspecting any other process, and
    reading the process table's listings (`kern.proc.all`, `uid`, `ruid`,
    `tty`); the library asks the container's supervisor instead.
  - A program without the library, such as Apple's `ps`, lists nothing;
    one that knows another process's pid still reads its `kern.proc.pid`
    entry, and a listing of one process group or session stays readable.
- **A stop kills every process the main process started**, daemons in
  their own session included, as macOS holds the main process responsible
  for them.
- **IPC is confined by name.** POSIX shared memory and semaphore names get
  a per-container prefix (`SANDBOX_IPC_PREFIX`); a name past macOS's 31
  bytes becomes the prefix and a hash. System V keys are hashed with the
  prefix, which Seatbelt cannot enforce: a program without the library,
  or one guessing a hashed key, reaches another container's objects.
- **`--shm-size` caps POSIX shared memory by a ledger**: `ftruncate` fails
  with `ENOSPC` past it (64 MiB by default). There is no `/dev/shm` to
  list.
- **Namespace modes are presented:**

  | Option | Effect |
  |---|---|
  | `--uts host` | shows the host's hostname |
  | `--network container:<id>` | shares the other's ports, address, hostname and stack |
  | `--pid host` | lists and signals every process of the engine's user, by host pid |
  | `--pid container:<id>` | shares listings and pid 1, for programs that load the library |
  | `--ipc container:<id>` | shares the other's IPC prefix |
  | `--ipc none` | denies all IPC |
  | `--ipc host` | leaves IPC names unconfined |
  | `--userns` | refused |

## Networking

- **No host network mode**, except inside a privileged container's nested
  engine: every container is confined to its stack's ports
  (`network mode "host" is not supported`).
- **Bridge networks and the default IPAM driver only.** Other drivers,
  IPAM drivers and IPAM options are refused. Of the bridge driver's
  options:

  | Option | Effect |
  |---|---|
  | `com.docker.network.bridge.enable_ip_masquerade=false` | no internet access |
  | `com.docker.network.bridge.enable_icc=false` | members neither reach nor resolve one another over it |
  | `com.docker.network.bridge.host_binding_ipv4` | members' default published address |
  | `com.docker.network.bridge.name` | reported by inspect |
  | `com.docker.network.driver.mtu` | none |
  | `fws.egress.allow` | an egress allow list (below) |
  | any other | refused: `network option … is not supported` |

- **Container addresses are presented, not routed.** Members have
  addresses in `127.88.0.0/16`, or in their network's subnets; the default
  bridge holds `172.17.0.0/16`, where `--ip` is refused, as in Docker.
  Networks can be IPv4, IPv6-only or dual-stack. The kernel never sees
  these addresses:
  - Servers see clients connect from `127.0.0.1`; a UDP server sees an
    IPv6 client at its IPv4-mapped address.
  - A program without the library reaches no member: its connections go
    through the container's router, which the library asks.
  - A container keeps its addresses while it exists. There is no
    link-local IPv6 address, and a user-set MAC address is refused.
  - A network without a subnet reports `127.88.0.0/16`, so a program that
    advertises its first global address (Kubernetes' API server,
    SeaweedFS) finds none: give it a subnet.
- **Interfaces and routes are presented.** `getifaddrs`, the `SIOCGIF*`
  ioctls (IPv4) and the routing sysctl list loopback and `eth0`. The
  routing table (`netstat -rn`) holds the host's loopback routes, each
  IPv4 subnet of the container's networks and a default route through its
  first network's gateway; IPv6 routes are the host's loopback ones alone.
  Binding to `eth0`'s index or joining a multicast group on it fails.
  Programs without the library see the host's.
- **A container's ports are its loopback host ports.** Only exposed or
  published ports have host ports; a listener on any other port, or port
  0, listens on a Unix socket reached through the router. A dual-stack
  listener listens on `127.0.0.1` alone. A loopback-only TCP listener is
  unpublished, as in Docker, but stack members still reach it. Programs
  without the library see the host ports.
- **Network membership is enforced for TCP, presented for UDP.**
  - Over TCP a container connects to its own ports, its router and the
    egress proxy alone; the router carries a connection on only to a
    member it shares a network with.
  - Any other loopback port is refused (`ECONNREFUSED`), as in a network
    namespace where nothing listens there. So no container reaches a host
    service: `--add-host name:host-gateway` (Compose's `extra_hosts`)
    names the host at `127.0.0.1`, as Docker does, but a connection there
    is refused like any other.
  - Datagrams can go to any port of the stack's block, where routers'
    relays lie: a program without the library reaches a member's UDP host
    port, and a host process that later binds a UDP port in the block is
    reachable from that stack.
- **Stacks meet through their routers.** On a shared network, and through
  legacy links, a datagram across stacks goes through a relay port of the
  sender's router; each flow through it closes after 90 seconds idle.
  Without a link, containers on the default bridge reach one another only
  within a stack.
- **Internet access goes through a proxy.** Seatbelt cannot express "any
  host but this machine", so containers reach the internet through their
  stack's egress proxy: HTTP(S) via `HTTP_PROXY`/`HTTPS_PROXY`, any TCP
  via SOCKS5 (`ALL_PROXY`). UDP does not leave the machine.
  `fwsd -egress=false` turns the proxy off.
- **Ingress allow lists** (no Docker equivalent): a container's
  `fws.ingress.allow` label names the addresses and CIDR prefixes its
  published ports take connections and datagrams from; others are refused
  as they arrive. Members of its stack and networks reach it by
  membership, not by this list.
- **Egress allow lists** (no Docker equivalent): a container's
  `fws.egress.allow` label and its networks' option of that name
  (`docker network create --opt fws.egress.allow=...`) name the hosts,
  `*.domains`, addresses and prefixes, each with or without a `:port`, it
  can reach through the egress proxy. A destination is reached only when
  it is on every list that applies. A name is matched as the client asks
  for it, an address or prefix against every address it resolves to.
- **DNS is answered in the container and by its router.**
  - The library resolves `/etc/hosts`, the stack's names and the host's
    resolver, through `getaddrinfo`, its async form,
    `DNSServiceGetAddrInfo` and Network.framework alike.
  - A program that sends DNS itself (`dig`, Go's pure resolver) reaches
    the router. It answers the stack's names and passes other queries to
    the servers of the container's `resolv.conf`: a DNS server a stack
    member runs, over TCP at its port 53, or, given internet access, a
    server outside the machine.
  - Of the options, `ndots`, `timeout` and `attempts` take effect.
  - Refused: a DNS server on loopback, and any DNS setting in a nested
    engine.
- **ICMP reaches the virtual network alone.** `ping` of loopback, the
  container or a member is answered by the library; an outside IPv4 host
  is pinged by the router, given internet access. Raw sockets need root.
- **Published UDP clients are bounded by the stack's block**, one flow
  port each, idle-closed after 90 seconds. SCTP cannot be published.
- **Unix socket paths are capped at 104 bytes**, macOS's `sun_path`, as
  the container sees them; a longer host path binds through the mount or
  root below it. A program given a socket path SHOULD be given its
  container path, as `fws/postgres`, `fws/mysql` and `fws/mariadb` are
  (`/var/run/postgresql`, `/var/run/mysqld`, `/run/mysqld`): a host path
  under a stack's root often runs past the limit.

## Resources

The container's supervisor, `fws-shim`, enforces limits every 100 ms,
with the spawn helper and the kernel's per-process limits, not a cgroup
([DESIGN](docs/DESIGN.md#supervising-a-container)).
[Refused and no-op options](#refused-and-no-op-options) lists the
resource options fws refuses.

- **`--memory`** caps each process's footprint in the kernel at once
  (jetsam's fatal limit) and their sum in the shim; past either, the
  process, or the largest, is killed and the container reports
  `OOMKilled`. An allocation never fails first. A process forked without
  an exec is held by the sum alone. A running container's limit can be
  lowered, not raised: the kernel lets no process raise its own.
- **`--cpus` and `--cpu-quota`** stop processes with `SIGSTOP` over quota,
  so a parent sees its children stop and continue. `--cpu-shares` sets
  the nice value, which only root lowers.
- **`--cpuset-cpus` holds a container to as many CPUs' time**, as macOS
  lets no process choose its CPUs.
  - fws numbers the performance cores first, then the efficiency cores
    (`sysctl hw.perflevel0.logicalcpu`, `hw.perflevel1.logicalcpu`).
  - A set of efficiency cores alone runs the container under the
    background QoS clamp, which macOS schedules on them, at background's
    priority and disk tier. Which cores within a level a process runs on
    is the kernel's choice.
  - `--cpuset-mems` takes `0` alone, the Mac's one memory node.
  - A running container's cpuset cannot change.
- **`--pids-limit`** counts processes, not threads: `fork` and
  `posix_spawn` fail with `EAGAIN` at the limit, and a process past it by
  a race or `vfork` is killed.
- **`--blkio-weight`** picks a disk I/O tier; an update reaches processes
  started after it.
- **`--ulimit`** sets `nofile`, `fsize`, `cpu`, `core` and `stack`, and
  `memlock` only unlimited; macOS counts `nproc` per user and enforces no
  other.
- **The engine guards the machine.** Under critical memory pressure or
  under 2 GiB free disk it pauses the heaviest container, one every two
  seconds, until the pressure passes (`fwsd -machine-guard=false`).
- **`--memory-reservation` is held by pausing, not reclaiming.** Under
  critical memory pressure the guard pauses the container furthest over
  its reservation first, and one within its reservation only once no
  container is over its own; a paused container's memory pages out as it
  sits. Linux instead reclaims a cgroup's pages down to its reservation
  while its processes run. Where no guard runs, with
  `fwsd -machine-guard=false` or in a nested engine, a reservation is
  refused.
  Containers share the user's process limit, held an eighth below
  `kern.maxprocperuid`, and run under a QoS clamp (`fwsd -qos-clamp`,
  `utility` by default).
- **`--privileged` gives a container an engine of its own, nothing
  more**, for Docker in Docker (`fws/dind`) and kind nodes: no devices,
  capabilities or mounts. Linux `docker:dind`, `kindest/node` and Podman
  need a VM.
- **`docker pause` uses `SIGSTOP`**: connections to a paused container
  are accepted and wait.
- **Live restore needs `fwsd -live-restore`**; otherwise the engine stops
  its containers when it stops.
- **`docker stats` misses disk I/O a process does after the shim last
  sampled it**: the shim reads each process's counts when stats polls,
  each second, or every 100 ms with a limit set. Network I/O is the
  per-socket payload count on `eth0`, without headers.
- **Bandwidth is set by labels** (no Docker flag):
  `kubernetes.io/egress-bandwidth` and `kubernetes.io/ingress-bandwidth`,
  or a pod's annotations of those names, in bits a second, as the
  Kubernetes bandwidth plugin takes them.
  - Held: the TCP streams the container's router and its stack's egress
    proxy carry, so every connection it makes to a member or the
    internet, both ways, and connections to its ports that have no host
    port.
  - Not held: a connection to one of its host ports, and UDP.
- **`--storage-opt size` puts the root on a disk image of its own**, a
  sparse APFS image the engine attaches at the root, so writes past it
  fail with `ENOSPC`.
  - The image is copied into it, not cloned, so such a container is
    slower to create.
  - The image's files are counted in whole APFS blocks, and a few
    megabytes of the volume's own are room beyond the quota.
  - Volumes and tmpfs mounts stay outside it.
- **tmpfs mounts are directories**, emptied at each start, not
  memory-backed: `rw`, `ro`, `noexec`, `mode`, `uid` and `gid` hold, on
  tmpfs volumes too.
  - **A `size` puts the mount on a disk image of its own**, a sparse APFS
    image made new and attached at each start (for a tmpfs volume, as a
    container first mounts it; for BuildKit's `RUN --mount=type=tmpfs`, for
    the step), so writes past the size fail with
    `ENOSPC`. The image is made so that its volume takes the size in
    files, to within a megabyte, beside APFS's own room, which the engine
    measures for each size by what preallocation gives a file.
  - **One large write can fail short of the size.** APFS sets aside more
    than a write's own bytes for it, so a single `write` that would take
    most of what the volume has left fails with `ENOSPC` and writes
    nothing: one write to an empty sized volume fits up to about 85% of
    it, 3.8 MiB of a 4 MiB tmpfs and 55 MiB of a 64 MiB one. Writes of a
    megabyte or so, as `cp`, `dd bs=1M` and most programs make, fill the
    volume to its size.
    Sizes take Linux's forms: bytes, `k`, `m`, `g`, or a percentage of the
    Mac's memory.
  - `nr_inodes` is refused: APFS has no inode count to hold.
- **Local volumes bind host directories only** (`type=none,o=bind`) or are
  tmpfs; other filesystem types need root. A read-only bind source the
  host cannot create, such as `/lib/modules`, mounts empty.

## Refused and no-op options

The engine refuses what it cannot enforce, with an error that names the
option and the reason, mostly HTTP 501 `… is not supported: <reason>`.
Refused network options are under [Networking](#networking).

| Refused | Why |
|---|---|
| `--userns`, `--runtime` other than `runc` | need root or a VM |
| `--log-driver` other than `json-file`, `local` | need root or a VM |
| `--sysctl`, but the no-ops below | need root or a VM |
| `--device`, `--gpus`, `--device-cgroup-rule` | need root |
| `--cgroup-parent` | macOS has no cgroups |
| `--oom-score-adj`, `--oom-kill-disable` | macOS ends processes by its own measure |
| `--memory-swappiness` | macOS swaps by its own measure |
| `--memory-swap` other than the limit or -1 | the limit already counts swapped-out memory |
| `--cpu-rt-period`, `--cpu-rt-runtime` | real-time budgets are a cgroup's |
| `--device-read-bps` and the other per-device I/O limits | macOS sets disk I/O policy per process |
| `--ulimit` `nproc`, `data`, `as`, `rss`, `locks`, `sigpending`, `msgqueue`, `nice`, `rtprio`, `rttime`; `memlock` but unlimited | macOS has no such limit, or does not enforce it |
| `--cap-add` beyond Docker's default set, but `IPC_LOCK` | needs root |
| `--security-opt` `seccomp`, `apparmor` or `label`, but the no-ops below | Seatbelt confines containers |
| `--storage-opt` other than `size` | the root's size alone is supported |
| volume drivers other than `local`; local volume types other than a bind | mounting a filesystem needs root |
| mount types other than bind, volume, image and tmpfs | |
| tmpfs `nr_inodes`, `nr_blocks` | APFS has no inode count; `size` holds |
| Windows-only options (`--cpu-count`, `--cpu-percent`, `--io-maxiops`, `--io-maxbandwidth`, `--isolation`) | |
| publishing SCTP | only TCP and UDP ports can be published |
| `--mac-address` | a container has no interface of its own |

These are accepted and change nothing, as each asks for no more
confinement than a container has:

| Accepted | Why it holds already |
|---|---|
| `--cap-drop`, `--cap-add IPC_LOCK` | the engine's user holds no capability to drop; every process can lock memory |
| `--security-opt no-new-privileges`, `seccomp=unconfined`, `apparmor=unconfined`, `label=disable` | no program outside the root but the shells can run; Linux confinement is never applied |
| `--cgroupns` | macOS has no cgroups |
| `--sysctl net.ipv6.conf.{all,default}.disable_ipv6=0`; in a privileged container IPv4 and IPv6 forwarding | IPv6 and forwarding are on |
| bind propagation options | propagation is always `rslave` |

## Images and builds

- **macOS-native images only.** Nothing on macOS runs Linux ELF binaries
  without a VM, so stock Docker Hub images do not run.
- **Images MUST follow the container contract.** A service finds its
  root and ports at their container paths and port numbers through the
  container library, or reads them from the `SANDBOX_*` variables
  ([IMAGE-AUTHORING](docs/IMAGE-AUTHORING.md#the-container-contract)).
  Software the library cannot load into MUST have an entrypoint that
  configures it from the variables.
- **Only the engine's platform.** A `--platform` or `FROM --platform` other
  than the engine's `darwin/<arch>` is refused. A multi-platform index
  stores its `darwin/<arch>` image alone; a BuildKit build's attestations
  stay out of the store, as dockerd's classic store leaves them out.
- **Disk figures are estimates.** A root is a clone sharing blocks with its
  cached layers, so `docker system df`, image sizes and prune totals count
  more than the disk gives up. A layer with a hard link into a lower layer
  is unpacked for each image that holds it.
- **`docker diff`, `commit` and `ps -s` compare files by size and
  whole-second modification time**, reading only those changed since the
  root was cloned.
- **Catalog images are built by Nix**, mostly from source; MongoDB,
  Vault, ClickHouse, Bun, Rust and Playwright's browsers are the vendors'
  own macOS builds. Where Linux parts are missing, an image differs from
  upstream's; each image's [IMAGES](docs/IMAGES.md#image-reference)
  section says how. Notably:
  - `fws/base` has no package manager;
  - `fws/busybox` holds separate programs rather than BusyBox's applets;
  - `fws/playwright` has no WebKit;
  - `fws/kafka` has no Confluent components;
  - `fws/neo4j` is the Community Edition;
  - Kubernetes has no kube-proxy or CoreDNS image.
- **BuildKit builds on one darwin worker.** Multi-platform builds are
  refused. `# syntax=docker/dockerfile:<version>` uses the vendored
  built-in frontend; other `# syntax=` frontends ship as Linux images and
  do not run. An SSH mount's socket belongs to the engine's user whatever
  `uid` it names.
- **Build steps run darwin programs.** Every Dockerfile instruction
  builds, but a `RUN` step runs what the darwin image holds, so one that
  runs a Linux package manager (`apt-get`, `apk`, `yum`) fails. Steps run
  under Seatbelt, with internet through a build-only egress proxy (none
  with `--network none`).
- **The classic builder** (`DOCKER_BUILDKIT=0`) refuses heredocs,
  `RUN --mount`, `--network` and `--security`, and any option it does not
  implement or that is given twice, as dockerd's does.
- **Dev container features install darwin programs.**
  - The containers.dev collection's features (`common-utils`,
    `docker-outside-of-docker`, `docker-in-docker`, `node`, `python` and
    the rest) install Linux packages or binaries and fail; a feature whose
    `install.sh` fetches or builds darwin programs works.
  - Docker outside of Docker is the engine's socket in `mounts` with a
    darwin Docker CLI copied from `fws/dind`.
  - VS Code's server in a dev container is its macOS build, so an
    extension published for Linux alone does not run there.
  - The Dev Containers CLI applies `updateRemoteUserUID` on Linux hosts
    alone; here every process runs as the engine's user, who owns the
    workspace on the host.

## Kubernetes

- **No kube-proxy or CoreDNS.** `fws-kube-proxy` serves Services and the
  library resolves cluster names.
- **A pod's limits hold; its requests set no priority.** The kubelet sends
  a container's memory and CPU limits, the pod's where it sets none, and
  the engine holds them as `--memory` and `--cpus`. Requests only place
  pods, as a nice value would weigh a pod against every process on the
  Mac. `securityContext.runAsUser` takes no effect.
- **The CRI refuses checkpoints**; `UpdatePodSandboxResources` changes
  nothing, as containerd's does not. Pod and container metrics count CPU
  time in hundredths of a second, as `ps` reports it. A pod's DNS servers
  go unused; its search domains and options apply.
- **Pod networks hold the node's pod CIDR**, IPv4, IPv6 or both; other
  nodes' pods reach a pod through the routers. A changed CIDR applies once
  the node's pods are gone.
- **Services carry TCP and UDP**: cluster, external and load balancer IPs,
  node ports, `ExternalName` and `sessionAffinity: ClientIP` (loopback
  clients count as one). SCTP is not served. Changes arrive within
  `fws-kube-proxy`'s poll, a second by default (`-interval`).
- **kind runs on `fws/kind-node` only**, without systemd or containerd:
  `ctr` supports `images import`, `tag` and `ls`, and `journalctl` reads
  the node's logs. Of `containerdConfigPatches`, registry mirrors and a
  hosts directory apply; a node whose configuration sets anything else is
  not ready and names what it does not apply.
- **`fws/k3s` is kubeadm's cluster under k3s's names**
  ([IMAGES](docs/IMAGES.md#fwsk3s)).
  - It runs one server: `k3s agent`, joining servers, Traefik, ServiceLB,
    the metrics server, the Helm controller, the embedded registry and
    etcd snapshots are absent.
  - `k3s server` takes the flags whose effect it can give and refuses any
    other with an error.
  - Its default storage class, `local-path`, is the controller manager's
    host-path provisioner.
  - Its node MUST have an address outside loopback: the default bridge or
    a network with a subnet.

## API surface

- **Testcontainers needs a few settings**: the libraries' reapers run as
  the catalog's `fws/ryuk` under the names each pins, Testcontainers for
  Java sees a blank `OSType` in `/info`, and its startup checks, which run
  `alpine`, are turned off ([USAGE](docs/USAGE.md#testcontainers)).
- **A Podman pod shares its network, IPC and PID namespaces** through an
  infra container running `fws/pause`.
- **`podman kube play`** runs Pods, and Deployments of one replica, with
  their ConfigMaps' values, claims' volumes and init containers;
  `kube generate` writes a pod or container back and `kube down` removes
  what a file made. Checkpoints and quadlets are not served.
- **Not served:** swarm, services, nodes, secrets, configs and plugins.
  The engine serves what Docker Compose, the Docker CLI and Testcontainers
  use ([DESIGN](docs/DESIGN.md#docker-engine-api-surface)).
