# fun-with-sandboxes

fws is a container engine for macOS. It runs Docker Compose stacks side by
side on one Mac, without root and without a virtual machine. It serves the
Docker Engine API, Podman's API and Kubernetes' Container Runtime
Interface, so the stock `docker` CLI, `docker compose`, `podman`,
Testcontainers and kind drive it unchanged.

Each container is a process tree on the Mac, confined by a generated
[Seatbelt](docs/SEATBELT.md) profile and rooted in an APFS copy-on-write
clone of its image. A container starts in milliseconds and costs only its
processes. Each Compose project, a *stack*, gets its own block of host
ports and its own directory tree, so two stacks never clash and never see
each other.

fws is for running a project's tests and services locally. It is not a
boundary against untrusted or multi-tenant code.

## How it fits together

One daemon, `fwsd`, serves the APIs and keeps images; each running
container is a supervisor process and the container's own processes,
which load a library that presents the container's root, users and
network. [ARCHITECTURE](docs/ARCHITECTURE.md) describes each part.

```mermaid
flowchart LR
  CLI["docker, compose, podman, Testcontainers"] -->|"docker.sock"| API
  KUBE["kubelet, crictl"] -->|"CRI on docker.sock"| API
  subgraph FWSD["fwsd"]
    API["Docker, libpod and CRI APIs"] --> ENG["engine"]
    API --> BK["BuildKit"]
    ENG --> IMG["image store: OCI blobs, layer cache, APFS roots"]
    BK --> IMG
  end
  ENG -->|"one per container"| SHIM["fws-shim: limits, logs, router, port proxies"]
  SHIM -->|"spawn helper"| PROC["container processes: Seatbelt profile, fwsroot library"]
  ENG -->|"one per stack"| EGR["egress proxy"]
  PROC -->|"other members, through the router"| SHIM
  PROC -->|"HTTP or SOCKS5"| EGR
  EGR --> NET(("internet"))
```

## Quick start

On a Mac with Apple silicon, install the Xcode Command Line Tools (their
clang builds the container library as `fwsd` starts), then Go and the
Docker CLI, here with [Homebrew](https://brew.sh). Homebrew's `docker` is
the client alone, not Docker Desktop; a Go older than `go.mod` names
fetches the newer release itself.

```bash
xcode-select --install
```

```bash
brew install go docker
```

```bash
go install github.com/e6qu/fun-with-sandboxes/cmd/...@latest
```

`go install` puts the commands in `$(go env GOPATH)/bin` (`~/go/bin`
unless `GOBIN` says otherwise), which is not on `PATH` by default. Add it,
now and in your shell's profile:

```bash
export PATH="$(go env GOPATH)/bin:$PATH"
```

```bash
echo 'export PATH="$(go env GOPATH)/bin:$PATH"' >> ~/.zshrc
```

Start the engine. It runs in the foreground, keeps its state in `~/.fws`
and serves `~/.fws/docker.sock`:

```bash
fwsd
```

In another terminal, point the Docker CLI at it, pull an image from the
catalog (public on `ghcr.io`, no login) under its catalog name, and run it:

```bash
export DOCKER_HOST=unix://$HOME/.fws/docker.sock
```

```bash
docker pull ghcr.io/e6qu/fws-python:3.14 && docker tag ghcr.io/e6qu/fws-python:3.14 fws/python:3.14
```

```bash
docker run --rm fws/python:3.14 python3 -c 'print("hello from a container")'
```

Containers run macOS programs, so images are `darwin/arm64`; Linux images
from Docker Hub do not run. The [catalog](docs/IMAGES.md) holds darwin
databases, brokers, services, language toolchains, AWS Lambda runtimes,
Playwright, Docker in Docker, Kubernetes and kind, and `fws/base` to build
`FROM`.

## What drives it

CI runs each of these against the engine on macOS:

- the Docker CLI, Docker Compose (with `watch`), buildx and BuildKit;
- Testcontainers for Go, Java, Python, Node.js, Bun and Rust;
- Podman's remote client, `podman-compose`, pods and `podman kube play`;
- the Dev Containers CLI and VS Code's Dev Containers extension;
- Playwright, with Chromium and Firefox;
- graphical applications, Electron's and VS Code among them;
- `crictl`, the kubelet, kind and k3s.

## Documentation

| Document | What it covers |
|---|---|
| [USAGE](docs/USAGE.md) | installing and running the engine, each client, troubleshooting |
| [USE-CASES](docs/USE-CASES.md) | worked walk-throughs: every file and command for a task, start to clean-up |
| [IMAGES](docs/IMAGES.md) | the image catalog and each image's reference |
| [IMAGE-AUTHORING](docs/IMAGE-AUTHORING.md) | writing Dockerfiles `FROM` the catalog; adding, changing and updating catalog images |
| [LIMITATIONS](LIMITATIONS.md) | where fws differs from Docker, and why |
| [ARCHITECTURE](docs/ARCHITECTURE.md) | the map: processes, components, flows, boundaries |
| [DESIGN](docs/DESIGN.md) | how each mechanism works |
| [SEATBELT](docs/SEATBELT.md) | the macOS sandbox and each container's profile |
| [CONTRIBUTING](CONTRIBUTING.md) | developing fws: setup, tests, CI, rules |
| [PLAN](PLAN.md) | purpose, constraints, non-goals, status |
| [HISTORY](docs/HISTORY.md) | how the project got here |
