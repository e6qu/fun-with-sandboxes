# Architecture

The map of fws: its processes and packages, what each owns, where its
state lives, and how a request travels through them.
[DESIGN](DESIGN.md) explains how each mechanism works, [SEATBELT](SEATBELT.md)
the sandbox profile, and [LIMITATIONS](../LIMITATIONS.md) where the result
differs from Docker.

- [Overview](#overview)
- [Components](#components), [packages](#packages), [state on disk](#state-on-disk)
- [Flows](#flows): [create and start](#container-create-and-start),
  [exec](#exec), [a connection between members](#a-tcp-connection-between-stack-members),
  [egress](#egress-to-the-internet), [pull and load](#image-pull-load-and-unpack),
  [docker build](#docker-build-through-buildkit),
  [a nested engine](#a-privileged-containers-nested-engine),
  [Kubernetes](#kubernetes-through-the-cri)
- [Security boundaries](#security-boundaries)
- [Failure handling and restart](#failure-handling-and-restart)

## Overview

fws runs on one Mac as the invoking user, with no virtual machine and no
privileged helper. One daemon, `fwsd`, serves the Docker Engine API,
Podman's libpod API and Kubernetes' CRI on one Unix socket. Each running
container is a tree of ordinary host processes: a supervisor (`fws-shim`)
starts the main process through a C spawn helper, which applies the
container's Seatbelt profile and loads the container library, `fwsroot`.
The kernel enforces the profile; the library presents the container's
root at `/`, its users, its network and its processes. Each Compose
project, a *stack*, holds a block of host ports and a directory tree of
its own.

```mermaid
flowchart LR
  subgraph CLIENTS["clients"]
    DOCKER["docker, compose, buildx, Testcontainers"]
    PODMAN["podman, podman-compose"]
    KUBE["crictl, kubelet"]
  end
  subgraph FWSD["fwsd process"]
    API["API server: Docker, libpod, CRI"]
    ENG["engine"]
    BK["BuildKit"]
    IMG["image store"]
    NEST["nested engines"]
  end
  subgraph CTR["each running container"]
    SHIM["fws-shim supervisor: limits, logs, router, port proxies"]
    ANCH["exec anchor"]
    PROC["container processes: Seatbelt profile, fwsroot library"]
  end
  EGR["egress proxy, one per stack"]
  STATE[("~/.fws")]
  NET(("internet"))
  HOST["host clients of published ports"]
  DOCKER -->|"HTTP on docker.sock"| API
  PODMAN -->|"HTTP on docker.sock"| API
  KUBE -->|"gRPC over HTTP/2 on docker.sock"| API
  API --> ENG
  API -->|"/grpc and /session"| BK
  BK -->|"FROM, exported images"| IMG
  ENG -->|"pull, load, clone roots"| IMG
  ENG -->|"shim.json, then requests on its socket"| SHIM
  ENG -->|"exec and health checks"| ANCH
  ENG -->|"starts"| EGR
  ENG --- STATE
  IMG --- STATE
  SHIM -->|"spawn helper: limits, sandbox_apply, exec"| PROC
  ANCH -->|"starts in the same sandbox"| PROC
  PROC -->|"connections to members, through its router"| SHIM
  PROC -->|"HTTP or SOCKS5"| EGR
  EGR --> NET
  HOST -->|"published ports"| SHIM
  PROC -->|"FWS_ENGINE, when privileged"| NEST
  NEST -->|"its containers' supervisors"| SHIM
```

| Process | Binary | How many | Started by | Outlives `fwsd` |
|---|---|---|---|---|
| Engine, API server, BuildKit, CRI, nested engines | `fwsd` | one | the user | — |
| Supervisor, with the container's router and port proxies | `fws-shim`, role `shim` | one per running container | the engine | yes |
| Exec anchor | `fws-shim`, role `anchor` | one per running container | the spawn helper, inside the sandbox | yes |
| Spawn helper | `lib/` helper built from `spawn.c` | one per process start, then it becomes the process | the supervisor | — |
| Egress proxy | `fws-shim`, role `egress` | one per stack with internet access, one for BuildKit, one per classic build | the engine | yes |
| Container processes | the image's programs, with `fwsroot` loaded | any | the spawn helper, the anchor, or each other | yes |
| `docker-init`; memory-limited exec | `fws-shim` linked at `/sbin/docker-init`; role `memexec` | as needed | the container | — |

`fwsd` holds only in-memory state and open sockets, so an engine started
with `-live-restore` can stop and come back without stopping a container
([failure handling](#failure-handling-and-restart)).

## Components

### fwsd

`cmd/fwsd/main.go`. Refuses to run as root or beside another engine on the
same socket, registers `fws-shim` from its own directory as the binary for
helper roles (`roles.Use`), opens the engine (`engine.Open`), starts
BuildKit, and serves the API. The socket is bound in a private directory,
made `0600` and only then renamed into place (`listenPrivate`); one HTTP
server speaks HTTP/1.1 and unencrypted HTTP/2 on it. In the background it
compiles the container library and spawn helper with clang into `lib/`.
On `SIGINT` or `SIGTERM` it closes the engine, which stops every container
unless `-live-restore` is set. It also gives the engine `serveNested`,
which serves a nested engine's API, with a BuildKit of its own, on a
socket. Its flags are in [USAGE](USAGE.md).

### The API server

`internal/api` (`server.go`, `images.go`, `archive.go`, `stream.go`,
`diskusage.go`, `libpod*.go`). One `api.Server` is the socket's handler:

- HTTP/2 with a gRPC content type goes to the CRI (`cri.Serves`).
- `POST /grpc` and `POST /session` go to BuildKit.
- Everything else is Docker's API, with or without a `/v1.xx` prefix, or
  Podman's under `/libpod`; pods live in `pods.json`.

Handlers decode `github.com/moby/moby/api` types, call the engine and
encode its answers; attach, exec, logs, events and builds hijack or stream
the connection. Errors carry the engine's kind (`engine.KindOf`) to
Docker's status codes. The endpoints are in
[DESIGN](DESIGN.md#docker-engine-api-surface).

### The engine

`internal/engine`. `engine.Engine` (`engine.go`) is containers, volumes,
networks, execs, services, events, health checks, the classic builder and
the machine guards:

| File | Holds |
|---|---|
| `engine.go` | `Open`, `Close`, the engine's maps and locks |
| `container.go` | create, start, stop, remove, `watch`, the restart policy, the shim's sockets |
| `exec.go`, `health.go` | execs and health checks, through the anchor |
| `networks.go`, `members.go`, `links.go`, `hosts.go` | networks, member addresses, the stack's network file, `/etc/hosts` |
| `egress.go` | each stack's egress proxy |
| `publish.go` | the published-port plan the shim binds |
| `nested.go`, `peers.go`, `services.go`, `nodeudp.go` | nested engines, cross-node pods, virtual services |
| `security.go`, `resources.go`, `cpuset.go`, `quota*.go`, `iopolicy.go` | profile grants and limits, refused options |
| `guard*.go` | the machine guards |
| `build.go`, `buildcache.go` | the classic builder |
| `imageops.go`, `registry.go`, `remote.go` | pulls, pushes, commits, `docker login`, remote build contexts |

It takes port blocks and stack directories from `internal/alloc`, writes
each stack's network file through `internal/members`, renders profiles
with `internal/seatbelt`, and launches supervisors with `internal/shim`.

**Locking.** `Engine.mu` (a `timedMutex`, which logs long waits and holds
under `-debug`) guards the maps of containers, volumes, networks and
execs. Each `Container` has a `mu` for its record and run, and `nameMu` for
its name alone, so publishing an event waits on neither. `egressMu`,
`nestedMu` and `pidnsMu` order egress proxies, nested engines and PID
namespace files; `buildMu` is held shared by classic builds and
exclusively by a prune of their cache. Cloning and deleting roots run
outside every lock, in `staging/` and `trash/`; only the `rename` into or
out of place runs under it. The outer engine takes no nested engine's lock
while holding its own.

### The image store

`internal/image`. `image.Store` (`store.go`) keeps every image in an OCI
image layout with an index of records, a cache of unpacked layers, and a
root per image ([state on disk](#state-on-disk)).

- **In:** registry pulls (`Pull`), `docker load` and `-image-archives`
  (`Load`, `archives.go`), committed and built images with a root already
  made (`Add`).
- **Out:** roots that containers and the classic builder clone (`Clone`,
  `clone_darwin.go`), images for push and save (`V1Image`, `push.go`),
  cached layers BuildKit's snapshots clone (`CloneCachedLayer`).
- **Layers:** `layer.go` extracts a tar stream safely (`ApplyLayer`,
  `ExtractLayer`, `Extract`); `merge.go` lays a cached layer over a root
  (`MergeLayer`); `changes.go` and `tar.go` diff a root against its `init`
  clone and write layers back.

**Locking.** `Store.mu` guards the index. `Store.blobs` is held shared
while an image's blobs are written and exclusively while unreferenced
blobs are collected. A layer unpacks into a temporary directory and takes
its name by `rename`, so two loads of one layer race only for the name.
Each `-image-archives` archive loads once (`sync.Once`). The rules are in
[DESIGN](DESIGN.md#image-and-root-filesystem); the path is the [pull and
load flow](#image-pull-load-and-unpack).

### Builders

- **BuildKit** (`internal/buildkit`), embedded in `fwsd`, serves
  `POST /grpc` and `POST /session` for buildx, `docker build` and
  `docker compose build`. Its darwin worker (`service.go`) is an APFS
  clone snapshotter (`snapshotter.go`), an applier that clones the image
  store's cached layers (`diff.go`), an executor that starts each step
  through the runtime (`executor.go`), the engine's images (`images.go`)
  and the `moby` exporter (`exporter.go`). The BuildKit packages are
  vendored, patched, in `third_party/buildkit`
  ([DESIGN](DESIGN.md#buildkit)).
- **The classic builder** (`internal/engine/build.go`,
  `internal/dockerfile`) serves `POST /build` for `DOCKER_BUILDKIT=0`
  ([DESIGN](DESIGN.md#the-classic-builder)).

Both run steps with internet access through the egress proxy of a stack
the build owns: `buildkit`, or `build-<dir>` per classic build.

### The CRI

`internal/cri` serves CRI's runtime and image services over the engine,
as cri-dockerd serves them over Docker's. It keeps each CRI object's
identity in `fws.cri.*` labels on the engine's containers, copies output
to the kubelet's log files (`logs.go`), and serves exec, attach and
port-forward streams on a loopback port (`streaming.go`).
`internal/containerd` reads a kind node's containerd configuration for
registry mirrors; `cmd/fws-kube-proxy` keeps the engine's virtual services
(`internal/engine/services.go`) in step with the cluster's Services
([DESIGN](DESIGN.md#kubernetes)).

### Nested engines

`internal/engine/nested.go`, `peers.go`. A privileged container gets an
`engine.Engine` of its own inside `fwsd`, as a `docker:dind` container runs
`dockerd`. Its state is the container's `engine/`, its run directory
`run/<id12>/`, its ports four of the outer engine's blocks cut into
smaller stacks, and its API, served by `fwsd` on `run/<id12>.engine`, is
what `FWS_ENGINE` names in the container. `engine.Nested` is everything it
borrows from the outer engine. Its containers are host processes under
supervisors of their own, not the privileged container's children
([DESIGN](DESIGN.md#nested-engines)).

### The supervisor

`internal/shim` (`server_darwin.go`, `enforce_darwin.go`, `protocol.go`,
`client.go`). The engine writes a `shim.Config` to the container's
`shim.json` and starts the supervisor in a session of its own
(`shim.Launch`); it reports ready, with its pid and the ports it bound, on
a descriptor. For the container's run it owns:

- the main process, started through the runtime, and its exit status
  (`exit.json`);
- its output and pty, logged to `log.jsonl` (`internal/logfile`);
- the container's [router](#the-router) and [port proxies](#port-proxies);
- the memory, CPU and pids limits (`internal/procs`), and the process
  table of a shared PID namespace (`internal/pidns`);
- network counters (`internal/netstat`).

The engine talks to it on `run/<id12>.sock`, one JSON `shim.Request` per
connection: `wait`, `state`, `signal`, `resize`, `pause`, `unpause`,
`update`, `track`, `stdin`, `logs`. How it tracks processes and enforces
limits is in [DESIGN](DESIGN.md#supervising-a-container).

### The runtime and the spawn helper

`internal/runtime` (`start_darwin.go`, `compiled_darwin.go`,
`anchor_darwin.go`, `memexec_darwin.go`, `init.go`) and
`internal/pathmap/src/spawn.c`. `runtime.Start` takes a `runtime.Spec`
(root, argv, environment, profile, limits, library, streams) and starts
the process one of two ways:

- **Through the spawn helper**, for a main process and every build step:
  it writes `profile.sb`, finds or compiles `profile.bin`, and
  `posix_spawn`s the helper, which applies the limits and the profile,
  starts the exec anchor, and becomes the program.
- **Through the exec anchor**, for `docker exec` and health checks: it
  passes the request and three stream descriptors over the anchor's
  socket; the anchor, already in the sandbox, starts the program.

`init.go` is `docker-init`; `memexec_darwin.go` starts a Go program's
children under the memory limit. The detail is in
[DESIGN](DESIGN.md#starting-a-process).

### Seatbelt profiles

`internal/seatbelt/profile.go` renders a profile from the `seatbelt.Spec`
the engine builds (`Engine.profile` in `container.go`, with the grants
`security.go` decides); `internal/libsystem` compiles it
(`sandbox_compile_string`). The kernel enforces it from the spawn helper
on, for the process and every descendant. [SEATBELT](SEATBELT.md)
describes each section.

### The container library

`internal/pathmap/src/fwsroot.c`, built by `internal/pathmap` into `lib/`
and loaded into every container process. It interposes libSystem's path,
identity, user database, hostname, socket, DNS and process calls, reading
its configuration from `SANDBOX_*` and `FWS_*` variables it hides from the
program. It talks to the container's router, the supervisor's `.pids` and
`.procs` sockets, and the stack's network file, and to nothing else of the
engine. It presents; Seatbelt enforces
([DESIGN](DESIGN.md#the-container-library),
[networking](DESIGN.md#networking-without-root-or-a-network-stack)).

### The router

`internal/router`, inside each supervisor, on a port of the stack's block:
with the container's own ports and its egress proxy, the only loopback
port its profile lets it connect to. It carries connections and UDP flows
to the container's ports without host ports and to other members, answers
DNS, and sends ICMP echoes for containers with internet access. It checks
network membership against the stack's network file (`members.Sees`), so
membership is enforced outside the sandbox, and holds the container's
bandwidth limits (`internal/bandwidth`). Its protocol is in
[DESIGN](DESIGN.md#networking-without-root-or-a-network-stack).

### The egress proxy

`internal/egress`, an `fws-shim` process (role `egress`) per stack with
internet access, on a port of the stack's block, started by
`Engine.ensureEgress`. It serves HTTP proxying and SOCKS5 on one port,
checks each client's credentials against the stack's key
(`run/egress-<stack>.key`), and applies the allow lists and rates the
engine writes beside the network file. The engine records it in
`run/egress-<stack>.json` (log: `run/egress-<stack>.log`), so the next
engine reuses a proxy still serving the same port, network file and key.
The rules are in [DESIGN](DESIGN.md#networking-without-root-or-a-network-stack).

### Port proxies

`internal/portproxy`, inside the supervisor, outside the sandbox. For each
`ports:` entry it binds the host listener, TCP or UDP, and forwards to the
container's host port or to the Unix socket in its port directory; it
applies the `fws.ingress.allow` label.

### The catalog

The darwin images come from the catalog, built outside the engine:

- `images/<name>/`: each image's spec (`image.json`) and, for most, a Go
  entry program (`entry/`); `images/catalog/*.nix` and `images/servers.nix`
  build packages nixpkgs lacks or builds differently.
- `scripts/build-images.sh` builds the Nix closures and runs
  `cmd/fws-mkimage`, which relocates each closure to load by relative
  paths and writes an OCI image archive with a layer per store path.
- `internal/catalog` lists the images and tags for `fws catalog`;
  `scripts/publish-images.sh` pushes them to `ghcr.io/e6qu/fws-*`.

The engine loads the archives with `docker load`, `fwsd -image-archives`
or a pull, and never substitutes one image name for another.
[IMAGE-AUTHORING](IMAGE-AUTHORING.md#how-a-catalog-image-is-built) has the
build and [IMAGES](IMAGES.md) the images.

### Packages

The engine is Go, cross-compiled with `CGO_ENABLED=0`; the C that runs in
every process start (`fwsroot.c`, `spawn.c`) is compiled by `fwsd` with
clang on the Mac. API types come from `github.com/moby/moby/api`, so the
JSON is what Docker clients decode; image handling from
`go-containerregistry`.

```
cmd/fws/              # the command line: fws catalog lists the image catalog
cmd/fwsd/             # the daemon: Docker Engine, libpod and CRI APIs on a Unix socket
cmd/fws-shim/         # the helper binary: supervisors, exec anchors, egress proxies,
                      #   docker-init, memory-limited exec
cmd/fws-mkimage/      # Nix closure -> darwin image archive
cmd/fws-kube-proxy/   # kube-proxy for a node whose runtime is the engine
internal/alloc/       # per-stack port blocks and directories
internal/api/         # the Docker Engine API and Podman's libpod
internal/bandwidth/   # token buckets for the bandwidth labels, in routers and egress proxies
internal/buildkit/    # embedded BuildKit with a darwin worker
internal/catalog/     # the image catalog: names, tags, kinds, where each is published
internal/containerd/  # a kind node's containerd configuration: registry mirrors and hosts
internal/cri/         # the Kubernetes Container Runtime Interface
internal/diskimage/   # sparse APFS disk images: a root's quota, a tmpfs's size
internal/dockerfile/  # Dockerfile parsing and variable expansion
internal/egress/      # the per-stack HTTP and SOCKS5 proxy to the internet
internal/engine/      # containers, volumes, networks, services, exec, health, events, guards
internal/execpath/    # finding a container's executables, as execve and a shell do
internal/identity/    # users and groups from the container's /etc/passwd and /etc/group
internal/image/       # image store, layer extraction, clonefile roots
internal/libsystem/   # libSystem calls syscall lacks: posix_spawn attributes, I/O policy,
                      #   sandbox_compile_string
internal/logfile/     # json-file logs
internal/members/     # a stack's network file: member addresses and names
internal/netstat/     # per-socket network counters for docker stats
internal/pathmap/     # fwsroot, the container library, the spawn helper, and their build
internal/pidns/       # PID namespaces containers share, through their shims
internal/portproxy/   # published host ports, TCP and UDP
internal/procs/       # the host process table: the shim's member tracking, top and stats
internal/roles/       # the helper processes the engine's binary runs
internal/rootfs/      # chroot-style path resolution inside a root
internal/router/      # traffic to container ports without host ports, relays, DNS, ICMP echo
internal/runtime/     # starting container processes through the spawn helper; the
                      #   compiled-profile cache; the exec anchor; docker-init
internal/sandboxenv/  # the container side of the SANDBOX_* contract
internal/seatbelt/    # Seatbelt profile rendering
internal/shim/        # a container's supervisor: limits, output, live restore
third_party/buildkit/ # the BuildKit packages it uses, patched (scripts/sync-buildkit.sh)
images/               # entry programs and specs of the darwin catalog
tests/e2e/            # end-to-end suite with the stock clients (its own module)
```

### State on disk

Everything lives under `-root`, `~/.fws` by default, resolved through
symlinks at start-up because Seatbelt matches resolved paths.

```
~/.fws/
  docker.sock                      # the Docker Engine, libpod and CRI APIs
  alloc.json                       # per-stack port blocks and assignments
  networks.json  volumes.json  pods.json
  lib/                             # fwsroot and the spawn helper, built by clang
  run/
    <id12>.sock  .anchor           # the supervisor's and the exec anchor's sockets
    <id12>.pids  .procs            # the library's pids count and PID namespace
    <id12>.p/                      # the port directory: Unix sockets, relay-key
    <id12>.engine  <id12>/         # a nested engine's socket and run directory
    egress-<stack>.json .key .log  # each egress proxy's record, key and log
  images/
    images.json                    # image records: tags, config, manifest
    oci/                           # an OCI image layout: oci-layout, index.json,
                                   #   blobs/sha256/
    layers/<diffid>/  <diffid>.json  # each layer, unpacked once, and its record
    roots/<config-digest>/         # each image's root, its layers laid over
    builds/  load-*/  trash/       # working directories; what is being deleted
  stacks/<stack>/
    network  network.allow  network.rates  # the stack's network file (FWS_NETWORK)
    c/<id12>/
      r/                           # the container root: an APFS clone
      init/                        # the root as create left it, for diff
      config.json  exit.json  log.jsonl  # the record, the exit, the output
      shim.json  shim.log          # the supervisor's configuration and log
      profile.sb  profile.bin      # the profile's text and its bytecode
      pids.max  memory.max  iopolicy  # limits the container's processes read
      pidns  shm                   # a shared PID namespace's file; the shm ledger
      born                         # when create finished cloning (its mtime)
      root.sparseimage             # the root's disk image (--storage-opt size)
      engine/                      # a privileged container's nested engine
  volumes/<name>/_data/            # named and anonymous volumes
  staging/  trash/                 # container roots being cloned or deleted
  buildcache/                      # the classic builder's step cache
  buildkit/                        # BuildKit's content store, snapshots, metadata
```

| Path | Written by | Read by |
|---|---|---|
| `alloc.json`, `networks.json`, `volumes.json`, `pods.json` | the engine; `pods.json` the API server | the engine at start-up |
| `lib/` | the engine, with clang | the spawn helper, every container process |
| `run/` | the engine, supervisors, anchors, egress proxies | the engine; the library its own sockets only |
| `images/` | the image store | the image store, BuildKit's applier |
| `stacks/<stack>/network*` | the engine | the library, routers, egress proxies |
| `stacks/<stack>/c/<id12>/` | the engine, the supervisor | the engine; the container its root and limit files |
| `volumes/` | the engine, containers | containers that mount them |
| `staging/`, `trash/` | the engine | nobody; emptied at start-up |

A container's profile lets it reach its own root, volumes, port directory,
limit files, network file and its supervisor's sockets, and nothing else
of the state.

## Flows

### Container create and start

`Engine.Create` and `Container.start` in `internal/engine/container.go`,
`shim.Launch` and `server_darwin.go` in `internal/shim`, `runtime.Start` in
`internal/runtime/start_darwin.go`, and `internal/pathmap/src/spawn.c`.

```mermaid
sequenceDiagram
  participant C as client
  participant E as engine
  participant I as image store
  participant S as fws-shim
  participant H as spawn helper
  participant A as exec anchor
  participant M as main process
  C->>E: POST /containers/create
  E->>I: resolve the image, loading its archive on first use
  E->>I: clone its root twice into staging/: r and init
  E->>E: under the lock: stack, ports, member address, rename into c/ID12
  E->>E: mounts as symlinks, /etc/hosts, resolv.conf, config.json
  E-->>C: 201 Created
  C->>E: POST /containers/ID/start
  E->>E: profile spec, limit files, /etc/hosts, egress proxy, environment
  E->>E: privileged: open the nested engine
  E-)E: compile profile.bin in the background
  E->>S: start in a session of its own, with shim.json
  S->>S: listen on its sockets, bind published ports, start the router
  S->>H: posix_spawn, once profile.sb is written and profile.bin compiled
  H->>H: nice, I/O tier, rlimits, fork ceiling, sandbox_apply
  H->>A: start through a child that exits at once
  H->>M: become it: posix_spawn SETEXEC, QoS clamp, DYLD_INSERT_LIBRARIES
  S-->>E: ready: pid and published ports, on a pipe
  E-->>C: 204 No Content, start event
  M-->>S: exits
  S->>S: kill the rest, drain output up to 2 s, write exit.json
  S-->>E: exit status, over its socket
  E->>E: record the exit, apply the restart policy
```

### Exec

`Engine.ExecStart` in `internal/engine/exec.go`, `runtime.Start` with an
anchor, and `serveExec` in `internal/runtime/anchor_darwin.go`. Health
checks take the same path (`health.go`).

```mermaid
sequenceDiagram
  participant C as client
  participant E as engine
  participant A as exec anchor
  participant P as exec process
  participant S as fws-shim
  C->>E: POST /containers/ID/exec
  E-->>C: 201 exec ID
  C->>E: POST /exec/ID/start, connection hijacked
  E->>E: profile, limits, environment, a pty or pipes
  E->>A: request and three stream descriptors, over run/ID12.anchor
  A->>P: start in the sandbox, with FWS_INIT and the memory limit
  A-->>E: pid
  E->>S: track, so the limits count it
  P-->>C: output, through the descriptors and the engine
  P-->>A: exits
  A-->>E: exit code
  E-->>C: stream ends, exec_die event
```

The anchor is inside the container's sandbox, so the exec is too, and
Seatbelt lets it signal and inspect the container's processes.

### A TCP connection between stack members

`routed` and `route` in `fwsroot.c`; `Router.join` and `Router.foreign` in
`internal/router/router.go`. Container A connects to `db:5432`, a port of
member B:

```mermaid
sequenceDiagram
  participant P as process in A
  participant L as fwsroot in A
  participant RA as router of A
  participant NF as network file
  participant RB as router of B
  participant B as listener in B
  P->>L: getaddrinfo db
  L->>NF: read
  L-->>P: B's address
  P->>L: connect to that address, port 5432
  L->>RA: StreamRelay, relay key, address, port
  RA->>NF: does A share a network or a link with B?
  alt they share none
    RA-->>L: Refused
    L-->>P: ECONNREFUSED
  else 5432 has a host port
    RA->>B: connect to the host port on 127.0.0.1
    RA-->>L: Connected
  else no host port
    RA->>RB: Stream, port 5432
    RB->>B: the Unix socket in B's port directory, client address first
    RA-->>L: Connected
  end
  L-->>P: connect returns 0
  P->>B: bytes, relayed by the routers
```

Seatbelt lets A connect to no member's port or router directly, so every
member connection takes this path, including one to another stack's member
on a shared network, listed as foreign in A's network file.
[DESIGN](DESIGN.md#networking-without-root-or-a-network-stack) shows every
destination a `connect` can name.

### Egress to the internet

`internal/egress/egress.go`, `socks.go`, `allow.go`. A container with
internet access gets `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY` and
`NO_PROXY` naming its stack's proxy, with its credentials:

```mermaid
sequenceDiagram
  participant P as process in a container
  participant X as egress proxy
  participant D as resolver
  participant N as internet host
  P->>X: CONNECT example.com:443, member address and HMAC as credentials
  alt credentials wrong
    X-->>P: 407, or SOCKS5 failure
  else
    X->>D: resolve example.com once
    alt an address is the host's, loopback, link-local, multicast or unspecified, or an allow list refuses it
      X-->>P: 403 Forbidden, or SOCKS5 connection not allowed by ruleset
    else
      X->>N: dial the checked address
      X-->>P: 200 Connection established
      P->>N: TLS, relayed within the member's bandwidth rate
    end
  end
```

The container's profile allows no destination outside loopback but the
proxy's port. DNS queries a program sends itself go to its router, which
forwards them upstream only for a container with internet access.

### Image pull, load and unpack

`Pull`, `Load`, `add`, `unpack` and `cacheLayers` in
`internal/image/store.go`; `cacheLayer` and `layLayer` in `layers.go`;
`verifyBlobs` in `verify.go`; `MergeLayer` in `merge.go`.

```mermaid
sequenceDiagram
  participant C as client
  participant ST as image store
  participant R as registry or archive
  participant B as images/oci blobs
  participant W as layer workers
  participant LC as images/layers
  participant RT as images/roots
  alt docker pull
    C->>ST: POST /images/create
    ST->>R: manifest and config
    ST->>R: layers the store lacks, three at a time
    R-->>B: each blob, checked against its digest before it takes its name
  else docker load, or a first use with -image-archives
    C->>ST: POST /images/load, or a name an archive holds
    ST->>ST: extract the archive into load-*, refuse links, verify every blob
    ST->>B: hard-link the verified blobs into the layout
  end
  ST->>B: write the image, finding its blobs in place
  par each layer the cache lacks, on up to max(4, 2 x CPUs) workers
    ST->>W: unpack
    W->>LC: extract to .tmp-*, check the diff ID, rename to DIFFID
  end
  loop each layer, in order
    ST->>RT: clone the cached layer over .stage-*, or apply it in place
  end
  ST->>RT: measure usage, rename .stage-* to CONFIG-DIGEST
  ST-->>C: loaded, or pull complete
```

The rules for each step are in [DESIGN](DESIGN.md#layers-and-roots).

### docker build through BuildKit

`internal/buildkit`: `service.go`, `images.go`, `diff.go`, `executor.go`,
`snapshotter.go`, `exporter.go`.

```mermaid
sequenceDiagram
  participant X as buildx or docker build
  participant BK as BuildKit in fwsd
  participant I as image store
  participant SN as snapshotter
  participant H as spawn helper
  participant R as build step
  participant EG as egress proxy, stack buildkit
  X->>BK: POST /session, then POST /grpc: Solve
  BK->>X: read the context over the session
  BK->>I: FROM: the engine's image
  BK->>SN: snapshot of the base, cloning the image store's cached layers
  loop each RUN
    SN->>SN: APFS clone of the parent snapshot
    BK->>H: start the step under a profile confined to the snapshot
    H->>R: exec with fwsroot
    R->>EG: downloads, when the step has network
    R-->>BK: exit status
  end
  BK->>I: moby exporter: OCI image, layers, and a clone of the result as its root
  BK-->>X: image ID
```

The classic builder (`POST /build`) has the same shape inside the engine,
with a root clone per stage and a layer per step.

### A privileged container's nested engine

`openNested` in `internal/engine/nested.go`, `serveNested` in
`cmd/fwsd/main.go`, `images/dind/dockerd`.

```mermaid
sequenceDiagram
  participant C as client
  participant O as outer engine
  participant N as nested engine in fwsd
  participant D as dockerd in the dind container
  participant IC as docker CLI in the dind container
  participant S as fws-shim of an inner container
  participant P as inner container's processes
  C->>O: docker run --privileged fws/dind
  O->>O: reserve four port blocks, stack nested-ID12
  O->>N: engine.Open with c/ID12/engine as its state
  O->>O: serve its API, and a BuildKit, on run/ID12.engine
  O->>O: start the container with FWS_ENGINE set
  D->>D: relay the listeners its flags name to FWS_ENGINE
  IC->>D: docker run, on a socket dockerd listens on
  D->>N: the request, through FWS_ENGINE
  N->>N: bind sources through the container's mounts, ports on its ports
  N->>S: launch, as any engine launches a supervisor
  S->>P: spawn helper: a sandbox of their own, denying the outermost state
  Note over O,P: when the privileged container stops, the nested engine and its containers end
```

A kind or k3s node is the same nested engine with a kubelet as its client
instead of `dockerd`.

### Kubernetes through the CRI

`internal/cri`, `images/kind-node/entry`, `cmd/fws-kube-proxy`,
`internal/engine/services.go` and `peers.go`.

```mermaid
sequenceDiagram
  participant K as kind create cluster
  participant O as outer engine
  participant N as node's nested engine
  participant KL as kubelet in the node
  participant CRI as CRI on FWS_ENGINE
  participant KP as fws-kube-proxy
  K->>O: run fws/kind-node, privileged
  O->>N: open the nested engine
  KL->>CRI: runtime endpoint rewritten to unix FWS_ENGINE
  KL->>CRI: RunPodSandbox
  CRI->>N: pause container on network fws-pods, the pod CIDR's subnet
  KL->>CRI: PullImage, CreateContainer, StartContainer
  CRI->>N: container joining the pause container's network
  N-->>KL: output copied to the kubelet's log file
  KP->>N: PUT /fws/networks/fws-pods/services
  N->>O: publish members of networks with subnets
  O->>N: other nodes' members, as foreign members
```

`crictl` and a kubelet on the host talk to the CRI on `docker.sock` the
same way, with the outer engine as their runtime.

## Security boundaries

fws keeps a project's containers from one another and from the user's
data, against mistakes rather than attackers
([DESIGN](DESIGN.md#what-it-is-not)). Three kinds of mechanism hold a
container; only the first two enforce:

| Mechanism | Where it runs | What it holds |
|---|---|---|
| **Seatbelt**, the kernel | every container process, from the spawn helper on | file reads and writes outside the root, volumes and system tree; binds and connections outside the container's ports, router and egress proxy; signals and process information outside the sandbox; Mach services, IPC names, IOKit, preferences |
| **Processes outside the sandbox** | the supervisor, router, egress proxy, port proxies, engine | memory, CPU and pids limits; network membership; internet access, allow lists and bandwidth; ingress allow lists; the options the engine refuses |
| **The container library**, inside the process | `fwsroot` in every container process | presents the root at `/`, users, owners and modes, hostname, ports, interfaces, routes, name resolution and the process tree; a program that bypasses it sees the host's view, still confined by the first two |

Without the library a container reaches what Seatbelt allows: its root,
volumes, the system tree and its own ports. The engine's state, `$HOME`
and other stacks' files and ports stay denied either way.
[DESIGN](DESIGN.md#isolation-model) has each dimension and
[accepted exceptions](DESIGN.md#accepted-exceptions);
[LIMITATIONS](../LIMITATIONS.md#isolation) lists what is presented without
being enforced.

## Failure handling and restart

- **Live restore.** Supervisors, anchors and egress proxies are processes
  of their own. With `-live-restore`, `fwsd` stops without stopping them;
  the next engine reads each container's `config.json`, connects to its
  supervisor's socket, follows its run again (`attachTaskLocked` with
  `reconnect`), reopens privileged containers' nested engines and reuses
  egress proxies whose record still matches. Without it, the engine stops
  its containers as it stops, and kills any a crashed engine left running
  as it starts.
- **Lost supervisors.** A container recorded as running whose supervisor
  is gone takes its exit from `exit.json`; without one, the engine kills
  every process carrying the container's `SANDBOX_ROOT` tag and records
  exit code 255 (`lostExit`).
- **Restart policies.** `always` and `unless-stopped` containers not
  stopped by hand start again when the engine opens; a container that
  exits follows Docker's back-off.
- **Crash leftovers.** At start-up the engine empties `staging/` and
  `trash/` in the background; the image store moves unfinished stages,
  builds, loads, downloads and layers to its trash (`sweep.go`). Every
  record is written to a temporary file and renamed, and a cached layer's
  record before its directory takes its name.
- **Ending a container.** When the main process exits, the supervisor
  kills the rest of the container, drains output for up to 2 s, then
  records the exit, so an escaped descendant cannot keep the container
  running.
- **Fallbacks.** Where macOS refuses compiled bytecode, the spawn helper
  compiles the text with `sandbox_init`. A layer that fails to unpack into
  the cache is applied again as the root is laid, which reports the error.
  A root on a size-quota disk image is attached again when the engine
  loads its container after the Mac restarts.
