# Using fws

The reference for installing and running the engine, driving it from each
client, and troubleshooting. Complete walk-throughs, every file and command
in order, are in [USE-CASES](USE-CASES.md). The images are in
[IMAGES](IMAGES.md), making your own in
[IMAGE-AUTHORING](IMAGE-AUTHORING.md), and what the engine refuses, and
why, in [LIMITATIONS](../LIMITATIONS.md): it fails with an error rather
than accept what it cannot honour.

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.rfc-editor.org/info/rfc2119).

The end-to-end suite (`tests/e2e`) runs what this guide describes on
macOS in CI; its tests are the fullest examples of each client.

- [Install](#install)
- [Run the engine](#run-the-engine)
- [Get images](#get-images)
- [The fws command](#the-fws-command)
- [The Docker CLI](#the-docker-cli)
- [Docker Compose](#docker-compose)
- [Podman](#podman)
- [Testcontainers](#testcontainers)
- [Dev Containers](#dev-containers)
- [Language toolchains](#language-toolchains)
- [Playwright](#playwright)
- [Graphical applications](#graphical-applications)
- [Kubernetes](#kubernetes)
- [Continuous integration](#continuous-integration)
- [Troubleshooting](#troubleshooting)

## Install

The engine needs:

- **macOS on Apple silicon.** `fwsd` is built for `darwin/arm64` alone.
- **Go**, at the version `go.mod` names (1.26 or newer).
- **The Xcode Command Line Tools** (`xcode-select --install`): as it
  starts, `fwsd` builds the container library and the spawn helper with
  their clang.

```bash
go install github.com/e6qu/fun-with-sandboxes/cmd/...@latest
```

This installs every command into `$(go env GOPATH)/bin` (`~/go/bin` unless
`GOBIN` names another directory). Neither Go's installer nor Homebrew puts
that directory on `PATH`, so add it, in the current shell and in the
shell's profile:

```bash
export PATH="$(go env GOPATH)/bin:$PATH"
```

```bash
echo 'export PATH="$(go env GOPATH)/bin:$PATH"' >> ~/.zshrc
```

| Command | What it is |
|---|---|
| `fwsd` | the engine: serves the Docker, Podman (libpod) and Kubernetes CRI APIs on one Unix socket |
| `fws-shim` | each container's supervisor, the `--init` process and each stack's egress proxy. `fwsd` starts it, and it MUST sit in the same directory as `fwsd` |
| `fws` | the engine's command-line companion: `fws catalog` lists the image catalog |
| `fws-kube-proxy` | a node's kube-proxy for Kubernetes on the engine; `fws/kubelet` and `fws/kind-node` carry their own |
| `fws-mkimage` | builds an image archive from a Nix closure; `scripts/build-images.sh` runs it |

Only `fwsd` and `fws-shim` are needed to run containers:

```bash
go install github.com/e6qu/fun-with-sandboxes/cmd/fwsd@latest github.com/e6qu/fun-with-sandboxes/cmd/fws-shim@latest
```

From a checkout, build both into one directory and run `fwsd` from there:

```bash
go build -o bin/ ./cmd/fwsd ./cmd/fws-shim
```

### Clients

Install the stock clients you use. With Homebrew:

```bash
brew install docker docker-compose docker-buildx
```

Homebrew puts the Compose and buildx plugins where the Docker CLI does not
look by default; tell it where they are, as CI does:

```bash
mkdir -p ~/.docker && echo "{\"cliPluginsExtraDirs\": [\"$(brew --prefix)/lib/docker/cli-plugins\"]}" > ~/.docker/config.json
```

The other clients this guide uses:

```bash
brew install podman podman-compose cri-tools kind kubectl
```

The Dev Containers CLI is an npm package, so it needs Node.js on the Mac
(`brew install node`):

```bash
npm install -g @devcontainers/cli
```

## Run the engine

```bash
fwsd
```

`fwsd` runs in the foreground and logs to standard error. It refuses to
run as root, and refuses to start while another engine serves its socket.
Once it serves, it prints:

```
2026/11/26 09:41:07 serving the Docker API on unix:///Users/you/.fws/docker.sock (state in /Users/you/.fws)
```

To run it in the background, with its log in a file:

```bash
nohup fwsd > ~/fwsd.log 2>&1 &
```

The engine is not a `launchd` service and installs none
([PLAN](../PLAN.md#non-goals)).

### Flags

| Flag | Default | Meaning |
|---|---|---|
| `-root DIR` | `~/.fws` | the engine's state directory |
| `-socket PATH` | `<root>/docker.sock` | the Unix socket the Docker, libpod and CRI APIs are served on, mode 0600 |
| `-port-base N` | `20000` | the first host port handed to stacks |
| `-port-limit N` | `30000` | the end of the host port range handed to stacks, exclusive |
| `-block-size N` | `100` | the host ports each stack holds; the range holds (limit − base) / size stacks |
| `-egress` | `true` | give each stack an HTTP and SOCKS5 proxy to the internet that refuses destinations on this Mac; `-egress=false` leaves containers without internet access |
| `-buildkit` | `true` | serve BuildKit for `docker build`, buildx and `docker compose build`; `-buildkit=false` leaves the classic builder alone |
| `-live-restore` | `false` | keep containers running while the engine stops, and take them back when it starts |
| `-image-archives DIR` | none | load an image from the archives in `DIR` (`*.tar`, as `docker save` and `scripts/build-images.sh` write them) the first time its name is asked for |
| `-machine-guard` | `true` | while macOS reports critical memory pressure, or the disk holding the state has under 2 GiB free, pause the container using the most of it, one at a time, and resume them once it is normal; memory reservations are refused without it ([LIMITATIONS](../LIMITATIONS.md#resources)) |
| `-qos-clamp` | `utility` | the highest quality of service any container process runs at, so containers yield the CPU and disk to your own work: `none`, `utility`, `background` or `maintenance` |
| `-debug` | `false` | log each API request with its status and the time it took, and the steps of each container's create and start |

Boolean flags take `-flag=false`, as Go's flags do.

### Point the clients at it

```bash
export DOCKER_HOST=unix://$HOME/.fws/docker.sock
```

```bash
export CONTAINER_HOST=unix://$HOME/.fws/docker.sock
```

| Client | Finds the engine through |
|---|---|
| Docker CLI, Compose, buildx, kind, Dev Containers CLI | `DOCKER_HOST`, or a Docker context |
| Testcontainers | `DOCKER_HOST` only, not the Docker CLI's context |
| VS Code's Dev Containers extension | the Docker CLI it runs: a Docker context, or `DOCKER_HOST` in the shell that started VS Code |
| Podman's remote client | `CONTAINER_HOST` |
| `crictl`, the kubelet | `--runtime-endpoint` (and `crictl`'s `--image-endpoint`) |

A Docker context serves programs that do not see your shell's variables,
such as VS Code started from the Dock:

```bash
docker context create fws --docker "host=unix://$HOME/.fws/docker.sock"
```

```bash
docker context use fws
```

Every client reaches the one socket, and `fwsd` tells the APIs apart by
each request (`internal/api/server.go`):

```mermaid
flowchart LR
  D["docker, compose, buildx, Testcontainers, kind, devcontainer"] -->|"DOCKER_HOST or a docker context"| SOCK
  P["podman"] -->|"CONTAINER_HOST"| SOCK
  K["crictl, kubelet"] -->|"--runtime-endpoint"| SOCK
  SOCK["~/.fws/docker.sock"] --> F{"fwsd: which API?"}
  F -->|"HTTP/2 with a gRPC content type"| CRI["Kubernetes CRI"]
  F -->|"/libpod/..."| LP["Podman's API"]
  F -->|"/grpc and /session"| BK["BuildKit"]
  F -->|"any other path"| DK["Docker Engine API"]
  CRI --> ENG["the engine"]
  LP --> ENG
  BK --> ENG
  DK --> ENG
```

`docker version` reports the server's OS as `darwin`; the engine serves
Docker's API versions 1.24 to 1.52.

### Stop and restart

`Ctrl-C` or `SIGTERM` stops the engine.

- **Without `-live-restore`** it stops every container as it goes, and an
  engine that starts after one that died ends the containers it left
  running.
- **With `-live-restore`** the containers keep running and their published
  ports keep answering; the next engine on the same `-root` takes them
  back, with their state, health, logs and `docker update`.
- **Either way**, containers with the restart policy `always` or
  `unless-stopped` start again when the engine starts, unless they were
  stopped by hand, as with dockerd.

### Several engines

Each engine needs a state directory, a socket and a host port range of its
own:

```bash
fwsd -root ~/.fws-test -socket ~/.fws-test.sock -port-base 30000 -port-limit 31000 -block-size 50
```

Keep the state directory's path short: Unix socket paths are capped at
104 bytes, and services such as Postgres put sockets under a container's
root ([LIMITATIONS](../LIMITATIONS.md#networking)).

### Where state lives

Everything the engine keeps is under `-root`: images in `images/`,
containers' roots, logs and Seatbelt profiles under
`stacks/<stack>/c/<id>/`, volumes in `volumes/<name>/_data`, BuildKit's
cache in `buildkit/`, and the compiled container library in `lib/`.
[ARCHITECTURE](ARCHITECTURE.md#state-on-disk) lays out every file. Removing the directory,
with the engine stopped, removes every image, container and volume.

### Logs and debugging the engine

`-debug` adds a line for each API request
(`GET /v1.52/containers/json 200 3ms`) and the steps of each create and
start, as dockerd's `--debug` does:

```bash
fwsd -debug 2> ~/fwsd.log
```

Without `-debug`, the engine still logs where a slow operation spent its
time: an image that takes a second or more to unpack (`image <id>
unpacked: blobs …, N of M layers unpacked …, merged …, usage …`), and a
BuildKit build whose commit of the image's layers is slow.

A container's own output is `docker logs`. What the sandbox refused a
container, and what the container library did with a path, are in
[Troubleshooting](#troubleshooting).

## Get images

Images are `darwin/arm64`: containers run macOS programs, so Linux images,
Docker Hub's among them, do not run. fws comes with a catalog of darwin
images named `fws/<name>:<tag>`, which CI publishes as
`ghcr.io/e6qu/fws-<name>:<tag>`; [IMAGES](IMAGES.md) describes each.

Compose files, tests and these docs name images `fws/<name>:<tag>`. The
engine never substitutes one name for another, and `fws/postgres:16` is
not on Docker Hub, so get the catalog's images under those names:

```mermaid
flowchart LR
  GHCR["ghcr.io/e6qu/fws-NAME:TAG"] -->|"docker pull, then docker tag"| STORE
  NIX["scripts/build-images.sh, from a checkout"] --> TARS["*.tar archives"]
  TARS -->|"fwsd -image-archives: on first use"| STORE
  TARS -->|"docker load"| STORE
  STORE[("engine's store: fws/NAME:TAG")]
```

**Pull and tag** each image you use:

```bash
docker pull ghcr.io/e6qu/fws-postgres:16 && docker tag ghcr.io/e6qu/fws-postgres:16 fws/postgres:16
```

`fws_get` does both for the tags it is given, named without `fws/`; the
[use cases](USE-CASES.md) assume it is defined:

```bash
fws_get() { for i in "$@"; do docker pull "ghcr.io/e6qu/fws-$i" && docker tag "ghcr.io/e6qu/fws-$i" "fws/$i" || return; done; }
```

```bash
fws_get postgres:16 redis:8 lambda/python:3.14
```

[`fws catalog -published`](#the-fws-command) prints both names of each
tag, so a whole kind of image comes down at once:

```bash
fws catalog -published database | while read -r name ref; do docker pull "$ref" && docker tag "$ref" "$name"; done
```

A Compose file or command can also name the published image itself, as in
`image: ghcr.io/e6qu/fws-postgres:16`.

**Build the archives** from a checkout with Nix, and let the engine load
each the first time it is asked for, or load them all. A first build
compiles what no Nix cache holds for darwin and takes hours
([CONTRIBUTING](../CONTRIBUTING.md#test)).

```bash
scripts/build-images.sh images-out
```

```bash
fwsd -image-archives images-out
```

```bash
for f in images-out/*.tar; do docker load -i "$f"; done
```

Images of your own build `FROM` the catalog's: `fws/base:1` stands in for
Alpine or Debian ([IMAGE-AUTHORING](IMAGE-AUTHORING.md)).

## The fws command

```
fws catalog [-json | -published] [KIND|NAME...]
```

`fws catalog` lists the catalog's images. Arguments keep the images of
those kinds or names (with or without `fws/`); the kinds are `base`,
`language`, `lambda`, `tool`, `database`, `storage`, `messaging`,
`service` and `kubernetes`.

| Flag | Prints |
|---|---|
| none | `IMAGE TAGS KIND SUMMARY`, a row per image |
| `-published` | a line per tag: its `fws/` name and where it is published, separated by a tab |
| `-json` | the selected images as JSON: `name`, `tags`, `kind`, `summary`; it does not combine with `-published` |

```bash
fws catalog language
```

```bash
fws catalog -published postgres redis
```

`fws` exits with status 2 and its usage on any other command or an unknown
flag, and with status 2 and `no image of kind or name …` when no image
matches the arguments.

## The Docker CLI

The Docker CLI drives the engine as it drives dockerd. What follows is
what differs or is worth knowing; anything the engine cannot honour fails
with an error that says why.

### Containers

`run`, `create`, `start`, `stop`, `restart`, `kill`, `rm`, `rename`,
`wait`, `pause`, `unpause`, `ps` (with Docker's filters and `-s`),
`inspect`, `logs` (follow, tail, since, until, timestamps), `attach` (with
detach keys), `exec` (attached, detached, with a TTY, as another user),
`top`, `stats`, `diff`, `export`, `commit` and `cp` work as in Docker:

```bash
docker run --rm fws/python:3.14 python3 -c 'print("hello from a container")'
```

```bash
docker run -it --rm fws/base:1
```

```bash
docker run -d --name web -p 127.0.0.1:8000:8000 fws/python:3.14 python3 -m http.server 8000
```

```bash
docker exec web python3 -c 'import socket; print(socket.gethostname())'
```

```bash
docker cp ./site/. web:/srv/
```

- A container starts in milliseconds: it is a process tree on the Mac,
  confined by a Seatbelt profile and rooted in an APFS clone of its image.
- It lists only its own processes, with its main process as pid 1;
  `docker exec web sh -c 'kill -TERM 1'` reaches it. `--init` runs the
  engine's init as pid 1.
- `--user`, `exec -u`, `--group-add`, `--hostname`, `--domainname` and
  `-w` behave as in Docker, though every process runs as you.
- It reads and writes its own root and mounts, and reads the macOS system
  tree, but not the rest of your files.

[LIMITATIONS](../LIMITATIONS.md#isolation) says how each of these is
presented and where it stops.

### Ports

Each Compose project, a *stack*, holds a block of `-block-size` host ports
from `-port-base` on; a container outside any project is a stack of its
own. A container's exposed ports listen on `127.0.0.1` at host ports of
its stack's block, where its stack's members reach them.

Publishing works as in Docker:

| Option | Publishes on |
|---|---|
| `-p 8080` | a free host port, which `docker port` reports |
| `-p 8080:80` | host port 8080 of every address |
| `-p 127.0.0.1:8080:80` | loopback alone |
| `-p 8080-8090:80` | the range's first free port |
| `-p 8080:80/udp` | UDP |

A taken port fails with Docker's `port is already allocated`.

```bash
docker run -d --name echo -p 127.0.0.1::8000 fws/python:3.14 python3 -m http.server 8000
```

```bash
docker port echo 8000
```

The label `fws.ingress.allow` holds a container's published ports to the
addresses and CIDR prefixes it names:

```bash
docker run -d -p 8000 --label fws.ingress.allow=127.0.0.1 fws/python:3.14 python3 -m http.server 8000
```

A container cannot reach a server on the Mac itself, `--add-host
name:host-gateway` included: run the server in a container instead
([LIMITATIONS](../LIMITATIONS.md#networking)).

### Networks

Containers of a stack resolve and reach one another by container name,
service name, hostname and alias. User-defined bridge networks (with or
without subnets; IPv4, IPv6-only or dual-stack), `--network-alias`,
`--ip`, legacy `--link`, `network connect` and `disconnect`, `--internal`,
`--network none` and `--network container:<name>` work, and networks join
stacks:

```bash
docker network create --subnet 172.30.0.0/24 app-net
```

```bash
docker run -d --name cache --network app-net fws/redis:8
```

```bash
docker run --rm --network app-net fws/python:3.14 python3 -c 'import socket; s = socket.create_connection(("cache", 6379)); s.sendall(b"PING\r\n"); print(s.recv(16))'
```

Containers reach the internet through their stack's egress proxy: the
engine sets `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY` (SOCKS5) and
`NO_PROXY` in each container, which `curl`, `pip`, `bun install`, `cargo`
and Node.js's `fetch` use. A container's `fws.egress.allow` label and a
network's option of that name narrow what the proxy lets through; a
destination is reached only when it is on every list that applies:

```bash
docker run --rm --label fws.egress.allow=github.com:443 fws/base:1 curl -fsSI https://github.com/
```

```bash
docker network create --opt fws.egress.allow='*.github.com,github.com' gh-only
```

`--dns`, `--dns-search` and `--dns-option` (`ndots`, `timeout`,
`attempts`) take effect. [LIMITATIONS](../LIMITATIONS.md#networking) lists
the bridge driver's options the engine honours, how addresses and DNS are
presented, and what is refused, `--network host` among them.

### Volumes and mounts

Bind mounts (`-v /host/path:/path`, `--mount type=bind`), named and
anonymous volumes, `--volumes-from`, image mounts (`--mount type=image`),
`volume-subpath`, `volume-nocopy`, read-only mounts and `--read-only`
roots work. Named volumes live under `<root>/volumes`. A local volume can
bind a host directory, as Compose's `driver_opts`
`{type: none, o: bind, device: …}` asks:

```bash
docker volume create --opt type=none --opt o=bind --opt device="$PWD/data" data
```

A bind source is any directory you can read; the container sees nothing
else of your files. `--tmpfs` mounts are directories emptied at each
start, not memory; one with a size, such as `--tmpfs /cache:size=64m`, is
a disk image of that size, so writes past it fail with "No space left on
device". One write of nearly all that is left can fail early, as APFS
sets aside more than its bytes for it
([LIMITATIONS](../LIMITATIONS.md#resources)).

### Resource limits and docker update

The container's supervisor holds it to its limits without cgroups:

```bash
docker run -d --name worker --memory 256m --cpus 1.5 --pids-limit 100 --ulimit nofile=4096:4096 fws/python:3.14 python3 -m http.server 8000
```

```bash
docker stats --no-stream worker
```

`--memory`, `--cpus`, `--cpu-quota`, `--cpu-period`, `--cpu-shares`,
`--cpuset-cpus`, `--pids-limit`, `--blkio-weight`, `--ulimit`,
`--storage-opt size=…`, `--shm-size` and the bandwidth labels below hold.
`docker update` changes a running container's restart policy and limits,
except that its memory limit can be lowered, not raised, and its cpuset
cannot change: stop it, update it and start it again.

```bash
docker update --cpus 1 --pids-limit 50 --memory 128m --restart on-failure:3 worker
```

[LIMITATIONS](../LIMITATIONS.md#resources) says how each limit is enforced,
and [Refused and no-op options](../LIMITATIONS.md#refused-and-no-op-options)
what is refused.

### Health checks and restart policies

Images' health checks, `--health-cmd`, `--health-interval`,
`--health-start-period`, `--health-start-interval`, `--no-healthcheck`,
`docker wait`, and the restart policies `no`, `on-failure[:N]`, `always`
and `unless-stopped` behave as in Docker, with Docker's back-off and
events. The catalog's services carry health checks, so `docker compose up
--wait` and Compose's `condition: service_healthy` wait for them.

### Build

`docker build`, `docker buildx build` and `docker compose build` build on
an embedded BuildKit with a darwin worker, `FROM` darwin images. `RUN`
steps run under Seatbelt, with internet access through a build-only egress
proxy. Multi-stage builds, build arguments, `COPY --from`, `RUN
--mount=type=cache`, `--ssh`, cache reuse, `--output type=local`, Git
build contexts and `# syntax=docker/dockerfile:<version>` work:

```bash
docker build -t myapp:1 .
```

```bash
docker buildx build --load -t myapp:1 --build-arg GREETING=hi .
```

```bash
docker buildx build --ssh default="$SSH_AUTH_SOCK" --load -t private-deps:1 .
```

```bash
docker buildx build --output type=local,dest=out .
```

- Use the default builder (the `docker` driver), the engine's own
  BuildKit: a `docker-container` builder runs BuildKit's Linux image.
- A `RUN` step runs the programs the image holds, so `apt-get`, `apk` and
  `yum` fail.
- `DOCKER_BUILDKIT=0`, or `fwsd -buildkit=false`, uses the classic
  builder.

[LIMITATIONS](../LIMITATIONS.md#images-and-builds) lists what builds
refuse: other platforms, multi-platform builds, other `# syntax=`
frontends, and the classic builder's gaps.

### Images and registries

`pull`, `push`, `login`, `logout`, `tag`, `rmi`, `images` (with filters and
digests), `image inspect`, `history`, `save`, `load`, `import`, `search`,
`image prune` and `system df` work with any registry that speaks the
distribution protocol. Manifests and digests survive a pull, save, load
and push byte for byte; a multi-platform index pulls its `darwin/arm64`
image alone.

```bash
docker login ghcr.io
```

```bash
docker tag myapp:1 ghcr.io/you/myapp:1 && docker push ghcr.io/you/myapp:1
```

### Docker in Docker

`--privileged` gives a container an engine of its own, nothing more.
`fws/dind:29` runs it as Docker's `docker:dind` image does, with the
Docker CLI, buildx and Compose:

```bash
docker run -d --privileged --name dind -e DOCKER_TLS_CERTDIR= fws/dind:29
```

The nested engine's containers, networks and published ports are its own;
the outer engine does not list them. Without `-e DOCKER_TLS_CERTDIR=` its
`dockerd` serves TLS on 2376 with the certificates it makes in `/certs`,
as Docker's image does.
[Docker in Docker and Docker outside of Docker](USE-CASES.md#docker-in-docker-and-docker-outside-of-docker)
loads an image into it, runs it and serves TLS.

### The user's session: seatbelt=gui

`--security-opt seatbelt=gui`, the only Seatbelt grant, gives a container
your login session: the window server, pasteboard, Launch Services, fonts,
input methods, preferences, audio and the GPU. Graphical applications
need it, and so does Playwright's Firefox. The container then reads the
host's files except your data and other stacks' state; the keychain stays
denied.

Such a container MUST run as your user, because the session's services
learn the caller from the kernel and refuse one that calls itself root:

```bash
docker run --rm --security-opt seatbelt=gui --user "$(id -u):$(id -g)" -v "$PWD:/app" fws/base:1 /app/MyApp.app/Contents/MacOS/MyApp
```

### The engine's own labels

Docker has none of these settings.

| Label or option | On | Meaning |
|---|---|---|
| `fws.egress.allow` | container label, network option | hosts, `*.domains`, addresses and prefixes, each with or without `:port`, the egress proxy lets the container reach |
| `fws.ingress.allow` | container label | addresses and prefixes its published ports take connections and datagrams from |
| `kubernetes.io/egress-bandwidth`, `kubernetes.io/ingress-bandwidth` | container label | the container's bandwidth, in bits a second |

## Docker Compose

Compose drives the engine as it drives dockerd. Each project is a stack:
its own block of host ports, its own directory tree and its own egress
proxy. Two projects never clash, and never see each other unless they
share an external network.

```bash
docker compose up -d --wait
```

`build`, `depends_on` with conditions, health checks, `ports`, networks
(with `external`, aliases and subnets), volumes, `configs` and `secrets`
(from files, inline content and the environment), `include`, `extends`,
`profiles`, `init`, `group_add`, `domainname`, `shm_size`, `post_start`
hooks, `exec`, `logs`, `down -v` and `watch` work.

`docker compose watch` syncs files into a running service and restarts or
rebuilds it as its `develop` section says
([A web app with Postgres and Redis on Compose](USE-CASES.md#a-web-app-with-postgres-and-redis-on-compose)).
Testcontainers' Compose module, which runs Compose's library in process,
works too (`TestTestcontainersCompose`).

## Podman

The engine serves Podman's API, libpod, on the same socket, so Podman's
remote client and `podman-compose` drive it once `CONTAINER_HOST` names
the socket:

```bash
podman --remote run --rm fws/python:3.14 python3 -c 'print("from podman")'
```

Containers, networks, volumes, `logs`, `exec`, `inspect` and `wait
--condition healthy` work. A pod made by `podman pod create` has an infra
container running `fws/pause`, whose namespaces its members join, so they
reach one another on `localhost`; the pod starts, stops and is removed as
one:

```bash
podman --remote pod create --name web
```

```bash
podman --remote run -d --pod web fws/python:3.14 python3 -m http.server 8000
```

`podman-compose` brings a project up in a pod of its own, made with
`--infra=false --share=`, which shares nothing:

```bash
podman-compose -p demo -f compose.yaml up -d
```

`podman kube play` runs Pods and one-replica Deployments from Kubernetes
YAML; `kube generate` writes a pod back and `kube down` removes what a
file made:

```bash
podman --remote kube play pod.yaml
```

```bash
podman --remote kube down pod.yaml
```

What `kube play` reads, and what Podman's API does not serve, are in
[LIMITATIONS](../LIMITATIONS.md#api-surface).

## Testcontainers

Testcontainers drives the engine through `DOCKER_HOST` like any Docker
daemon. Containers' ports are on loopback, so the default host,
`localhost`, reaches them. Each library needs:

1. **`DOCKER_HOST`** set to the engine's socket. The reaper mounts the
   socket it names, unless `TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE` names
   another.
2. **Its reaper's image.** Ryuk ships as a Linux image; the catalog's
   `fws/ryuk:0.14.0` is a darwin build of the same release. Tag it as the
   version each library runs:

   ```bash
   docker tag fws/ryuk:0.14.0 testcontainers/ryuk:0.14.0
   ```

   ```bash
   docker tag fws/ryuk:0.14.0 testcontainers/ryuk:0.8.1
   ```

3. **Catalog images by name.** Pass `fws/postgres:16` where a module
   defaults to `postgres`.

| Library | Release tested | Ryuk it runs | Further settings |
|---|---|---|---|
| Testcontainers for Go | 0.45 | `testcontainers/ryuk:0.14.0` | none |
| Testcontainers for Java | 2.0.5 | `testcontainers/ryuk:0.14.0` | `TESTCONTAINERS_CHECKS_DISABLE=true`; `asCompatibleSubstituteFor` |
| Testcontainers for Node.js, under Node or Bun | 12.2.2 | `testcontainers/ryuk:0.14.0` | none |
| Testcontainers for Python | 4.15.0 | `testcontainers/ryuk:0.8.1` | `driver=None` for Postgres with psycopg 3 |
| testcontainers-rs | 0.27 | none: containers go when dropped | none |

Testcontainers for Java refuses an engine whose `OSType` is not `linux`,
so the engine answers it with a blank one, which it accepts; its startup
checks run `alpine`, a Linux image, so they MUST be turned off
(`TESTCONTAINERS_CHECKS_DISABLE=true`).

Each library's wait strategies (logs, ports, HTTP, health checks, exec,
files, SQL), networks with aliases, file copies, exec, logs, stop and
start, and reuse work. Testcontainers for Go's modules for Postgres,
MySQL, MariaDB, Redis, Valkey, RabbitMQ, Kafka, MongoDB, k3s, DinD and the
rest run the catalog's images (`tests/e2e/testcontainers*_test.go`,
`services_test.go`).

[Integration tests with Testcontainers](USE-CASES.md#integration-tests-with-testcontainers)
has a complete project for each library.

## Dev Containers

The Dev Containers CLI (`devcontainer up`, `exec`, `features publish`) and
VS Code's Dev Containers extension drive the engine through the Docker
CLI, as they drive Docker:

```bash
devcontainer up --workspace-folder .
```

```bash
devcontainer exec --workspace-folder . sh -c 'pwd; ls'
```

What works in a `devcontainer.json`:

- `image` on a darwin image, `build.dockerfile` (the CLI builds through
  buildx), or `dockerComposeFile` with `service` and `runServices`;
- `features`, local or published to a registry as OCI artifacts, whose
  `install.sh` installs darwin programs;
- every lifecycle command, from `initializeCommand` on the host through
  `onCreateCommand`, `updateContentCommand`, `postCreateCommand`,
  `postStartCommand` to `postAttachCommand`, in their string, array and
  parallel object forms;
- `containerUser`, `remoteUser`, `containerEnv`, `remoteEnv` with
  `${localEnv:…}` and `${containerEnv:…}`, `mounts` (bind and volume),
  `workspaceMount`, `workspaceFolder`, `overrideCommand`, `appPort`,
  reopening (`devcontainer up` again) and rebuilding
  (`--remove-existing-container`).

```json
{
  "name": "app",
  "image": "fws/node:24",
  "containerEnv": {"NODE_ENV": "development"},
  "postCreateCommand": "npm install",
  "forwardPorts": [3000],
  "appPort": ["127.0.0.1:3000:3000"]
}
```

`appPort` publishes a port for the CLI; `forwardPorts` is VS Code's, which
forwards a container port nothing publishes to the same port on the host.

The image MUST hold the commands the tools run in it (`sh`, `sleep`,
`cat`, `mkdir`, `tar`), as `fws/base`, `fws/node`, `fws/rust` and
`fws/bun` do; `fws/playwright` holds enough for `up` and `exec`
(`TestDevcontainerPlaywright`). `fws/python` holds `python3` and `/bin/sh`
alone, so it serves a dev container's neighbouring service, not the dev
container itself. Features from the containers.dev collection install
Linux packages and fail: use an image that already holds the tool, or a
feature of your own that installs darwin programs
([LIMITATIONS](../LIMITATIONS.md#images-and-builds)). Every process runs
as you, so the workspace stays yours on the host whatever `remoteUser` is.

### VS Code

VS Code's Dev Containers extension runs the Docker CLI, so it MUST see the
engine: start VS Code from a shell where `DOCKER_HOST` is set (`code .`),
or make the `fws` context current (`docker context use fws`). Reopen in
Container then creates the container, installs VS Code's macOS server in
it (the container's `/etc/os-release` says `ID=darwin`) with the
extensions and settings of `customizations.vscode`, forwards
`forwardPorts`, runs `postAttachCommand`, lends the container your Git
configuration, credential helper and SSH agent, and stops the container
when VS Code quits. An extension published for Linux alone does not run
in the container.

### Docker outside of Docker

Mount the engine's socket and use a darwin Docker CLI, from `fws/dind`:

```dockerfile
FROM fws/dind:29
```

```json
{
  "build": {"dockerfile": "Dockerfile"},
  "mounts": ["type=bind,source=${localEnv:HOME}/.fws/docker.sock,target=/var/run/docker.sock"],
  "remoteEnv": {"LOCAL_WORKSPACE_FOLDER": "${localWorkspaceFolder}"}
}
```

The CLI overrides the image's command, so no daemon of its own starts. A
sibling container that mounts the workspace names it by its host path,
`$LOCAL_WORKSPACE_FOLDER`.

### A graphical dev container

A dev container that opens windows asks for the user's session in
`runArgs`, as your own user (put the numbers `id -u` and `id -g` print in
place of `501:20`):

```json
{
  "image": "fws/base:1",
  "runArgs": ["--security-opt", "seatbelt=gui", "--user", "501:20"]
}
```

A Compose service asks with `security_opt: ["seatbelt=gui"]` and `user:`.

## Language toolchains

The catalog's language images build and run projects mounted into them,
and fetch packages through the egress proxy:

```bash
docker run --rm -v "$PWD:/app" -w /app fws/python:3.14 sh -c 'python3 -m ensurepip && python3 -m pip install -r requirements.txt && python3 -m pytest'
```

```bash
docker run --rm -v "$PWD:/app" -w /app fws/node:24 sh -c 'npm install && npm test'
```

```bash
docker run --rm -v "$PWD:/app" -w /app fws/bun:1 sh -c 'bun install && bun test'
```

```bash
docker run --rm -v "$PWD:/app" -w /app fws/rust:1.100 sh -c 'cargo fmt --check && cargo clippy -- -D warnings && cargo test'
```

`fws/python` has no pip until `python3 -m ensurepip`; `fws/node` builds
native addons with clang and the macOS SDK, without Xcode; `fws/rust` has
no rustup, so `rust-toolchain.toml` goes unread. Each image's versions and
contents are in [IMAGES](IMAGES.md#fwspython).

The AWS Lambda runtimes, `fws/lambda/python`, `fws/lambda/nodejs` and
`fws/lambda/java`, run a handler under the Runtime Interface Emulator
([IMAGES](IMAGES.md#fwslambdapython-fwslambdanodejs-fwslambdajava)):

```bash
docker run -d --name fn -p 127.0.0.1:9000:8080 -v "$PWD:/var/task:ro" fws/lambda/python:3.14 app.handler
```

```bash
curl -s -d '{"name": "lambda"}' http://127.0.0.1:9000/2015-03-31/functions/function/invocations
```

A binary built in `fws/rust` or `fws/node` is a macOS binary, which a
multi-stage build copies into `fws/base`
([Build images FROM the catalog and publish them](USE-CASES.md#build-images-from-the-catalog-and-publish-them)).

## Playwright

`fws/playwright:1.65` holds Node.js 24, Playwright 1.65.1 and its test
runner, Chromium's headless shell, Firefox and ffmpeg
([IMAGES](IMAGES.md#fwsplaywright)). In a project whose
`playwright.config.ts` defines `chromium` and `firefox` projects,
Chromium runs in a container like any other:

```bash
docker run --rm -v "$PWD:/app" fws/playwright:1.65 npx playwright test --project chromium --output test-results/chromium
```

Firefox MUST run with the user's session, as your user, because macOS
Firefox starts AppKit even headless:

```bash
docker run --rm --security-opt seatbelt=gui --user "$(id -u):$(id -g)" -e HOME=/tmp -v "$PWD:/app" fws/playwright:1.65 npx playwright test --project firefox --output test-results/firefox
```

- `npx` runs the image's own runner; a project's own `@playwright/test`
  1.65.1 finds the image's browsers (`PLAYWRIGHT_BROWSERS_PATH`).
- There is no WebKit and no headed or full Chromium.
- Screenshots and videos land in `test-results/` in the project.
- To test a service of a Compose project, run the tests on its network
  (`--network <project>_default`) and point them at the service by name.

[End-to-end tests with Playwright](USE-CASES.md#end-to-end-tests-with-playwright)
is a complete project.

## Graphical applications

With `--security-opt seatbelt=gui` and your user, a macOS application
runs in a container, opens its windows on your desktop and uses the
pasteboard. Chromium-based applications, Electron's and VS Code among
them, MUST run with `--no-sandbox`
([LIMITATIONS](../LIMITATIONS.md#isolation)).

[A sandboxed graphical application](USE-CASES.md#a-sandboxed-graphical-application)
runs Electron this way. VS Code itself, its macOS build for Apple silicon unzipped into
`~/vscode`, with a workspace mounted and a user data directory inside the
container; the keychain stays denied, hence `--use-mock-keychain`:

```bash
docker run --rm --security-opt seatbelt=gui --user "$(id -u):$(id -g)" -e SHELL=/bin/bash -e HOME=/tmp/home -v ~/vscode:/vscode -v "$PWD:/work" fws/base:1 "/vscode/Visual Studio Code.app/Contents/MacOS/Code" --no-sandbox --use-mock-keychain --user-data-dir=/tmp/vscode-data --extensions-dir=/tmp/vscode-extensions /work
```

Where an application misbehaves, [Seatbelt's log](#seatbelt-denials) says
what it was refused.

## Kubernetes

### kind

[kind](https://kind.sigs.k8s.io)'s docker provider drives the engine, with
`fws/kind-node:1.37` (Kubernetes 1.37.2) as its node image:

```bash
kind create cluster --image fws/kind-node:1.37
```

```bash
kubectl get nodes
```

Multi-node clusters, IPv6 and dual-stack clusters, the API server on the
loopback port kind publishes, `extraPortMappings`, `kind load
docker-image`, `kind load image-archive`, `kind export logs` and `kind
delete cluster` work as with kindest/node. Pods run on the engine nested
in each node, which pulls nothing from Docker Hub, so load the images
they run:

```bash
kind load docker-image fws/nginx:1
```

How a kind cluster sits on the engine (`images/kind-node/entry`,
`internal/engine/nested.go`, `cmd/fws-kube-proxy`):

```mermaid
flowchart TD
  KIND["kind create cluster"] -->|"DOCKER_HOST"| OUT["fwsd"]
  OUT -->|"a privileged container per node"| NODE
  OUT -->|"opens one per node"| NEST["nested engine, its API on FWS_ENGINE"]
  subgraph NODE["node container: fws/kind-node"]
    KUBELET["kubeadm, kubelet"]
    KP["fws-kube-proxy"]
  end
  KUBELET -->|"CRI on FWS_ENGINE"| NEST
  KP -->|"PUT the Services"| NEST
  NEST -->|"each a host process tree in a sandbox of its own"| PODS["pods, the API server's among them"]
  KP -->|"poll Services and EndpointSlices"| PODS
  KUBECTL["kubectl"] -->|"the loopback port kind publishes"| PODS
```

`kubectl` works as usual: Deployments, Services (cluster IPs, DNS names,
NodePorts), ConfigMaps, Secrets, Jobs, PersistentVolumeClaims on the
`standard` storage class, `exec`, `logs`, `cp` and `port-forward`. A
pod's memory and CPU limits hold. The node's `crictl` is upstream's, so
`docker exec <node> crictl images` lists what a node holds.
[LIMITATIONS](../LIMITATIONS.md#kubernetes) lists what differs from
kindest/node.

### k3s

`fws/k3s:1.37` stands in for k3s's image, a single-node kubeadm cluster
from `fws/kind-node`'s parts, as Testcontainers' k3s module runs it:

```go
k, err := k3s.Run(ctx, "fws/k3s:1.37")
kubeconfig, err := k.GetKubeConfig(ctx)
err = k.LoadImages(ctx, "fws/nginx:1")
```

`k3s kubectl`, `k3s ctr` and `k3s crictl` run in it. Its node MUST have an
address outside loopback: the default bridge, as the module uses, or a
network with a subnet. [IMAGES](IMAGES.md#fwsk3s) lists the `k3s server`
flags it takes and the components it lacks.

### The Container Runtime Interface

The socket serves Kubernetes' CRI over gRPC, so `crictl` and the kubelet
use the engine as they use containerd:

```bash
alias crictl='crictl --runtime-endpoint unix://$HOME/.fws/docker.sock --image-endpoint unix://$HOME/.fws/docker.sock'
```

A pod needs `fws/pause:3.10.2` (`fws_get pause:3.10.2 python:3.14`).
`pod.json`, whose `log_directory` is where the engine writes its
containers' logs:

```json
{
  "metadata": {"name": "web", "namespace": "default", "uid": "web-1"},
  "log_directory": "/tmp/crictl-web"
}
```

`container.json`:

```json
{
  "metadata": {"name": "server"},
  "image": {"image": "fws/python:3.14"},
  "command": ["python3", "-m", "http.server", "8000"],
  "log_path": "server.log"
}
```

```bash
POD_ID=$(crictl runp pod.json)
```

```bash
CONTAINER_ID=$(crictl create "$POD_ID" container.json pod.json) && crictl start "$CONTAINER_ID"
```

```bash
crictl pods && crictl ps && crictl logs "$CONTAINER_ID"
```

```bash
crictl stopp "$POD_ID" && crictl rmp "$POD_ID"
```

- A pod sandbox is an `fws/pause:3.10.2` container holding the pod's
  network and published ports, which the pod's containers join, as
  cri-dockerd maps CRI onto Docker's.
- Pods join the engine's pod network, `fws-pods`, on the node's pod CIDR
  (IPv4, IPv6 or dual-stack), and reach the pods of other nodes sharing a
  network with theirs; a `hostNetwork` pod, as kubeadm's static pods are,
  shares its node container's network.
- The engine writes container output to the log files the client names,
  in CRI's format.
- `exec`, `attach`, `port-forward`, `stats`, `statsp`, `metricsp`,
  `events`, `update`, `pull`, `images` and `inspecti` work.

A kubelet runs in a privileged `fws/kubelet:1.37` container against the
engine nested in it, whose CRI socket `$FWS_ENGINE` names, with
`fws-kube-proxy` beside it keeping the engine's Services matching the
cluster's:

```bash
kubelet --kubeconfig=/etc/kubernetes/pki/node.conf --container-runtime-endpoint=unix://$FWS_ENGINE --cgroups-per-qos=false --enforce-node-allocatable= --fail-swap-on=false
```

`TestKubernetesControlPlane` in `tests/e2e/kubernetes_test.go` brings up
etcd, the API server, the controller manager, the scheduler and two such
kubelets from the catalog's images, as a complete example.

## Continuous integration

GitHub's macOS runners have the Xcode Command Line Tools, so fws runs on
them as on a Mac: Go from `go.mod`, the clients from Homebrew, the images,
and an engine started in the background.
[CI on GitHub Actions' macOS runners](USE-CASES.md#ci-on-github-actions-macos-runners)
is a complete workflow. The repository's own `e2e` job
(`.github/workflows/ci.yml`) is a larger model: it passes the catalog's
archives to the suite's engine with `-image-archives`, which loads only
what each shard uses ([CONTRIBUTING](../CONTRIBUTING.md#ci)).

## Troubleshooting

### Seatbelt denials

Seatbelt logs every denial to the unified log. While a container runs:

```bash
log stream --style compact --predicate 'sender == "Sandbox"'
```

[SEATBELT](SEATBELT.md#finding-what-a-container-was-denied) shows how to
summarise the log afterwards and how to read a container's profile.

### Tracing paths

`FWS_TRACE` in a container's environment has the container library write
to standard error, as lines starting `fws: `, each call that asks about a
file's place (`stat`, `lstat`, `getattrlist`, `statfs`, `realpath`), what
the path mapped to and what came back:

```bash
docker run --rm -e FWS_TRACE=1 fws/python:3.14 python3 -c 'import os; os.stat("/etc/hosts")' 2>&1 | grep '^fws: '
```

The last calls before a failure show where a program lost its way.

### Common errors

| Error | Meaning |
|---|---|
| `command not found: fwsd` | `$(go env GOPATH)/bin` is not on `PATH` ([Install](#install)) |
| `fws-shim must be installed beside fwsd, at …` | `fws-shim` is missing from `fwsd`'s directory: install both with `go install` into one directory |
| `fwsd must not run as root` | run it as yourself; containers run with your rights |
| `another engine is already serving …` | an engine serves the socket already: stop it, or give this one `-root` and `-socket` of its own |
| `Cannot connect to the Docker daemon at unix:///var/run/docker.sock` | the client does not know the engine: set `DOCKER_HOST` or use the `fws` context |
| `docker: unknown command: docker compose`, or from older CLIs `docker: 'compose' is not a docker command` | the CLI cannot find the plugins: set `cliPluginsExtraDirs` ([Clients](#clients)) |
| `image platforms (linux/amd64, …) do not include the engine platform (darwin/arm64)`, or `image platform (linux/amd64) does not match the engine platform (darwin/arm64)` | a Linux image: use the catalog's, or build `FROM` it |
| `Unable to find image 'fws/…' locally`, then a failed pull from Docker Hub (`UNAUTHORIZED`, `pull access denied`) | the image is not present under its `fws/` name: pull and tag it ([Get images](#get-images)) |
| `requested platform … does not match the engine platform` | `--platform` or `FROM --platform` other than `darwin/arm64` |
| `apt-get: not found` (or `apk`, `yum`) in a build | Linux package managers do not exist here: `COPY` darwin programs, or start from a catalog image that holds them |
| `port is already allocated` | the host port is taken, by another container or a host process |
| `… is not supported: …` | an option the engine cannot honour without root or a VM; the message says why ([LIMITATIONS](../LIMITATIONS.md)) |
| `raising the memory limit of a running container is not supported` | stop the container, update it and start it again |
| `ECONNREFUSED` reaching a host service from a container | containers cannot reach the Mac's own servers: run the server in a container |
| `403 Forbidden` from the proxy, or SOCKS5's "connection not allowed by ruleset" | the destination is off an `fws.egress.allow` list, or is on this Mac |
| a Chromium-based application crashes as it starts | add `--no-sandbox` |
| an application in a `seatbelt=gui` container cannot reach the window server | run it as your user: `--user "$(id -u):$(id -g)"` |
| Playwright's Firefox aborts | it needs `--security-opt seatbelt=gui`, as your user |
| Testcontainers for Java finds no Docker environment, or pulls `alpine` | set `TESTCONTAINERS_CHECKS_DISABLE=true` and `DOCKER_HOST` |
| Testcontainers cannot pull `testcontainers/ryuk` | tag `fws/ryuk:0.14.0` as the version it runs ([Testcontainers](#testcontainers)) |
| a service's socket path is too long | Unix socket paths are capped at 104 bytes: keep `-root` short |

[A troubleshooting walk-through](USE-CASES.md#a-troubleshooting-walk-through)
follows a failing container through these tools.
