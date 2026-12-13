# Images

The fws image catalog: what each image holds, how it is configured, and
where it differs from the official image it mirrors. Getting the images is
in [USAGE](USAGE.md#get-images); writing images of your own, and adding or
changing a catalog image, in [IMAGE-AUTHORING](IMAGE-AUTHORING.md).

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.rfc-editor.org/info/rfc2119).

- [What an fws image is](#what-an-fws-image-is)
- [The catalog](#the-catalog)
- [Configuration at a glance](#configuration-at-a-glance)
- [What every image shares](#what-every-image-shares)
- [Image reference](#image-reference)

## What an fws image is

- An ordinary OCI image whose platform is `darwin/arm64`: its programs are
  macOS binaries, run as processes on the Mac. A Linux image does not run,
  and a `--platform` other than `darwin/arm64` is refused.
- Laid out as a Linux image is (`/bin`, `/etc`, `/usr`, `/var`); the engine
  honours its config (`Entrypoint`, `Cmd`, `Env`, `ExposedPorts`,
  `Volumes`, `Healthcheck`) as dockerd does.
- It carries everything it runs, loaded by relative paths, and its
  programs find their paths and ports at their container values through
  the container library
  ([the container contract](IMAGE-AUTHORING.md#the-container-contract)).
- It is configured as the official image is, through the same variables,
  files and arguments, so Compose files and Testcontainers modules written
  for the official image work; its [reference](#image-reference) section
  says where it differs.
- CI publishes each tag `fws/<name>:<tag>` as
  `ghcr.io/e6qu/fws-<name>:<tag>`; `fws catalog` lists them
  ([USAGE](USAGE.md#the-fws-command)).

## The catalog

Each row links to the image's reference section.

| Image | Mirrors | Holds |
|---|---|---|
| [`fws/base:1`](#fwsbase) | a Debian or Alpine base, to build `FROM` | `bash`, `fws/busybox`'s commands, `curl`, `git`, `jq`, `less`, a CA bundle; no package manager |
| [`fws/busybox:1`](#fwsbusybox) | `busybox` | `sh` and the commands scripts run, as separate programs; `busybox CMD` runs them by name |
| [`fws/python:3.11`, `fws/python:3.12`, `fws/python:3.13`, `fws/python:3.14`, `fws/python:3.15`](#fwspython) | `python` | Python; `python3 -m ensurepip` installs pip |
| [`fws/node:22`, `fws/node:24`, `fws/node:26`](#fwsnode) | `node` | `node`, `npm`, `npx`; on 22 and 24 `corepack` and Yarn 1; clang, the macOS SDK, `make` and `python3` for native addons |
| [`fws/bun:1`](#fwsbun) | `oven/bun:1` (1.4.5) | `bun`, `bunx`, and `bun` as `node` |
| [`fws/rust:1.100`](#fwsrust) | `rust:1.100` (1.100.0) | `rustc`, `cargo`, `rustfmt`, `clippy`, clang for linking and the cc crate; no rustup |
| [`fws/golang:1.27`, `fws/golang:1.26`](#fwsgolang) | `golang:1.27`, `golang:1.26` (1.27.5, 1.26.12) | the Go project's macOS build, and clang for cgo |
| [`fws/eclipse-temurin:17`, `fws/eclipse-temurin:21`, `fws/eclipse-temurin:25`](#fwseclipse-temurin) | `eclipse-temurin:17`, `:21`, `:25` (17.0.21.1, 21.0.13.1, 25.0.5.1) | Adoptium's own macOS build of the JDK |
| [`fws/maven:3-eclipse-temurin-21`, `fws/maven:3-eclipse-temurin-25`](#fwsmaven) | `maven:3-eclipse-temurin-21`, `-25` (3.10.3) | Maven on `fws/eclipse-temurin`'s JDK |
| [`fws/gradle:9-jdk21`, `fws/gradle:9-jdk25`](#fwsgradle) | `gradle:9-jdk21`, `9-jdk25` (9.9.4) | Gradle on `fws/eclipse-temurin`'s JDK |
| [`fws/lambda/python:3.11`, `fws/lambda/python:3.12`, `fws/lambda/python:3.13`, `fws/lambda/python:3.14`, `fws/lambda/nodejs:22`, `fws/lambda/nodejs:24`, `fws/lambda/java:17`](#fwslambdapython-fwslambdanodejs-fwslambdajava) | AWS's Lambda base images | a runtime under AWS's Runtime Interface Emulator, invoked at `POST /2015-03-31/functions/function/invocations` on 8080 |
| [`fws/playwright:1.65`](#fwsplaywright) | Microsoft's Playwright image | Node.js 24, `playwright` and `@playwright/test` 1.65.1, Chromium's headless shell, Firefox, ffmpeg |
| [`fws/postgres:16`, `fws/postgres:18`](#fwspostgres) | `postgres:16`, `postgres:18` | PostgreSQL |
| [`fws/mysql:8.4`](#fwsmysql) | `mysql:8.4` (8.4.13) | MySQL |
| [`fws/mariadb:11`](#fwsmariadb) | `mariadb:11` (11.4.14) | MariaDB |
| [`fws/mongo:8.3`](#fwsmongo) | `mongo:8.3` | MongoDB's own build, `mongosh` |
| [`fws/redis:8`](#fwsredis) | `redis:8` | Redis |
| [`fws/valkey:9`](#fwsvalkey) | `valkey/valkey:9` (9.2.0) | Valkey |
| [`fws/memcached:1.6`](#fwsmemcached) | `memcached:1.6` | Memcached |
| [`fws/etcd:3.7`](#fwsetcd) | etcd's release image (3.7.4) | `etcd`, `etcdctl`, `etcdutl` |
| [`fws/neo4j:2026.10`](#fwsneo4j) | `neo4j:2026.10` | Neo4j Community Edition |
| [`fws/clickhouse:26.10`](#fwsclickhouse) | `clickhouse/clickhouse-server:26.10` (26.10.8.34-stable) | ClickHouse's own macOS build |
| [`fws/influxdb:2.10`](#fwsinfluxdb) | `influxdb:2.10` (2.10.1) | InfluxDB 2 and the `influx` CLI |
| [`fws/opensearch:3.10`](#fwsopensearch) | `opensearchproject/opensearch:3.10` (3.10.0) | the minimal distribution with the security plugin |
| [`fws/qdrant:1.20`](#fwsqdrant) | `qdrant/qdrant` (1.20.2) | Qdrant and its web UI (0.2.21) |
| [`fws/meilisearch:1.57`](#fwsmeilisearch) | `getmeili/meilisearch` (1.57.0) | Meilisearch |
| [`fws/dynamodb-local:2`](#fwsdynamodb-local) | `amazon/dynamodb-local:2` | DynamoDB Local |
| [`fws/seaweedfs:4.54`](#fwsseaweedfs) | `chrislusf/seaweedfs` (4.54) | SeaweedFS: master, volume, filer, S3, WebDAV |
| [`fws/kafka:4.4`](#fwskafka) | Confluent's Kafka image layout | Apache Kafka 4.4.0 (Scala 2.13), KRaft, Kafka's tools |
| [`fws/rabbitmq:4`](#fwsrabbitmq) | `rabbitmq:4` (4.4.1) | RabbitMQ |
| [`fws/nats:2.15`](#fwsnats) | `nats:2.15` | `nats-server` |
| [`fws/mailpit:1.34`](#fwsmailpit) | `axllent/mailpit` (1.34.0) | Mailpit: SMTP, POP3, a web UI and API |
| [`fws/consul:2.1`](#fwsconsul) | `hashicorp/consul:2.1` | Consul |
| [`fws/vault:2.2`](#fwsvault) | `hashicorp/vault:2.2` (2.2.2) | HashiCorp's macOS build of Vault |
| [`fws/gitea:28`](#fwsgitea) | `gitea/gitea` (28.4.0) | Gitea, `git`, `bash` |
| [`fws/nginx:1`](#fwsnginx) | `nginx:1` (mainline) | nginx with the official image's templates |
| [`fws/toxiproxy:2.13`](#fwstoxiproxy) | Toxiproxy's image (2.13.0) | the server at `/toxiproxy`, `/toxiproxy-cli` |
| [`fws/dind:29`](#fwsdind) | `docker:29-dind` | an engine of its own; Docker's 29.10.0 CLI with buildx and Compose, the `podman` client |
| [`fws/ryuk:0.14.0`](#fwsryuk) | `testcontainers/ryuk:0.14.0` | Testcontainers' reaper ([USAGE](USAGE.md#testcontainers)) |
| [`fws/toolbox:1`](#fwstoolbox) | none | the end-to-end suite's app and probe |
| [`fws/kube-apiserver:1.37`, `fws/kube-controller-manager:1.37`, `fws/kube-scheduler:1.37`, `fws/kubectl:1.37`](#fwskube-apiserver-fwskube-controller-manager-fwskube-scheduler-fwskubectl) | Kubernetes' release images (1.37.2) | the binary under `/go-runner` |
| [`fws/kubelet:1.37`](#fwskubelet) | none | Kubernetes 1.37.2's kubelet with its darwin parts, and `fws-kube-proxy` |
| [`fws/kind-node:1.37`](#fwskind-node) | `kindest/node` (Kubernetes 1.37.2) | kubeadm, the kubelet, `fws-kube-proxy` and the control plane's images ([USAGE](USAGE.md#kind)) |
| [`fws/k3s:1.37`](#fwsk3s) | `rancher/k3s` | `k3s server`: a single-node kubeadm cluster from `fws/kind-node`'s parts |
| [`fws/pause:3.10.2`](#fwspause) | Kubernetes' pause image | the infra container of a CRI pod sandbox |

## Configuration at a glance

Each image's OCI config, from its spec (`images/<name>/image.json`) and
build (`scripts/build-images.sh`). In the Users column, *server* marks the
user the entry program runs the server as, and `User` the config's user;
the other users exist, but nothing selects them. An empty side of `·`
means the config sets no entrypoint or no command.

| Name | Entrypoint · Cmd | Ports | Volumes | Users (uid:gid, home) | Health |
|---|---|---|---|---|---|
| base | · `bash` | | | | |
| busybox | · `sh` | | | | |
| python | · `python3`, in `/app` | | | | |
| node | · `node`, in `/app` | | | `node` 1000:1000 `/home/node` | |
| bun | · `bun`, in `/app` | | | `bun` 1000:1000 `/home/bun` | |
| rust | · `bash` | | | | |
| golang | · `bash`, in `/go` | | | | |
| eclipse-temurin | · `jshell` | | | | |
| maven | · `mvn` | | | | |
| gradle | · `gradle`, in `/home/gradle` | | | `gradle` 1000:1000 `/home/gradle` | |
| lambda/* | `/lambda-entrypoint` · `app.handler`, `index.handler`, `example.App::handleRequest`; in `/var/task` | 8080, 9001 | | `sbx_user1051` 993:990 `/home/sbx_user1051` | TCP to 8080 |
| playwright | `/entry` · `node`, in `/app` | | | `pwuser` 1000:1000 `/home/pwuser` | |
| postgres | `/entry` · `postgres` | 5432 | `/var/lib/postgresql/data` | `postgres` 999:999 `/var/lib/postgresql`, server | `pg_isready` |
| mysql | `/entry` · `mysqld` | 3306, 33060 | `/var/lib/mysql` | `mysql` 999:999 `/var/lib/mysql`, server | greeting on 3306 |
| mariadb | `/entry` · `mariadbd` | 3306 | `/var/lib/mysql` | `mysql` 999:999 `/var/lib/mysql`, server | greeting on 3306 |
| mongo | `/usr/local/bin/docker-entrypoint.sh` · `mongod` | 27017 | `/data/db`, `/data/configdb` | `mongodb` 999:999 `/data/db`, server | |
| redis | `/entry` · `redis-server`, in `/data` | 6379 | `/data` | `redis` 999:999 `/data`, server | `PING` |
| valkey | `/entry` · `valkey-server`, in `/data` | 6379 | `/data` | `valkey` 999:999 `/data`, server | `PING` |
| memcached | `/entry` · `memcached` | 11211 | | `memcache` 11211:11211 `/home/memcache`, `User` | `version` |
| etcd | · `/usr/local/bin/etcd`, in `/var/lib/etcd` | 2379, 2380 | | | |
| neo4j | `/startup/docker-entrypoint.sh` · `neo4j`, in `/var/lib/neo4j` | 7473, 7474, 7687 | `/data`, `/logs` | `neo4j` 7474:7474 `/var/lib/neo4j`, server | |
| clickhouse | `/entrypoint.sh` · | 8123, 9000, 9009 | `/var/lib/clickhouse` | `clickhouse` 101:101 `/var/lib/clickhouse`, server | |
| influxdb | `/entrypoint.sh` · `influxd` | 8086 | `/etc/influxdb2`, `/var/lib/influxdb2` | `influxdb` 1000:1000 `/home/influxdb`, server | |
| opensearch | `./opensearch-docker-entrypoint.sh` · `opensearch`, in `/usr/share/opensearch` | 9200, 9300, 9600, 9650 | | `opensearch` 1000:1000 `/usr/share/opensearch`, `User` | |
| qdrant | · `./entrypoint.sh`, in `/qdrant` | 6333, 6334 | | | |
| meilisearch | · `/bin/sh -c /bin/meilisearch`, in `/meili_data` | 7700 | | | |
| dynamodb-local | `/entry` ·, in `/home/dynamodblocal` | 8000 | | `dynamodblocal` 1000:1000 `/home/dynamodblocal` | HTTP to 8000 |
| seaweedfs | `/entry` · `mini -dir=/data`, in `/data` | 7333, 8080, 8333, 8888, 9333, 18080, 18888, 19333 | `/data` | `seaweed` 1000:1000 `/home/seaweed`, server | |
| kafka | · `/etc/confluent/docker/run`, in `/home/appuser` | 9092 | `/etc/kafka/secrets`, `/var/lib/kafka/data` | `appuser` 1000:1000 `/home/appuser`, `User` | |
| rabbitmq | `/entry` · `rabbitmq-server` | 5672, 4369, 25672 | `/var/lib/rabbitmq` | `rabbitmq` 999:999 `/var/lib/rabbitmq`, server | AMQP handshake |
| nats | `/bin/nats-server` · `--config /nats-server.conf` | 4222, 6222, 8222 | | | |
| mailpit | `/mailpit` · | 1025, 1110, 8025 | | | `/mailpit readyz` |
| consul | `/usr/local/bin/docker-entrypoint.sh` · `agent -dev -client 0.0.0.0` | 8300, 8301, 8302 (TCP and UDP), 8500, 8600 (TCP and UDP) | `/consul/data` | `consul` 100:1000 `/home/consul`, server | |
| vault | `/usr/local/bin/docker-entrypoint.sh` · `server -dev` | 8200 | `/vault/logs`, `/vault/file` | `vault` 100:1000 `/home/vault`, server | |
| gitea | `/entry` · `web` | 3000, 22 | `/data` | `git` 1000:1000 `/data/git`, server | `GET /api/healthz` |
| nginx | `/entry` · `nginx` | 80 | | `nginx` 101:101 `/nonexistent` | `GET /` |
| toxiproxy | `/toxiproxy` · `-host=0.0.0.0` | 8474 | | | |
| dind | `dockerd-entrypoint.sh` · | 2375, 2376 | `/var/lib/docker` | | |
| ryuk | · `/bin/ryuk` | 8080 | | | |
| toolbox | `/toolbox` · `serve` | 8080 | | | `/toolbox health` |
| kube-apiserver, kube-controller-manager, kube-scheduler, kubectl | `/go-runner` ·, in `/` | 6443, 10257, 10259, none | | `nonroot` 65532:65532 `/home/nonroot` | |
| kubelet | `/usr/local/bin/kubelet` ·, in `/` | 10250 | | | |
| kind-node | `/usr/local/bin/entrypoint` ·, in `/` | 6443, 10250 | | | |
| k3s | `/bin/k3s` · `server`, in `/` | 6443 | | | |
| pause | `/pause` ·, in `/` | | | `User` `65535:65535` | |

## What every image shares

- **Environment.** An image's `Env` holds `PATH=/bin` and `TZ=UTC`; a
  section's **Env** lists what it holds besides, a `PATH` it names
  replaces `/bin`, and it says where `TZ` is absent. "The CA bundle" is
  Mozilla's, at
  `/etc/ssl/certs/ca-certificates.crt` and linked from
  `/etc/ssl/cert.pem`; "Debian's full `PATH`" is
  `/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin`.
- **Common files.** Every image but `fws/ryuk` and `fws/toolbox` carries
  `/bin/sh` (`dash`, but `bash` in `fws/kind-node` and `fws/k3s`),
  `/bin/nc` (a port check alone: `nc -z HOST PORT`), `/etc/services`,
  `/etc/protocols`, and an `/etc/passwd` and `/etc/group` with `root`
  (uid 0) and `nobody` (65534, shell `/bin/false`) besides the users in
  the table, each with `/bin/sh` as its shell.
- **Users.** Each user's home exists, owned by that user, but
  `/nonexistent`; root's `/root` exists only in `fws/base`, `fws/busybox`,
  `fws/node`, `fws/bun`, `fws/rust`, `fws/golang`, `fws/eclipse-temurin`,
  `fws/maven` and `fws/gradle`. An entry program drops to its
  server's user only when the container starts as root, giving that user
  its data directories, so `--user` takes precedence. Users are presented,
  not enforced: every process runs as the engine's user.
- **Ports.** A server listens on its container port; the container
  library puts it on a host port, and `-p` publishes it as in Docker.
- **Health checks** run every second with a 5-second timeout and probe
  the server on `127.0.0.1` at its container port, but Mailpit's, which
  runs every 15 seconds, and every second during a 10-second start period.
- **Entry programs** follow the official entrypoint: an option (a first
  argument starting with `-`) runs the server with it, and any other
  command runs as given, with no setup. A section says where an image does
  otherwise.
- **Variables a program reads itself**, such as Mailpit's `MP_` or
  Meilisearch's `MEILI_`, work as upstream; a section lists those the
  image's spec sets or its entry program reads.

## Image reference

### fws/base

No entry program.

- **Env:** Debian's full `PATH`, `TZ=UTC`, and `SSL_CERT_FILE`,
  `CURL_CA_BUNDLE` and `GIT_SSL_CAINFO` at the CA bundle.
- **Contents:** `fws/busybox`'s commands, `bash`, `curl`, `git`, `jq`,
  `less`; the CA bundle; `/usr/bin/env` linked to coreutils'.
- **Differs:** no package manager, as Alpine's and Debian's install Linux
  binaries; programs are added with `COPY` or by downloading macOS builds
  ([IMAGE-AUTHORING](IMAGE-AUTHORING.md#write-a-dockerfile-from-fws-images)).

### fws/busybox

No entry program.

- **Env:** Debian's full `PATH`, `TZ=UTC`.
- **Contents:** GNU coreutils, findutils, diffutils, grep, sed and awk,
  libarchive's `bsdtar`, gzip, bzip2, xz, unzip, wget and which, as
  separate programs in `/bin`; `/bin/busybox`, which runs the command its
  first argument names from `/bin` and lists them with `--list` (exit
  status 127 for an unknown one); `/bin/tar`, libarchive's tar, which keeps
  a zip read from standard input in a file first, so what it unpacks keeps
  its modes.
- **Differs:** BusyBox builds for Linux alone, so these are not BusyBox's
  applets and their options differ; there is no `ps`, `top` or `vi`, and
  no CA bundle.

### fws/python

No entry program.

- **Env:** `PYTHONDONTWRITEBYTECODE=1`, `PYTHONUNBUFFERED=1`,
  `SSL_CERT_FILE` at the CA bundle.
- **Contents:** nixpkgs' Python of the release, with its
  `EXTERNALLY-MANAGED` marker removed so pip installs into it; the CA
  bundle.
- **Differs:** pip is not installed: `python3 -m ensurepip` installs it.
  There is no compiler on `PATH`, so a wheel built from source fails, and
  no userland beyond `/bin/sh`.

### fws/node

No entry program.

- **Env:** Debian's full `PATH`; `NPM_CONFIG_PREFIX=/usr/local`, so
  `npm install -g` goes to `/usr/local`; `npm_config_nodedir=/usr/local`,
  so node-gyp builds against the image's headers in
  `/usr/local/include/node`; `NODE_USE_ENV_PROXY=1`, so Node.js's own
  `fetch`, corepack's included, goes through the egress proxy;
  `SSL_CERT_FILE`, `CURL_CA_BUNDLE`, `GIT_SSL_CAINFO`; `SDKROOT` and
  `DEVELOPER_DIR_aarch64_apple_darwin`, which the compiler's wrapper
  reads, at the macOS SDK.
- **Contents:** `node`, `npm` and `npx`, and on 22 and 24 `corepack` and
  Yarn 1 (Node.js 25 and its images dropped them), in `/bin` and
  `/usr/local/bin`; `fws/base`'s commands; `python3`; nixpkgs' clang with
  ld64 and the macOS SDK, cctools' `libtool`, `lipo` and `otool`, LLVM's
  `dsymutil`, GNU `make`, and `gcc` and `g++` naming clang; the CA bundle. The SDK is
  Apple's, as nixpkgs packages it, with what nixpkgs takes out put back
  (`libresolv`, `zlib`, `libiconv`, `libxml2`, SQLite and the rest), so
  `-lresolv` and `-lz` link against macOS's own libraries, as with Xcode;
  C++ compiles and links with nixpkgs' libc++.
- **Differs:** node-gyp is nixpkgs' build, which takes a fixed Xcode
  version rather than ask `xcodebuild`; there is no Xcode, `xcrun` or
  Swift.

### fws/bun

No entry program.

- **Env:** Debian's full `PATH` ending with
  `/usr/local/bun-node-fallback-bin`, `TZ=UTC`,
  `BUN_RUNTIME_TRANSPILER_CACHE_PATH=0`, `BUN_INSTALL_BIN=/usr/local/bin`.
- **Contents:** Bun's own macOS build: `bun` and `bunx` in
  `/usr/local/bin`, and `bun` as `node` in
  `/usr/local/bun-node-fallback-bin`; `fws/busybox`'s commands, which
  packages' scripts run under `/bin/sh`.

### fws/rust

No entry program.

- **Env:** `PATH` led by `/usr/local/cargo/bin`, then Debian's;
  `CARGO_HOME=/usr/local/cargo`, `RUST_VERSION=1.100.0`, the three CA
  variables, and the macOS SDK's two variables, as `fws/node` has them,
  which rustc's link and the cc crate find.
- **Contents:** the release's own macOS build (`rustc`, `cargo`, the
  standard library, `rustfmt`, `clippy`) in `CARGO_HOME`'s `bin`; the C
  toolchain `fws/node` has; `fws/base`'s commands; the CA bundle.
- **Differs:** no rustup and no `RUSTUP_HOME`: the toolchain is for
  `aarch64-apple-darwin` alone, `rustup` commands and other targets are
  absent, and a `rust-toolchain.toml` goes unread.

### fws/golang

No entry program.

- **Env:** `PATH` led by `/go/bin` and `/usr/local/go/bin`, then
  Debian's; `GOPATH=/go`, `GOTOOLCHAIN=local`, `GOLANG_VERSION`, the
  three CA variables, and the macOS SDK's two variables, as `fws/node`
  has them. `go` fetches modules through the egress proxy, which it finds
  in `HTTPS_PROXY`.
- **Contents:** the Go project's own macOS build at `/usr/local/go`; the
  C toolchain `fws/node` has, which cgo compiles and links with; `fws/base`'s
  commands; the CA bundle.
- **Differs:** `GOOS` is `darwin`, so a binary it builds runs in a
  darwin image (`fws/base` to run one with a shell, or any catalog image)
  and not in a Linux one; cross-compiling to Linux with `GOOS=linux
  CGO_ENABLED=0` works, but the result runs in no fws container.
  `go env GOROOT` names the release's store path, which `/usr/local/go`
  links to.

### fws/eclipse-temurin

No entry program.

- **Env:** `JAVA_HOME=/opt/java/openjdk`, `PATH` led by its `bin`, then
  Debian's; `JAVA_VERSION`, `LANG`, `LANGUAGE` and `LC_ALL` as upstream;
  the three CA variables.
- **Contents:** Adoptium's own macOS build of the JDK, signed as Adoptium
  signs it, at `/opt/java/openjdk`, with one module linked into its
  runtime image: `fws.prefs`, which keeps `java.util.prefs` in files, the
  user's in `~/.java/.userPrefs` and the system's in
  `/etc/.java/.systemPrefs`, as the Linux JDK does; `fws/base`'s commands;
  the CA bundle.
- **Differs:** no `__cacert_entrypoint.sh`, so `USE_SYSTEM_CA_CERTS` does
  nothing: the JDK trusts its own `cacerts`. The macOS JDK keeps
  preferences in the preferences daemon, which a container cannot reach,
  so without `fws.prefs` jshell fails as it saves its history; the files
  `fws.prefs` keeps are its own, not the Linux JDK's `prefs.xml` per node. The JVM reads no proxy from
  the environment, so a Java program reaches the internet only when told
  where the egress proxy is (`-Dhttps.proxyHost=127.0.0.1
  -Dhttps.proxyPort=<port of HTTPS_PROXY>`); `fws/maven` and `fws/gradle`
  tell their tools. The JDK's programs are signed with the hardened
  runtime, so a container re-signs each ad hoc as it first runs it
  ([LIMITATIONS](../LIMITATIONS.md#isolation)).

### fws/maven

No entry program.

- **Env:** `fws/eclipse-temurin`'s, and `MAVEN_HOME=/usr/share/maven`.
- **Contents:** `fws/eclipse-temurin`'s; Apache's Maven distribution at
  `/usr/share/maven`, with `mvn` in `/usr/bin`; `/etc/mavenrc`, which
  `mvn` sources (unless `MAVEN_SKIP_RC` is set) and which hands Maven the
  egress proxy from `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY`: Maven's
  global settings with the proxy added as the first active one, written
  under `TMPDIR` and passed as `--global-settings`. A command line that
  names global settings keeps its own.
- **Differs:** no `mvn-entrypoint.sh`, so nothing copies
  `/usr/share/maven/ref` into `~/.m2`; `MAVEN_CONFIG` is unset.

### fws/gradle

No entry program.

- **Env:** `fws/eclipse-temurin`'s, `GRADLE_HOME=/opt/gradle` and
  `GRADLE_VERSION`.
- **Contents:** `fws/eclipse-temurin`'s; Gradle's distribution at
  `/opt/gradle`, with `gradle` in `/usr/bin`, and in its `init.d` an init
  script that hands every build the egress proxy from `HTTPS_PROXY`,
  `HTTP_PROXY` and `NO_PROXY` as the JVM's proxy properties, keeping any
  the build sets itself; the `gradle` user.
- **Differs:** `/home/gradle/.gradle` is not a volume. A project's
  `gradlew` downloads its distribution before any init script runs, so it
  reaches the internet only with the proxy in its `gradle.properties`
  (`systemProp.https.proxyHost`, `systemProp.https.proxyPort`).

### fws/lambda/python, fws/lambda/nodejs, fws/lambda/java

- **Entry:** `/lambda-entrypoint` takes the handler as its one argument
  (any other count exits with status 142, as AWS's does), sets
  `_HANDLER`, and runs the runtime, `/var/runtime/bootstrap`, under AWS's
  Runtime Interface Emulator (`/bin/aws-lambda-rie`), or alone where
  `AWS_LAMBDA_RUNTIME_API` names a Runtime API already. The emulator takes
  invocations on 8080 at `POST /2015-03-31/functions/function/invocations`;
  9001 is the Runtime API.
- **Env:** `LANG=en_US.UTF-8`, `LAMBDA_TASK_ROOT=/var/task`,
  `LAMBDA_RUNTIME_DIR=/var/runtime`, `AWS_EXECUTION_ENV`
  (`AWS_Lambda_python3.14`, `AWS_Lambda_nodejs24.x`, `AWS_Lambda_java17`,
  by the tag),
  `SSL_CERT_FILE`, and on Node.js `NODE_USE_ENV_PROXY=1`.
- **Differs:** the runtime is the image's own client of the Runtime API,
  not AWS's runtime interface client:
  - `bootstrap.py` loads `module.function` from `LAMBDA_TASK_ROOT`;
    Python's `EXTERNALLY-MANAGED` marker is removed.
  - `bootstrap.mjs` loads `file.function` from an `.mjs`, `.js` or `.cjs`
    module there, returning a promise or taking a callback.
  - Java's `fws.lambda.Bootstrap` takes `package.Class::method`, or a
    class that is a `RequestHandler` or `RequestStreamHandler`, loading
    classes from `LAMBDA_TASK_ROOT` and its `lib` jars, with
    `aws-lambda-java-core` 1.2.3 and Jackson 2.17.2 in `/var/runtime/lib`,
    and runs the JVM with `-XX:TieredStopAtLevel=1`.
  - The runtimes set `AWS_EXECUTION_ENV` themselves, since the emulator
    keeps it from them.

### fws/playwright

- **Entry:** `/entry` runs its arguments as given, found on the
  container's `PATH`. The image's config, not the entry program, sets
  Playwright up, so `docker exec` finds the same.
- **Env:** `NPM_CONFIG_PREFIX=/usr/local`,
  `NODE_PATH=/usr/local/lib/node_modules`,
  `PLAYWRIGHT_BROWSERS_PATH=/ms-playwright`, `MOZ_DISABLE_CONTENT_SANDBOX`,
  `MOZ_DISABLE_GPU_SANDBOX`, `MOZ_DISABLE_RDD_SANDBOX`,
  `MOZ_DISABLE_SOCKET_PROCESS_SANDBOX`, `MOZ_DISABLE_UTILITY_SANDBOX` and
  `MOZ_DISABLE_GMP_SANDBOX` (all `1`), `SSL_CERT_FILE`,
  `NODE_USE_ENV_PROXY=1`.
- **Contents:** Node.js 24; `playwright`, `playwright-core` and
  `@playwright/test` 1.65.1 in `/usr/local/lib/node_modules`, with
  `playwright` in `/bin` and `/usr/local/bin`, so `npx playwright test`
  runs the image's runner and fetches none; under `/ms-playwright`,
  Chromium's headless shell (Chrome for Testing 159.0.8154.6, revision
  1255), Firefox (revision 1572) and ffmpeg (revision 1013), which a
  project's own `@playwright/test@1.65.1` also finds; coreutils.
- **Requires:**
  - Firefox MUST run with `--security-opt seatbelt=gui`, as the engine's
    user (`--user "$(id -u):$(id -g)"`; the end-to-end tests also set
    `-e HOME=/tmp`): macOS Firefox starts AppKit even headless, which
    registers with the window server and Launch Services, and the default
    profile denies those.
  - A launch that passes its own environment MUST keep the
    `MOZ_DISABLE_*_SANDBOX` variables.
  - Chromium MUST run without its own sandbox, as Playwright launches it
    by default: a launch MUST NOT set `chromiumSandbox: true`.
- **Differs:**
  - No full Chromium, which aborts as it starts under the container's
    profile, so headed Chromium and `channel: 'chromium'` are absent.
  - No WebKit: Playwright's WebKit on macOS starts its web content,
    network and GPU processes as XPC services, which launchd runs outside
    the container's sandbox and library, and its builds differ by macOS
    release, which an image cannot choose for its host.

### fws/postgres

- **Entry:** arguments that are `postgres` or start with `-` go to the
  server after the image's own. Stop signal `SIGINT`. The health check is
  `pg_isready -h 127.0.0.1 -U $POSTGRES_USER -d postgres`.
- **Env:** `PGDATA=/var/lib/postgresql/data`.
- **Environment read:** `POSTGRES_PASSWORD`; `POSTGRES_HOST_AUTH_METHOD`
  (`scram-sha-256` with a password by default; `trust` without one);
  `POSTGRES_USER` (default `postgres`); `POSTGRES_DB` (default the user);
  `POSTGRES_INITDB_ARGS`; `PGDATA`. Without a password or `trust`, an
  uninitialised container exits with the official image's message.
- **Sockets** in `/var/run/postgresql`, as the official image's, and in
  `/tmp`, where the image's libpq looks, so `psql` in the container needs
  no host.
- **Initialisation:** `initdb -E UTF8 --no-locale`, local connections
  trusted; then `/docker-entrypoint-initdb.d/*.sql`, `*.sql.gz` and `*.sh`
  (an executable one run directly, else by `/bin/sh`), in name order,
  through a server on its socket alone; other files are ignored.
- **Differs:** macOS allows 87 System V semaphores machine-wide, so the
  server runs with `max_connections=10`, `max_worker_processes=2`,
  `max_parallel_workers=0`, `autovacuum_max_workers=1`,
  `max_wal_senders=0`, `wal_level=minimal` and
  `dynamic_shared_memory_type=mmap`; `-c` arguments given to the container
  come after and override them. `*_FILE` variables and
  `POSTGRES_INITDB_WALDIR` are not read.

### fws/mysql

Built with the vendor's compilation comment.

- **Entry:** arguments that are `mysqld` or start with `-` go to the
  server.
- **Environment read:** `MYSQL_ROOT_PASSWORD`, or
  `MYSQL_ALLOW_EMPTY_PASSWORD`, or `MYSQL_RANDOM_ROOT_PASSWORD` (logged as
  `GENERATED ROOT PASSWORD`), one of which an uninitialised container
  requires; `MYSQL_ROOT_HOST` (default `%`); `MYSQL_ONETIME_PASSWORD`;
  `MYSQL_DATABASE`; `MYSQL_USER` (not `root`) and `MYSQL_PASSWORD`.
- **Paths:** the official image's `/etc/my.cnf`, which includes
  `/etc/mysql/conf.d/*.cnf`; sockets `/var/run/mysqld/mysqld.sock` and
  `mysqlx.sock`; `secure-file-priv` `/var/lib/mysql-files`. The entry
  names the server's base, message, plugin, data and temporary
  directories on its command line, which override the configuration.
- **Initialisation:** `mysqld --initialize-insecure`, then the users and
  database, then `/docker-entrypoint-initdb.d/*.sql` and `*.sql.gz`, each
  sent to the server as one batch after `USE` of `MYSQL_DATABASE`, through
  a server with networking off.
- **Differs:** init scripts go to the server, not through the `mysql`
  client, so client commands such as `DELIMITER` do not work; `*.sh`
  scripts and `*_FILE` variables are not read.

### fws/mariadb

Built with the vendor's compilation comment.

- **Entry:** arguments that are `mariadbd`, `mysqld` or start with `-` go
  to the server.
- **Environment read:** each under its `MARIADB_` name or its `MYSQL_`
  one: `ROOT_PASSWORD`, `ALLOW_EMPTY_ROOT_PASSWORD`
  (`MYSQL_ALLOW_EMPTY_PASSWORD`), `RANDOM_ROOT_PASSWORD`, `ROOT_HOST`
  (default `%`), `DATABASE`, `USER`, `PASSWORD`.
- **Paths:** the official image's `/etc/mysql/my.cnf`, which names the
  socket `/run/mysqld/mysqld.sock` and includes
  `/etc/mysql/mariadb.conf.d/` and `/etc/mysql/conf.d/`. The entry names
  the server's base, data, message, plugin and temporary directories,
  socket and pid file on its command line, which override the
  configuration; the socket by its container path.
- **Initialisation:** the system tables from the server's own scripts
  through `mariadbd --bootstrap`, as `mariadb-install-db` would feed them;
  then anonymous users are dropped, the users and database made, and
  `/docker-entrypoint-initdb.d/*.sql` run after `USE` of the database.
- **Differs:** the server runs with `--skip-name-resolve`. Only `*.sql`
  init scripts run (no `*.sql.gz` or `*.sh`), and `*_FILE` variables are
  not read.

### fws/mongo

- **Entry:** `mongod` and `mongos` run as `mongodb`.
- **Env:** `PATH=/usr/local/bin:/bin`, `TZ=UTC`, `HOME=/data/db`.
- **Environment read:** `MONGO_INITDB_ROOT_USERNAME` and
  `MONGO_INITDB_ROOT_PASSWORD`, both or neither, or their `_FILE` forms;
  `MONGO_INITDB_DATABASE` (default `test`) for `*.js` scripts. Every
  `MONGO_INITDB_` variable is unset before `mongod` starts.
- **Initialisation:** with a root user or init scripts and an empty data
  directory, a `mongod` on `127.0.0.1` alone, without authentication,
  creates the root user and runs `/docker-entrypoint-initdb.d/*.sh`
  (sourced by `bash`) and `*.js` (through `mongosh`); then `mongod` starts
  with `--auth` where a root user was made.
- **Contents:** `mongosh`, and `bash`, `openssl`, coreutils, findutils
  and grep for scripts.
- **Differs:** `mongod` binds every address (`--bind_ip_all`) unless its
  arguments or configuration name addresses; the setup server stops on
  `SIGTERM`, as `mongod --shutdown` is Linux's alone.

### fws/redis

- **Entry:** a `.conf` file as the first argument also runs
  `redis-server` with it. `redis-server` runs under umask 0077, owning its
  working directory, with protected mode off unless a configuration file
  given first sets `protected-mode`, as the official entrypoint does.

### fws/valkey

- **Entry:** as `fws/redis`'s, for `valkey-server`.

### fws/memcached

Nothing beyond the [table](#configuration-at-a-glance) and the
[shared rules](#what-every-image-shares).

### fws/etcd

No entry program.

- **Env:** `PATH=/usr/local/bin:/bin`, `TZ=UTC`.
- **Contents:** `etcd`, `etcdctl` and `etcdutl` in `/usr/local/bin`;
  directories `/var/etcd` and `/var/lib/etcd`.
- **Differs:** a shell and `nc` where upstream's image is distroless. As
  upstream, etcd listens on `localhost` unless `--listen-client-urls` and
  `--advertise-client-urls` say otherwise.

### fws/neo4j

- **Entry:** `neo4j` runs the server that `neo4j console --dry-run`
  prints, as `neo4j`; `dump-config` copies the configuration to a mounted
  `/conf`; any other command runs as given after the configuration is
  written.
- **Env:** `PATH` led by `/var/lib/neo4j/bin`, `TZ=UTC`,
  `NEO4J_HOME=/var/lib/neo4j`, `NEO4J_EDITION=community`, `LANG=C.UTF-8`.
- **Environment read:**
  - `NEO4J_AUTH` (`neo4j/<password>` or `none`) and `NEO4J_AUTH_PATH`;
  - `NEO4J_PLUGINS` (a JSON list) and its old name `NEO4JLABS_PLUGINS`;
  - every other `NEO4J_<setting>`, and its `_FILE` form, written into
    `/var/lib/neo4j/conf/neo4j.conf` with `_` as a dot and `__` as an
    underscore (`NEO4J_server_memory_heap_max__size` becomes
    `server.memory.heap.max_size`; `apoc.*` settings go into
    `apoc.conf`);
  - the 4.x names `NEO4J_dbms_tx__log_rotation_retention__policy`,
    `NEO4J_dbms_memory_pagecache_size` and
    `NEO4J_dbms_default__listen__address`;
  - `EXTENSION_SCRIPT`, `EXTENDED_CONF`, `NEO4J_DEBUG`.
- **Paths:** a mounted `/conf` replaces the configuration, `/ssl` becomes
  the certificates directory, and `/plugins`, `/import`, `/logs` and
  `/licenses` become the server's directories. Defaults
  `server.memory.pagecache.size=512M` and
  `server.default_listen_address=0.0.0.0` where the configuration sets
  neither. Plugins come from the image's files where
  `/startup/neo4j-plugins.json` locates one, else from the jar its
  versions list names for this Neo4j.
- **Differs:** Enterprise Edition is absent, so its license variable
  applies to nothing here.

### fws/clickhouse

- **Entry:** `/entrypoint.sh` is the official image's own script at the
  release, with its variables: `CLICKHOUSE_USER`, `CLICKHOUSE_PASSWORD`,
  `CLICKHOUSE_DB` and the rest it reads, and `/docker-entrypoint-initdb.d`.
- **Env:** `PATH=/usr/bin:/bin`, `LANG=en_US.UTF-8`, `TZ=UTC`,
  `CLICKHOUSE_CONFIG=/etc/clickhouse-server/config.xml`.
- **Paths:** the server configuration the release's packages install and
  the image's `docker_related_config.xml`, in `/etc/clickhouse-server`;
  logs directory `/var/log/clickhouse-server`; Debian's time zones in
  `/usr/share/zoneinfo`. `bash`, coreutils, grep, gzip and wget serve the
  script.

### fws/influxdb

- **Entry:** `/entrypoint.sh` is a Go program doing what the official
  script does. `influxd`, `run` or options run the server.
- **Env:** `PATH=/usr/local/bin:/usr/bin:/bin`, no `TZ`, and the defaults
  of the variables below that have one.
- **Environment read:**
  - `DOCKER_INFLUXDB_INIT_MODE` (`setup` or `upgrade`) and
    `DOCKER_INFLUXDB_INIT_USERNAME`, `_PASSWORD`, `_ORG`, `_BUCKET`,
    `_RETENTION`, `_ADMIN_TOKEN` (and the `_FILE` forms of the username,
    password and token), `_UPGRADE_V1_CONFIG`, `_UPGRADE_V1_DIR`,
    `_CLI_CONFIG_NAME` (default `default`);
  - `INFLUXD_CONFIG_PATH`, and the `INFLUXD_` forms of `bolt-path`,
    `engine-path`, `log-level`, `tls-key`, `tls-cert` and
    `http-bind-address`;
  - `INFLUXD_INIT_PORT` (default 9999) and `INFLUXD_INIT_PING_ATTEMPTS`
    (default 600) for the temporary setup server;
  - `INFLUX_CONFIGS_PATH` (default `/etc/influxdb2/influx-configs`).
- **Paths:** the configuration is `INFLUXD_CONFIG_PATH`, else the first of
  `/etc/influxdb2/config.json`, `.toml`, `.yaml` and `.yml`, else
  `/etc/defaults/influxdb2/config.yml` (bolt and engine paths under
  `/var/lib/influxdb2`); executable `*.sh` scripts in
  `/docker-entrypoint-initdb.d` run against the setup server.
- **Differs:** the setup server counts as up once `/ready` answers too,
  not only `influx ping` (`/health`), which answers while influxd's
  migrations still run and its API answers 503; a failed setup removes
  the half-made database so the next start sets up again, as the
  official script does.

### fws/opensearch

- **Entry:** the official 3.x script, whose variables apply: dotted names
  such as `discovery.type` become settings,
  `OPENSEARCH_INITIAL_ADMIN_PASSWORD` sets the demo admin's password, and
  `DISABLE_INSTALL_DEMO_CONFIG` and `DISABLE_SECURITY_PLUGIN` turn those
  parts off.
- **Env:** `PATH` with the JDK's and OpenSearch's `bin`, no `TZ`,
  `JAVA_HOME=/usr/share/opensearch/jdk`, and the official
  image's `LD_LIBRARY_PATH`, which names the k-NN and neural-search
  plugins' directories this image does not have.
- **Differs:** the minimal distribution with the security plugin alone,
  without k-NN and ML Commons, whose native libraries are built for Linux;
  nixpkgs' headless JRE at the bundled JDK's path; the one-time setup ran
  at build time. With security on, as by default, REST serves HTTPS.

### fws/qdrant

- **Command:** Qdrant's own `entrypoint.sh`; there is no entrypoint, so a
  command replaces it.
- **Env:** `PATH=/usr/bin:/bin`, `TZ=Etc/UTC`, `RUN_MODE=production`;
  `QDRANT__` variables override `/qdrant/config`, and the script reads
  `QDRANT_ALLOW_RECOVERY_MODE`.
- **Paths:** the binary at `/qdrant/qdrant`, the configuration in
  `/qdrant/config`, the web UI with the API's OpenAPI document in
  `/qdrant/static`; storage and snapshots in `/qdrant`. REST and the
  dashboard on 6333, gRPC on 6334.

### fws/meilisearch

- **Env:** `PATH=/usr/bin:/bin`, `TZ=UTC`, `MEILI_HTTP_ADDR=0.0.0.0:7700`,
  `MEILI_SERVER_PROVIDER=docker`; other `MEILI_` variables, such as
  `MEILI_MASTER_KEY`, are Meilisearch's own.
- **Paths:** `/meilisearch` links to the binary. The spec declares no
  volume.

### fws/dynamodb-local

- **Entry:** runs `java -jar DynamoDBLocal.jar -port 8000` with its native
  libraries and `/tmp` as Java's temporary directory, and its arguments
  after them (default `-sharedDb -dbPath /home/dynamodblocal/data`).
- **Env:** `DYNAMODB_HOME` at the package.
- **Paths:** `DynamoDBLocal.jar` and `DynamoDBLocal_lib` are linked into
  the working directory, so an entrypoint of `java` and a command of
  `-jar DynamoDBLocal.jar ...`, as Testcontainers' module runs them, work.
- **Differs:** the port is always 8000; a `-port` argument is passed after
  it.

### fws/seaweedfs

- **Entry:** sets `GODEBUG=fips140=on` (added to any `GODEBUG` given),
  runs as `seaweed` owning `/data`, and gives each subcommand the official
  script's defaults, all with `-logtostderr=true`:

  | Subcommand | Defaults |
  |---|---|
  | `mini` (S3 on 8333, WebDAV, the admin UI) | `-dir=/data`, unless given |
  | `server` | `-dir=/data -volume.max=0 -master.volumeSizeLimitMB=1024` (no `-volume.max` where given) |
  | `master` | `-mdir=/data -volumeSizeLimitMB=1024` |
  | `volume` | `-dir=/data -max=0` (no `-max` where given) |
  | `filer` | none |
  | `s3` | `S3_DOMAIN_NAME`, `S3_KEY_FILE`, `S3_CERT_FILE` |
  | `shell` | `SHELL_CLUSTER`, `SHELL_FILER`, `SHELL_FILER_GROUP`, `SHELL_MASTER`, `SHELL_OPTIONS`; its arguments are the shell's input |

  Any other subcommand goes to `weed` as given.
- **Paths:** `/usr/bin/weed`; `/etc/seaweedfs/filer.toml` keeps the filer
  in LevelDB at `/data/filerldb2`.
- **Requires:** a network with a subnet where SeaweedFS advertises an
  address ([LIMITATIONS](../LIMITATIONS.md#networking)).

### fws/kafka

- **Command:** `/etc/confluent/docker/run`; its `NAME=VALUE` arguments set
  variables first. It runs `configure`, then `ensure`, then `launch`, as
  Confluent's does; `TRACE=true` traces them.
- **Env:** `PATH=/usr/bin:/bin`, `TZ=UTC`, and defaults for one KRaft
  broker and controller: `CLUSTER_ID=4L6g3nShT-eMCtK--X86sw`,
  `KAFKA_NODE_ID=1`, `KAFKA_PROCESS_ROLES=broker,controller`,
  `KAFKA_LISTENERS=PLAINTEXT://0.0.0.0:9092,CONTROLLER://0.0.0.0:9093`,
  `KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://localhost:9092`,
  `KAFKA_LISTENER_SECURITY_PROTOCOL_MAP`,
  `KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER`,
  `KAFKA_CONTROLLER_QUORUM_VOTERS=1@localhost:9093`,
  `KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS=0`, and replication factors and
  minimum in-sync replicas of 1.
- **Environment read:**
  - every `KAFKA_` variable becomes a property in
    `/etc/kafka/kafka.properties` (`KAFKA_ADVERTISED_LISTENERS` becomes
    `advertised.listeners`); `KAFKA_LISTENERS`, where unset, is the
    advertised listeners on `0.0.0.0`; `KAFKA_LOG_DIRS` defaults to
    `/var/lib/kafka/data`;
  - `KAFKA_LOG4J_ROOT_LOGLEVEL` (default `INFO`) and `KAFKA_LOG4J_LOGGERS`
    (`name=LEVEL,...`) set the broker's log on standard output,
    `KAFKA_TOOLS_LOG4J_LOGLEVEL` (default `WARN`) the tools' on standard
    error, and `KAFKA_LOG4J_OPTS` replaces either.
- **Paths:** Kafka's tools in `/usr/bin` without their `.sh`
  (`kafka-topics`), and the `ub` utility the scripts run.
- **Differs:** Apache Kafka, not Confluent Platform: no REST Proxy or other
  Confluent components; `ensure` formats the log directories with
  `kafka-storage format --ignore-formatted`.

### fws/rabbitmq

- **Entry:** runs `rabbitmq-server` alone, with the arguments that follow
  it in the command; any other command fails with `unknown command`.
- **Env:** `LANG=C.UTF-8`. `RABBITMQ_DEFAULT_USER` and
  `RABBITMQ_DEFAULT_PASS` are RabbitMQ's own. Where unset, the entry sets
  `RABBITMQ_NODENAME=rabbit@localhost`, `RABBITMQ_MNESIA_BASE` and
  `RABBITMQ_LOG_BASE` under `/var/lib/rabbitmq`, `RABBITMQ_LOGS=-` (the log
  on standard output), `RABBITMQ_CONFIG_FILE=/etc/rabbitmq/rabbitmq`,
  `RABBITMQ_ADVANCED_CONFIG_FILE=/etc/rabbitmq/advanced.config` and
  `RABBITMQ_ENABLED_PLUGINS_FILE=/etc/rabbitmq/enabled_plugins`, which it
  writes as `[].` (no plugins) if absent; `HOME` is always
  `/var/lib/rabbitmq`.
- **Ports:** 5672 is AMQP, 4369 the Erlang port mapper, 25672 Erlang
  distribution.

### fws/nats

No entry program. `/nats-server.conf` is the official image's: clients on
4222, monitoring on 8222, cluster `my_cluster` on 6222 with route
authorization and no routes.

### fws/mailpit

No entry program. Its arguments and `MP_` variables configure `/mailpit`;
SMTP is on 1025, POP3 on 1110, the web UI and API on 8025.

### fws/consul

- **Entry:** an option, `version` or a command `consul --help` lists runs
  `consul`; `agent` gets `-data-dir=/consul/data
  -config-dir=/consul/config` and the bind and client addresses below;
  `consul` runs as `consul` unless `CONSUL_DISABLE_PERM_MGMT` is set.
- **Environment read:** `CONSUL_LOCAL_CONFIG`, written to
  `/consul/config/local.json`; `CONSUL_BIND_INTERFACE` and
  `CONSUL_CLIENT_INTERFACE`, whose first IPv4 address becomes `-bind` and
  `-client` (the interfaces are the presented ones: loopback and `eth0`);
  `CONSUL_DISABLE_PERM_MGMT`.
- **Ports:** 8500 is HTTP, 8600 DNS.

### fws/vault

- **Entry:** `server` gets `-config=/vault/config`,
  `-dev-root-token-id=$VAULT_DEV_ROOT_TOKEN_ID` and `-dev-listen-address`
  (`$VAULT_DEV_LISTEN_ADDRESS`, default `0.0.0.0:8200`); an option,
  `version` or a command `vault --help` lists runs `vault`, as `vault`.
- **Environment read:** `VAULT_DEV_ROOT_TOKEN_ID`,
  `VAULT_DEV_LISTEN_ADDRESS`, `VAULT_LOCAL_CONFIG` (written to
  `/vault/config/local.json`), `VAULT_REDIRECT_INTERFACE` and
  `VAULT_CLUSTER_INTERFACE` (setting `VAULT_REDIRECT_ADDR` to
  `http://<address>:8200` and `VAULT_CLUSTER_ADDR` to
  `https://<address>:8201`), `SKIP_CHOWN`.
- **Differs:** macOS has no file capabilities, so Vault gets no `IPC_LOCK`
  capability and `SKIP_SETCAP` changes nothing; Vault locks memory as it
  is allowed to.

### fws/gitea

- **Entry:** the first start writes `/data/gitea/conf/app.ini`; every
  start applies `GITEA__SECTION__KEY` variables to it, as
  `environment-to-ini` does (`DEFAULT` names the root section, `_0X2E_` a
  dot and `_0X2D_` a hyphen). `web` runs
  `gitea web --config /data/gitea/conf/app.ini --work-path /data/gitea` as
  `git`; any other command runs as a `gitea` subcommand with the same
  `--config` and `--work-path`.
- **Defaults written:** HTTP on 0.0.0.0:3000 with `ROOT_URL`
  `http://localhost:3000/`, the built-in SSH server on 22, LFS, SQLite at
  `/data/gitea/gitea.db`, repositories in `/data/git/repositories`, the
  log on the console, `INSTALL_LOCK=false` (the install page shows).
- **Differs:** `git` and `bash` (for repository hooks) are the image's;
  `USER_UID` and `USER_GID` are not read.

### fws/nginx

- **Entry:** renders `/etc/nginx/templates/*.template` into
  `/etc/nginx/conf.d`, substituting `$NAME` and `${NAME}` where the
  variable is set, so nginx's own variables (`$host`, `$uri`) reach nginx.
  It runs nginx with a main configuration of its own: one worker process,
  256 worker connections, the error log on standard error, the access log
  on standard output, temporary paths under `/var/lib/nginx`,
  `/etc/nginx/conf.d/*.conf` included, and, where `conf.d` holds no
  `.conf`, a default server on port 80 serving `/usr/share/nginx/html`. A
  file at `/etc/nginx/nginx.conf` replaces that main configuration.
  Arguments after `nginx` go to nginx (`nginx -T`), which runs in the
  foreground with `-g 'daemon off;'` unless they give `-g` themselves.
  Stop signal `SIGQUIT`.
- **Differs:** `NGINX_ENVSUBST_*` variables and `/docker-entrypoint.d`
  scripts are not read. A command other than `nginx` fails with `unknown
  command`.

### fws/toxiproxy

No entry program. `Env` is `LOG_LEVEL=info` alone, with no `PATH` or
`TZ`.

### fws/dind

- **Entry:** `dockerd-entrypoint.sh`, also at `docker-entrypoint.sh`,
  where it does what the CLI image's script does. With no arguments or
  options alone, it runs `dockerd` on `unix:///var/run/docker.sock` (or
  `DOCKER_HOST`'s `unix://` socket) and TCP: with `DOCKER_TLS_CERTDIR`
  set, it generates or keeps a CA and makes server and client
  certificates under it (`DOCKER_TLS_SAN` adds names), and serves 2376
  with `--tlsverify`; with it empty, 2375 without TLS. Any other command
  runs with `DOCKER_HOST` set for the daemon, through the `docker` CLI when
  it names a docker command.
- **Env:** `DOCKER_TLS_CERTDIR=/certs`, Debian's full `PATH`, no `TZ`.
- **Requires:** the container MUST run `--privileged`: its `dockerd`
  serves the API of an engine fwsd nests in the container, whose socket
  `FWS_ENGINE` names. That `dockerd` takes `-H`/`--host`, `--tls`,
  `--tlsverify`, `--tlscacert`, `--tlscert`, `--tlskey`, `-D`/`--debug` and
  `-p`/`--pidfile`, and refuses any other flag.
- **Contents:** the `docker` CLI in `/usr/local/bin` with the buildx and
  Compose plugins in `/usr/local/libexec/docker/cli-plugins`, and the
  `podman` client; the socket serves Podman's API too.
- **Differs:** no iptables or rootlesskit steps; a non-root start fails as
  the official rootless check does.

### fws/ryuk

Built from its release's commit with `fws-mkimage` alone: `/bin/ryuk` and
`/bin/nc`, no shell and no `/etc/passwd`. Ryuk reads its own `RYUK_`
variables.

### fws/toolbox

`/toolbox` alone: no shell, `nc` or `/etc/passwd`. `serve` is an HTTP
counter backed by its stack's Redis on port 8080; `registry ADDR` serves an
image registry that keeps what is pushed to it in memory, as a kind
cluster's local registry; the other subcommands are probes that exit 0
where the system allowed an operation and 1 where it refused.

### fws/kube-apiserver, fws/kube-controller-manager, fws/kube-scheduler, fws/kubectl

Built for macOS with cgo off.

- **Entry:** there is no command: the container's command is the binary
  and its flags (`kube-apiserver --etcd-servers=...`), with go-runner's
  own `--log-file` and `--also-stdout` before it. The binary is in
  `/usr/local/bin`.
- **Env:** Debian's full `PATH`, `SSL_CERT_FILE` at the CA bundle, no
  `TZ`.
- **Ports:** 6443 in `fws/kube-apiserver`, 10257 in
  `fws/kube-controller-manager`, 10259 in `fws/kube-scheduler`.
- **Requires:** the API server advertises an address of its interfaces,
  which a network with a subnet of its own gives
  ([LIMITATIONS](../LIMITATIONS.md#networking)).
- **Differs:** a shell and `nc` where upstream's images are distroless; no
  kube-proxy or CoreDNS image.

### fws/kubelet

The kubelet with its darwin parts
(`images/kubernetes/kubelet-darwin.patch`): the node's capacity and use
come from macOS's kernel, and there are no cgroups.

- **Env:** Debian's full `PATH`, `SSL_CERT_FILE`, no `TZ`.
- **Contents:** `/usr/local/bin/fws-kube-proxy` beside the kubelet, which
  keeps the node engine's services to the cluster's; directories
  `/etc/kubernetes/manifests`, `/var/lib/kubelet`, `/var/log/pods`.
- **Requires:** the container MUST run `--privileged`, and the kubelet
  MUST be given the engine nested in it as its runtime
  (`--container-runtime-endpoint=unix://$FWS_ENGINE`) and the flags of a
  node without cgroups:
  `--cgroups-per-qos=false --enforce-node-allocatable= --fail-swap-on=false`.

### fws/kind-node

- **Entry:** `/usr/local/bin/entrypoint` does what systemd and its units
  do in kind's node: it tells kind the node is up, loads the control
  plane's images (`/kind/images/*.tar`, named in `/kind/images.txt`) into
  the node's engine under the names kubeadm gives them, and keeps the
  kubelet running with `fws-kube-proxy` beside it.
- **Env:** Debian's full `PATH`, `SSL_CERT_FILE`, no `TZ`.
- **Requires:** the container MUST run `--privileged`, as kind's nodes
  are; without it the entry program exits with `the node needs its own
  engine`.
- **Contents:** `kubeadm` (the entry program, running upstream's at
  `/usr/local/libexec/fws/kubeadm` without the kube-proxy and CoreDNS
  addons), `kubectl`, `kubelet`, `fws-kube-proxy`; stand-ins for `cp`
  (copying standard input itself), `ctr`, `containerd` and `journalctl`;
  upstream's `crictl` against the node engine's CRI; `/kind/version` and
  `/kind/manifests`; coreutils, GNU tar and bash, which is `/bin/sh`.
- **Differs:** no containerd or systemd: their commands are the stand-ins
  above.

### fws/k3s

From `fws/kind-node`'s parts.

- **Entry:** `server` brings up a single-node cluster with kubeadm on the
  node's address and writes k3s's kubeconfig; `k3s kubectl` (with
  `KUBECONFIG` defaulting to it), `k3s ctr`, `k3s crictl` and
  `k3s --version` run against it; `k3s agent` and other subcommands are
  refused.
- **Env:** Debian's full `PATH`, `SSL_CERT_FILE`, no `TZ`.
- **Flags and variables read:** `--node-name` (`K3S_NODE_NAME`, default
  the hostname), `--tls-san`, `--cluster-cidr` (default `10.42.0.0/16`),
  `--service-cidr` (default `10.43.0.0/16`), `--write-kubeconfig`/`-o`
  (`K3S_KUBECONFIG_OUTPUT`, default `/etc/rancher/k3s/k3s.yaml`),
  `--write-kubeconfig-mode` (`K3S_KUBECONFIG_MODE`, default `0600`),
  `--https-listen-port`, which MUST be 6443, and `--cluster-init`, which
  the single server already is. `--disable` takes the components fws/k3s
  does not run (`traefik`, `servicelb`, `metrics-server`, `runtimes`,
  `helm-controller`), as Testcontainers' `--disable=traefik` names one,
  and `local-storage`, which leaves out the `local-path` StorageClass.
- **Refused:** any other `k3s server` flag, and `--disable` of any other
  component (`coredns`), fail the start with an error naming the flag.
- **Requires:** the container MUST run `--privileged`, on a network with a
  subnet (the default bridge network has one).

### fws/pause

Kubernetes' `pause.c`, built with clang against libSystem. No
environment.
