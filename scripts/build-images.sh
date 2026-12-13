#!/usr/bin/env bash
# Build the darwin image archives of the catalog into $1.
# Needs macOS (install_name_tool, codesign) and Nix.
#
# build-images.sh --prebuilt-derivations GROUP prints the derivations of a
# group of the packages Nix builds from source that no binary cache holds
# (the database servers of images/servers.nix, the catalog's packages
# images/catalog builds), and build-images.sh --prebuilt GROUP builds them
# and prints their outputs, so CI can build the groups side by side and
# keep them between runs.
#
# build-images.sh --inputs prints the files the build reads: this script,
# images/, and the Go sources of every package it compiles, so CI can key
# the archives on their content, and build-images.sh --mkimage-digest the
# digest of the fws-mkimage it builds, which CI keys an earlier catalog on.
set -euo pipefail

# nixpkgs-26.05-darwin as of 2026-11-19, pinned, so a rebuild makes the
# same images. That branch, not nixos-26.05, advances once Hydra has built
# and cached its darwin packages: a nixos-26.05 commit can name darwin
# builds no cache holds yet, which the images job would compile for hours.
nixpkgs=${NIXPKGS:-github:NixOS/nixpkgs/31cff629c6323a1a6ab22977bc497cedae34a548}
# nixpkgs-unstable as of 2026-11-21, pinned, whose packages and recipes give
# the catalog the upstream releases nixpkgs-26.05 lags behind
# (images/catalog).
unstable=${NIXPKGS_UNSTABLE:-github:NixOS/nixpkgs/9996594bd38077de6a018ec17453ba3d99182787}
here=$(cd "$(dirname "$0")/.." && pwd)
# A runner's resolver drops a lookup now and then, and Nix retries a
# download within a fraction of a second, so a failure to reach a cache is
# tried again after a pause; any other failure, such as a build's, is not.
# A Nix that finds no network as it starts skips the binary cache and
# builds from source what Hydra built, down to the bootstrap tools, whose
# sources' mirrors move: that run is tried again too, once the network is
# back, so that it substitutes from the cache again.
# A CI runner's store has lost a file the database still lists, a
# derivation once, which evaluation takes as written and then fails to
# read: a build that says so is tried again with --repair, which writes
# missing derivations anew and rebuilds or fetches missing outputs.
retry_net() {
  local err attempt repair=()
  err=$(mktemp)
  for attempt in 1 2 3; do
    # stderr goes on to the log through tee as it comes, and into err, which
    # the pipeline has finished writing once it ends; stdout, the outputs'
    # paths, goes to the caller.
    # With pipefail, the pipeline fails as the command does.
    if { "$@" ${repair[@]+"${repair[@]}"} 2>&1 1>&3 3>&- | tee "$err" >&2; } 3>&1; then
      rm -f "$err"
      return 0
    fi
    if [ "$attempt" -lt 3 ] && [ "${#repair[@]}" -eq 0 ] && [ "${4:-}" = build ] &&
      grep -qE "store path '[^']*' does not exist|is not a valid store path" "$err"; then
      echo "retrying with --repair after the store lost a path: $*" >&2
      repair=(--repair)
      continue
    fi
    if [ "$attempt" -lt 3 ] && grep -qE "Could not resolve host|unable to download|Connection reset|timed out|you don't have Internet access|cannot download .* from any mirror" "$err"; then
      echo "retrying after a network failure: $*" >&2
      sleep $((attempt * 15))
      continue
    fi
    rm -f "$err"
    return 1
  done
}
nix=(retry_net nix --extra-experimental-features 'nix-command flakes')
servers=(--impure -f "$here/images/servers.nix" --argstr nixpkgs "$nixpkgs")
catalog=(--impure -f "$here/images/catalog" --argstr unstable "$unstable")
# A binary the build makes is an input of the images that carry it, and
# fws-mkimage, which hashes itself, of every image (fws-mkimage -reuse):
# Go stamps a build in a git checkout with its commit, and the build's
# directory into its file names, so every commit made every image anew
# and no earlier archive was ever kept. A build here is the same for the
# same sources.
export GOFLAGS="-buildvcs=false -trimpath"
case "${1:-}" in
--mkimage-digest)
  # The digest of fws-mkimage as the build makes it, which CI keys the
  # earlier catalog it restores on: one that another fws-mkimage made has
  # no archive this build keeps, and would only fill the disk.
  cd "$here"
  d=$(mktemp -d)
  go build -o "$d/fws-mkimage" ./cmd/fws-mkimage
  shasum -a 256 "$d/fws-mkimage" | cut -d' ' -f1
  rm -rf "$d"
  exit
  ;;
--inputs)
  cd "$here"
  {
    echo scripts/build-images.sh
    echo go.mod
    echo go.sum
    git ls-files images
    # The module's own packages, file by file; go.sum pins the rest. The
    # template's $d is Go's, not the shell's.
    # shellcheck disable=SC2016
    GOOS=darwin GOARCH=arm64 go list -deps -f '{{if .Module}}{{if eq .Module.Path "github.com/e6qu/fun-with-sandboxes"}}{{$d := .Dir}}{{range .GoFiles}}{{$d}}/{{.}}
{{end}}{{range .CgoFiles}}{{$d}}/{{.}}
{{end}}{{range .CFiles}}{{$d}}/{{.}}
{{end}}{{range .HFiles}}{{$d}}/{{.}}
{{end}}{{range .SFiles}}{{$d}}/{{.}}
{{end}}{{range .EmbedFiles}}{{$d}}/{{.}}
{{end}}{{end}}{{end}}' ./cmd/fws-mkimage ./cmd/fws-kube-proxy ./images/... | sed "s|^$here/||"
  } | sort -u
  exit
  ;;
--prebuilt-derivations | --prebuilt)
  # The packages Nix builds from source that no binary cache holds, in
  # groups CI builds side by side and keeps (.github/workflows/ci.yml): the
  # database servers, the catalog's packages built at releases nixpkgs
  # lacks, Kubernetes and Consul.
  mode=$1
  case "${2:?usage: build-images.sh --prebuilt[-derivations] GROUP}" in
  mysql | mariadb) what=("${servers[@]}" "$2") ;;
  qdrant) what=("${catalog[@]}" qdrant) ;;
  meilisearch) what=("${catalog[@]}" meilisearch) ;;
  influxdb) what=("${catalog[@]}" influxdb2-server) ;;
  gitea) what=("${catalog[@]}" gitea gitea.data mailpit) ;;
  tools) what=("${catalog[@]}" podman seaweedfs toxiproxy docker-client docker-buildx docker-compose valkey rabbitmq-server) ;;
  # Kubernetes, its kubelet with the darwin patch, and etcd, built here at
  # their releases.
  kubernetes)
    what=(--impure --expr "map (f: import f { nixpkgs = \"$nixpkgs\"; }) [
      $here/images/kubernetes/kubernetes.nix $here/images/kubernetes/kubelet.nix
      $here/images/kubernetes/go-runner.nix $here/images/kubernetes/pause.nix $here/images/etcd/etcd.nix ]")
    ;;
  # Consul, which Hydra does not build under its licence.
  consul) what=(--impure "$nixpkgs#consul") ;;
  *) echo "no such group: $2" >&2; exit 1 ;;
  esac
  if [ "$mode" = --prebuilt ]; then
    # --keep-going: a failure names every package or source that fails.
    NIXPKGS_ALLOW_UNFREE=1 "${nix[@]}" build --keep-going --no-link --print-out-paths "${what[@]}"
  else
    NIXPKGS_ALLOW_UNFREE=1 "${nix[@]}" path-info --derivation "${what[@]}"
  fi
  exit
  ;;
esac
out=${1:?usage: build-images.sh OUTPUT_DIR | --inputs | --mkimage-digest | --prebuilt-derivations GROUP | --prebuilt GROUP}
build=$(mktemp -d)
trap 'rm -rf "$build"' EXIT
mkdir -p "$out"
# OUTPUT_DIR MAY hold an earlier catalog: fws-mkimage -reuse keeps each
# archive made from the same inputs, as the digest beside it records them,
# and rewrites that digest, so what this build neither made nor kept is
# older than this marker and goes at the end.
started="$build/started"
touch "$started"
cd "$here"

go build -o "$build/fws-mkimage" ./cmd/fws-mkimage
go build -o "$build/fws-kube-proxy" ./cmd/fws-kube-proxy
go build -o "$build/postgres-entry" ./images/postgres/entry
go build -o "$build/redis-entry" ./images/redis/entry
go build -o "$build/nginx-entry" ./images/nginx/entry
go build -o "$build/mariadb-entry" ./images/mariadb/entry
go build -o "$build/gitea-entry" ./images/gitea/entry
go build -o "$build/dynamodb-entry" ./images/dynamodb/entry
go build -o "$build/lambda-entrypoint" ./images/lambda/entry
go build -o "$build/rabbitmq-entry" ./images/rabbitmq/entry
go build -o "$build/playwright-entry" ./images/playwright/entry
go build -o "$build/toolbox" ./images/toolbox
go build -o "$build/mysql-entry" ./images/mysql/entry
go build -o "$build/valkey-entry" ./images/valkey/entry
go build -o "$build/seaweedfs-entry" ./images/seaweedfs/entry
go build -o "$build/memcached-entry" ./images/memcached/entry
go build -o "$build/nc" ./images/nc
go build -o "$build/busybox" ./images/busybox
go build -o "$build/tar" ./images/tar
go build -o "$build/consul-entry" ./images/consul/entry
go build -o "$build/vault-entry" ./images/vault/entry
go build -o "$build/mongo-entry" ./images/mongo/entry
go build -o "$build/ub" ./images/kafka/ub
go build -o "$build/neo4j-entry" ./images/neo4j/entry
go build -o "$build/influxdb-entry" ./images/influxdb/entry
go build -o "$build/dind-entry" ./images/dind/entry
go build -o "$build/dockerd" ./images/dind/dockerd

# output_with BINARY INSTALLABLE... builds INSTALLABLE and prints its
# output that holds bin/BINARY. Unfree packages, such as DynamoDB Local,
# build too.
output_with() {
  local bin=$1 p
  shift
  for p in $(NIXPKGS_ALLOW_UNFREE=1 "${nix[@]}" build --impure --no-link --print-out-paths "$@"); do
    if [ -x "$p/bin/$bin" ]; then
      echo "$p"
      return
    fi
  done
  echo "no output of $* holds bin/$bin" >&2
  exit 1
}

# pkg_with ATTR BINARY prints the output of nixpkgs' ATTR that holds
# bin/BINARY; server_with ATTR BINARY that of images/servers.nix's ATTR.
pkg_with() { output_with "$2" "$nixpkgs#$1"; }
server_with() { output_with "$2" "${servers[@]}" "$1"; }
# cat_with ATTR BINARY prints that of images/catalog's ATTR.
cat_with() { output_with "$2" "${catalog[@]}" "$1"; }
cat_out() { NIXPKGS_ALLOW_UNFREE=1 "${nix[@]}" build --no-link --print-out-paths "${catalog[@]}" "$1"; }

# The catalog's packages first, all of them, at once: those built here
# rather than substituted build side by side, and a failure names every
# package that fails, not only the first.
NIXPKGS_ALLOW_UNFREE=1 "${nix[@]}" build --impure --no-link --keep-going \
  --expr "builtins.attrValues (import $here/images/catalog { unstable = \"$unstable\"; })"

# Adoptium's JDKs next, side by side: their builds link the runtime image
# again and check it (images/eclipse-temurin/temurin.nix), and fail in
# minutes rather than after the hour of images built before Java's.
"${nix[@]}" build --impure --no-link --keep-going --expr \
  "map (major: import $here/images/eclipse-temurin/temurin.nix { nixpkgs = \"$nixpkgs\"; inherit major; }) [ \"17\" \"21\" \"25\" ]"

# Every catalog image carries a shell of its own at /bin/sh: the loader
# drops the container library from Apple's shells, and with it from what
# system(), popen() and package managers run through them.
dash=$(pkg_with dash dash)
# The network databases a C library reads, which Debian-based official
# images carry in netbase.
iana=$("${nix[@]}" build --no-link --print-out-paths "$nixpkgs#iana-etc")
# Mozilla's CA bundle, for the images that carry one.
cacert=$("${nix[@]}" build --no-link --print-out-paths "$nixpkgs#cacert")
closure() { nix-store -qR "$@" "$dash" | sort -u; }

# deps_of PATH... sets deps to the closure of PATH..., the paths themselves
# left out.
deps_of() {
  local p q skip
  deps=()
  while read -r p; do
    skip=
    for q in "$@"; do [ "$p" = "$q" ] && skip=1; done
    [ -n "$skip" ] || deps+=("$p")
  done < <(nix-store -qR "$@")
}
# /bin/nc answers the in-container port check Testcontainers runs, which
# reads /proc/net/tcp on Linux. These come before the image's own
# arguments, where a later -link or -file of the same path wins, so an
# image's /bin/sh=bash stands over the dash default.
# fws-mkimage stages each image's closure as clones of the store's files,
# which APFS makes only within a volume: its temporary files go on the
# store's volume where a directory there is writable, as CI makes
# /nix/var/fws-mkimage, and are copied elsewhere.
mkimage_tmp=${TMPDIR:-/tmp}
if [ -d /nix/var/fws-mkimage ] && [ -w /nix/var/fws-mkimage ]; then
  mkimage_tmp=/nix/var/fws-mkimage
fi
# A CI runner's disk has failed reads of a store file with EILSEQ, a file
# that earlier images had read, and lost a file of a store path fetched an
# hour before, which its directory still listed: an image whose read of the
# store fails so is made again once Nix has fetched those store paths anew,
# or built them where no cache holds them, up to twice. That is a build in
# repair mode, which the daemon does for a trusted user, as CI's runner is:
# nix-store --repair-path is not an operation the daemon has.
mkimage() {
  local err attempt paths
  err=$(mktemp)
  for attempt in 1 2 3; do
    if { TMPDIR=$mkimage_tmp "$build/fws-mkimage" -reuse -pkg "$dash" -link /bin/sh=dash -file "/bin/nc=$build/nc" \
      -file "/etc/services=$iana/etc/services" -file "/etc/protocols=$iana/etc/protocols" "$@" \
      2>&1 1>&3 3>&- | tee "$err" >&2; } 3>&1; then
      rm -f "$err"
      return 0
    fi
    paths=$(grep -E 'illegal byte sequence|no such file or directory' "$err" |
      grep -oE '/nix/store/[0-9a-z]{32}-[^/:; ]+' | sort -u || true)
    if [ "$attempt" -lt 3 ] && [ -n "$paths" ]; then
      echo "fetching anew the store paths a read failed in, then making the image again: ${paths//$'\n'/ }" >&2
      # shellcheck disable=SC2086 # one store path a word
      if nix-store --realise --repair $paths >&2; then
        continue
      fi
    fi
    rm -f "$err"
    return 1
  done
}

# accounts NAME [USER UID GID HOME]... writes the /etc/passwd and
# /etc/group of image NAME, which hold root, nobody and the users the
# official image has, and sets acct to the -file arguments that add them
# and the -own arguments that give each user its home, as the official
# image's useradd makes it; /nonexistent stays absent, as its name says.
accounts() {
  local d="$build/etc-$1"
  shift
  mkdir -p "$d"
  printf 'root:x:0:0:root:/root:/bin/sh\nnobody:x:65534:65534:nobody:/nonexistent:/bin/false\n' > "$d/passwd"
  printf 'root:x:0:\nnobody:x:65534:\n' > "$d/group"
  acct=(-file "/etc/passwd=$d/passwd" -file "/etc/group=$d/group")
  while [ $# -ge 4 ]; do
    printf '%s:x:%s:%s::%s:/bin/sh\n' "$1" "$2" "$3" "$4" >> "$d/passwd"
    printf '%s:x:%s:\n' "$1" "$3" >> "$d/group"
    if [ "$4" != /nonexistent ]; then
      acct+=(-own "$4=$2:$3")
    fi
    shift 4
  done
}

# The commands fws/busybox carries, as separate programs from the GNU tools
# and others nixpkgs builds for darwin, and fws/base's, which add bash,
# curl, git, jq and less: the userland of the images built FROM, whose
# builds' Makefiles and scripts run them.
busybox_pkgs=()
for p in coreutils:ls findutils:find diffutils:diff gnugrep:grep gnused:sed gawk:awk libarchive:bsdtar gzip:gzip \
  bzip2:bzip2 xz:xz unzip:unzip wget:wget which:which; do
  busybox_pkgs+=("$(pkg_with "${p%%:*}" "${p#*:}")")
done
base_pkgs=("${busybox_pkgs[@]}")
for p in bash:bash curl:curl git:git jq:jq less:less; do
  base_pkgs+=("$(pkg_with "${p%%:*}" "${p#*:}")")
done

# A C and C++ toolchain for darwin, as the official node and rust images'
# build-essential gives node-gyp, the cc crate and rustc's linker: the
# compiler nixpkgs' stdenv builds with (clang, with ld64 and the macOS SDK
# behind nixpkgs' wrappers), cctools' libtool, lipo and otool, and GNU
# make. The wrappers are bash scripts, run by the image's /bin/bash, which
# name the compiler, the linker and the SDK by store path, as the container
# library finds them in the root. gcc and g++ name clang, as macOS's do, for
# Makefiles that take make's default CXX, such as gyp's. dsymutil, LLVM's,
# from the bintools behind the wrappers, is on PATH as Xcode's tools put it:
# Go's linker runs it after each link through clang, as cgo's are, and
# fails without it.
cc=$(pkg_with stdenv.cc clang)
bintools=$(pkg_with stdenv.cc.bintools.bintools dsymutil)
cctools=$(pkg_with cctools lipo)
gnumake=$(pkg_with gnumake make)
# The SDK is nixpkgs' with what nixpkgs removes from Apple's put back
# (images/macos-sdk.nix), so that -lresolv, -lz and the like link against
# macOS's own libraries. The wrappers take it from DEVELOPER_DIR_ and their
# target, which the image sets, and fall back to nixpkgs' otherwise; SDKROOT
# names it for the tools that ask xcrun, absent here, for one otherwise:
# rustc warns at each link.
sdk=$("${nix[@]}" build --impure --no-link --print-out-paths -f images/macos-sdk.nix --argstr nixpkgs "$nixpkgs")
sdkroot=$sdk/Platforms/MacOSX.platform/Developer/SDKs/MacOSX.sdk
developer_dir=$(grep -o 'DEVELOPER_DIR_[A-Za-z0-9_]*' "$cc/nix-support/darwin-sdk-setup.bash" | sort -u)
if ! [[ $developer_dir =~ ^DEVELOPER_DIR_[A-Za-z0-9_]+$ ]]; then
  echo "the wrappers' SDK variable is not one name: $developer_dir" >&2
  exit 1
fi
toolchain_args=(-pkg "$cctools" -pkg "$gnumake" -pkg "$cc" -link "/bin/gcc=clang" -link "/bin/g++=clang++"
  -link "/bin/dsymutil=..$bintools/bin/dsymutil"
  -env "SDKROOT=$sdkroot" -env "$developer_dir=$sdk")

for v in 16 18; do
  pg=$(pkg_with "postgresql_$v" postgres)
  closure "$pg" > "$build/pg$v.closure"
  accounts postgres postgres 999 999 /var/lib/postgresql
  mkimage "${acct[@]}" -spec images/postgres/image.json -tag "fws/postgres:$v" -closure "$build/pg$v.closure" -pkg "$pg" \
    -file "/entry=$build/postgres-entry" -out "$out/postgres-$v.tar"
done

redis=$(cat_with redis redis-server)
closure "$redis" > "$build/redis.closure"
accounts redis redis 999 999 /data
mkimage "${acct[@]}" -spec images/redis/image.json -closure "$build/redis.closure" -pkg "$redis" \
  -file "/entry=$build/redis-entry" -out "$out/redis.tar"

nginx=$(cat_with nginx nginx)
closure "$nginx" > "$build/nginx.closure"
accounts nginx nginx 101 101 /nonexistent
mkimage "${acct[@]}" -spec images/nginx/image.json -closure "$build/nginx.closure" -pkg "$nginx" \
  -file "/entry=$build/nginx-entry" -file "/usr/share/nginx/html/index.html=$nginx/html/index.html" \
  -link "/etc/nginx/mime.types=../..$nginx/conf/mime.types" -out "$out/nginx.tar"

mariadb=$(server_with mariadb mariadbd)
closure "$mariadb" > "$build/mariadb.closure"
accounts mariadb mysql 999 999 /var/lib/mysql
mkimage "${acct[@]}" -spec images/mariadb/image.json -closure "$build/mariadb.closure" -pkg "$mariadb" \
  -file "/entry=$build/mariadb-entry" -file "/etc/mysql/my.cnf=images/mariadb/my.cnf" -out "$out/mariadb.tar"

mysql=$(server_with mysql mysqld)
closure "$mysql" > "$build/mysql.closure"
accounts mysql mysql 999 999 /var/lib/mysql
mkimage "${acct[@]}" -spec images/mysql/image.json -closure "$build/mysql.closure" -pkg "$mysql" \
  -file "/entry=$build/mysql-entry" -file "/etc/my.cnf=images/mysql/my.cnf" -out "$out/mysql.tar"

valkey=$(cat_with valkey valkey-server)
closure "$valkey" > "$build/valkey.closure"
accounts valkey valkey 999 999 /data
mkimage "${acct[@]}" -spec images/valkey/image.json -closure "$build/valkey.closure" -pkg "$valkey" \
  -file "/entry=$build/valkey-entry" -out "$out/valkey.tar"

memcached=$(pkg_with memcached memcached)
closure "$memcached" > "$build/memcached.closure"
accounts memcached memcache 11211 11211 /home/memcache
mkimage "${acct[@]}" -spec images/memcached/image.json -closure "$build/memcached.closure" -pkg "$memcached" \
  -file "/entry=$build/memcached-entry" -out "$out/memcached.tar"

seaweedfs=$(cat_with seaweedfs weed)
closure "$seaweedfs" > "$build/seaweedfs.closure"
accounts seaweedfs seaweed 1000 1000 /home/seaweed
mkimage "${acct[@]}" -spec images/seaweedfs/image.json -closure "$build/seaweedfs.closure" -pkg "$seaweedfs" \
  -link /usr/bin/weed=../../bin/weed -file "/etc/seaweedfs/filer.toml=images/seaweedfs/filer.toml" -file "/entry=$build/seaweedfs-entry" \
  -out "$out/seaweedfs.tar"

nats=$(cat_with nats-server nats-server)
closure "$nats" > "$build/nats.closure"
accounts nats
mkimage "${acct[@]}" -spec images/nats/image.json -closure "$build/nats.closure" -pkg "$nats" \
  -file "/nats-server.conf=images/nats/nats-server.conf" -out "$out/nats.tar"

# etcd as its release image lays it out: the binaries in /usr/local/bin,
# built here at the release nixpkgs does not package yet.
etcd=$(output_with etcd -f images/etcd/etcd.nix --argstr nixpkgs "$nixpkgs")
closure "$etcd" > "$build/etcd.closure"
accounts etcd
mkimage "${acct[@]}" -spec images/etcd/image.json -closure "$build/etcd.closure" -pkg "$etcd" \
  -link /usr/local/bin/etcd=../../../bin/etcd -link /usr/local/bin/etcdctl=../../../bin/etcdctl -link /usr/local/bin/etcdutl=../../../bin/etcdutl \
  -out "$out/etcd.tar"

# Consul and Vault, as HashiCorp's images run them: the release binary,
# Vault's as HashiCorp builds it, and an entrypoint at their scripts' path.
consul=$(pkg_with consul consul)
closure "$consul" > "$build/consul.closure"
accounts consul consul 100 1000 /home/consul
mkimage "${acct[@]}" -spec images/consul/image.json -closure "$build/consul.closure" -pkg "$consul" \
  -file "/usr/local/bin/docker-entrypoint.sh=$build/consul-entry" -out "$out/consul.tar"

vault=$(cat_with vault-bin vault)
closure "$vault" > "$build/vault.closure"
accounts vault vault 100 1000 /home/vault
mkimage "${acct[@]}" -spec images/vault/image.json -closure "$build/vault.closure" -pkg "$vault" \
  -file "/usr/local/bin/docker-entrypoint.sh=$build/vault-entry" -out "$out/vault.tar"

# MongoDB's own build of the server, mongosh, and the tools the official
# image carries that scripts run in it, Testcontainers' among them: bash,
# openssl and the core utilities.
mongodb=$(cat_with mongodb-ce mongod)
mongosh=$(cat_with mongosh mongosh)
openssl=$(pkg_with openssl.bin openssl)
findutils=$(pkg_with findutils find)
coreutils=$(pkg_with coreutils dirname)
gnugrep=$(pkg_with gnugrep grep)
bash=$(pkg_with bash bash)
closure "$mongodb" "$mongosh" "$openssl" "$findutils" "$coreutils" "$gnugrep" "$bash" > "$build/mongo.closure"
accounts mongo mongodb 999 999 /data/db
mkimage "${acct[@]}" -spec images/mongo/image.json -closure "$build/mongo.closure" -pkg "$mongodb" -pkg "$mongosh" \
  -pkg "$openssl" -pkg "$findutils" -pkg "$coreutils" -pkg "$gnugrep" -pkg "$bash" \
  -file "/usr/local/bin/docker-entrypoint.sh=$build/mongo-entry" -out "$out/mongo.tar"

# Apache Kafka laid out as Confluent's images lay it out, which
# Testcontainers' module drives: the scripts in /etc/confluent/docker, the
# utility belt they run, and Kafka's tools in /usr/bin without their .sh.
kafka=$(cat_with apacheKafka kafka-server-start.sh)
coreutils=$(pkg_with coreutils dirname)
gnused=$(pkg_with gnused sed)
bash=$(pkg_with bash bash)
# /usr/bin's kafka-* run each tool through /etc/confluent/docker/tool,
# which has it log as the container's start configured.
kafka_tools=()
mkdir "$build/kafka-tools"
for f in "$kafka"/bin/kafka-*.sh; do
  n=$(basename "$f" .sh)
  printf '#!/bin/bash\nexec /etc/confluent/docker/tool %s "$@"\n' "$n" > "$build/kafka-tools/$n"
  chmod 755 "$build/kafka-tools/$n"
  kafka_tools+=(-file "/usr/bin/$n=$build/kafka-tools/$n")
done
closure "$kafka" "$coreutils" "$gnused" "$bash" > "$build/kafka.closure"
accounts kafka appuser 1000 1000 /home/appuser
mkimage "${acct[@]}" -spec images/kafka/image.json -closure "$build/kafka.closure" -pkg "$kafka" \
  -pkg "$coreutils" -pkg "$gnused" -pkg "$bash" "${kafka_tools[@]}" \
  -file "/usr/bin/ub=$build/ub" -file "/etc/confluent/docker=images/kafka/docker" -out "$out/kafka.tar"

# Mailpit as its image runs it, from /mailpit.
mailpit=$(cat_with mailpit mailpit)
closure "$mailpit" > "$build/mailpit.closure"
accounts mailpit
mkimage "${acct[@]}" -spec images/mailpit/image.json -closure "$build/mailpit.closure" -pkg "$mailpit" \
  -link /mailpit=bin/mailpit -out "$out/mailpit.tar"

# Meilisearch as its image runs it: /bin/meilisearch, linked from
# /meilisearch, and /bin/meilitool, in /meili_data.
meilisearch=$(cat_with meilisearch meilisearch)
closure "$meilisearch" > "$build/meilisearch.closure"
accounts meilisearch
mkimage "${acct[@]}" -spec images/meilisearch/image.json -closure "$build/meilisearch.closure" -pkg "$meilisearch" \
  -link /meilisearch=bin/meilisearch -out "$out/meilisearch.tar"

# Qdrant laid out in /qdrant as its image lays it out: the binary, the
# configuration and entrypoint script from its source, and the web UI
# with the API's OpenAPI document, which its sync script adds.
qdrant=$(cat_with qdrant qdrant)
qdrant_src=$(cat_out qdrant.src)
qdrant_ui=$(cat_out qdrant-web-ui)
cp -R "$qdrant_ui" "$build/qdrant-static"
chmod -R u+w "$build/qdrant-static"
cp "$qdrant_src/docs/redoc/master/openapi.json" "$build/qdrant-static/openapi.json"
coreutils=$(pkg_with coreutils dirname)
bash=$(pkg_with bash bash)
closure "$qdrant" "$coreutils" "$bash" > "$build/qdrant.closure"
accounts qdrant
mkimage "${acct[@]}" -spec images/qdrant/image.json -closure "$build/qdrant.closure" -pkg "$qdrant" -pkg "$coreutils" -pkg "$bash" \
  -link /usr/bin/env=../../bin/env -link /qdrant/qdrant=../bin/qdrant -file "/qdrant/config=$qdrant_src/config" \
  -file "/qdrant/entrypoint.sh=$qdrant_src/tools/entrypoint.sh" -file "/qdrant/static=$build/qdrant-static" -out "$out/qdrant.tar"

# Neo4j laid out as its image lays it out: NEO4J_HOME at /var/lib/neo4j
# holds the distribution, a writable copy of its configuration, and data
# and logs linked to the /data and /logs volumes; the entrypoint and the
# plugins it installs are in /startup.
neo4j=$(cat_with neo4j neo4j)
coreutils=$(pkg_with coreutils dirname)
bash=$(pkg_with bash bash)
neo4j_home=$neo4j/share/neo4j
neo4j_args=()
for f in "$neo4j_home"/*; do
  n=$(basename "$f")
  case $n in
  bin | conf | data | logs | run | import | plugins | certificates) ;;
  *) neo4j_args+=(-link "/var/lib/neo4j/$n=../../..$f") ;;
  esac
done
for n in neo4j neo4j-admin cypher-shell; do
  neo4j_args+=(-link "/var/lib/neo4j/bin/$n=../../../../bin/$n")
done
mkdir "$build/neo4j-conf"
cp "$neo4j_home"/conf/* "$build/neo4j-conf"
chmod 777 "$build"/neo4j-conf/*
closure "$neo4j" "$coreutils" "$bash" > "$build/neo4j.closure"
accounts neo4j neo4j 7474 7474 /var/lib/neo4j
mkimage "${acct[@]}" -spec images/neo4j/image.json -closure "$build/neo4j.closure" -pkg "$neo4j" \
  -pkg "$coreutils" -pkg "$bash" -link /usr/bin/env=../../bin/env "${neo4j_args[@]}" \
  -link /var/lib/neo4j/data=../../../data -link /var/lib/neo4j/logs=../../../logs -file "/var/lib/neo4j/conf=$build/neo4j-conf" \
  -file "/startup/docker-entrypoint.sh=$build/neo4j-entry" -file "/startup/neo4j-plugins.json=images/neo4j/neo4j-plugins.json" \
  -out "$out/neo4j.tar"

# ClickHouse as its server image runs it: the server configuration its
# packages install, the image's own configuration and entrypoint script,
# which reads the configuration with clickhouse extract-from-config and
# drops to the clickhouse user with clickhouse su.
clickhouse=$(cat_with clickhouse clickhouse)
clickhouse_docker=$("${nix[@]}" build --no-link --print-out-paths --impure -f images/clickhouse/docker.nix --argstr nixpkgs "$nixpkgs")
mkdir "$build/clickhouse"
cp "$clickhouse_docker"/* "$build/clickhouse"
chmod 755 "$build/clickhouse/entrypoint.sh"
chmod 666 "$build"/clickhouse/*.xml
coreutils=$(pkg_with coreutils dirname)
bash=$(pkg_with bash bash)
gnugrep=$(pkg_with gnugrep grep)
gzip=$(pkg_with gzip gunzip)
wget=$(pkg_with wget wget)
# The time zones Debian's tzdata installs, which ClickHouse resolves TZ in.
tzdata=$("${nix[@]}" build --no-link --print-out-paths "$nixpkgs#tzdata.out")
closure "$clickhouse" "$coreutils" "$bash" "$gnugrep" "$gzip" "$wget" > "$build/clickhouse.closure"
accounts clickhouse clickhouse 101 101 /var/lib/clickhouse
mkimage "${acct[@]}" -spec images/clickhouse/image.json -closure "$build/clickhouse.closure" \
  -pkg "$clickhouse" -pkg "$coreutils" -pkg "$bash" -pkg "$gnugrep" -pkg "$gzip" -pkg "$wget" -link /usr/bin/env=../../bin/env \
  -file "/etc/clickhouse-server/config.xml=$build/clickhouse/config.xml" -file "/etc/clickhouse-server/users.xml=$build/clickhouse/users.xml" \
  -file "/etc/clickhouse-server/config.d/docker_related_config.xml=$build/clickhouse/docker_related_config.xml" \
  -file "/usr/share/zoneinfo=$tzdata/share/zoneinfo" -file "/entrypoint.sh=$build/clickhouse/entrypoint.sh" -out "$out/clickhouse.tar"

# InfluxDB 2 with the influx CLI its image carries, the image's default
# configuration and an entrypoint that does what its script does;
# run-parts runs the user's setup scripts.
influxd=$(cat_with influxdb2-server influxd)
influx=$(pkg_with influxdb2-cli influx)
debianutils=$(pkg_with debianutils run-parts)
coreutils=$(pkg_with coreutils dirname)
bash=$(pkg_with bash bash)
closure "$influxd" "$influx" "$debianutils" "$coreutils" "$bash" > "$build/influxdb.closure"
accounts influxdb influxdb 1000 1000 /home/influxdb
mkimage "${acct[@]}" -spec images/influxdb/image.json -closure "$build/influxdb.closure" \
  -pkg "$influxd" -pkg "$influx" -pkg "$debianutils" -pkg "$coreutils" -pkg "$bash" -link /usr/bin/env=../../bin/env \
  -file "/etc/defaults/influxdb2/config.yml=images/influxdb/default-config.yml" -file "/entrypoint.sh=$build/influxdb-entry" \
  -out "$out/influxdb.tar"

# OpenSearch laid out at /usr/share/opensearch as its image lays it out:
# OpenSearch's minimal distribution at its newest release, with its
# security plugin and the image's entrypoint and configuration and the
# changes its one-time setup makes at build time, and nixpkgs' JDK at the
# bundled JDK's path.
opensearch_docker=$("${nix[@]}" build --no-link --print-out-paths --impure -f images/opensearch/docker.nix --argstr nixpkgs "$nixpkgs")
jre=$("${nix[@]}" build --no-link --print-out-paths "$nixpkgs#jre_headless")
coreutils=$(pkg_with coreutils dirname)
bash=$(pkg_with bash bash)
gnugrep=$(pkg_with gnugrep grep)
gnused=$(pkg_with gnused sed)
# The one-time setup writes paths in the home it runs from, as realpath
# resolves it, which the image then names /usr/share/opensearch.
home=$(cd "$build" && pwd -P)/opensearch
mkdir "$home"
tar -xzf "$opensearch_docker/opensearch-min.tar.gz" -C "$home" --strip-components=1 --exclude '*/jdk/*' --exclude '*/jdk'
# The security plugin, as the full distribution carries it, installed as
# its image's build installs plugins; the demo configuration is set up as
# a container starts, unless DISABLE_INSTALL_DEMO_CONFIG says otherwise.
JAVA_HOME="$jre" PATH="$coreutils/bin:$gnugrep/bin:$gnused/bin:$PATH" "$bash/bin/bash" "$home/bin/opensearch-plugin" \
  install --batch "file://$opensearch_docker/opensearch-security.zip"
cp "$opensearch_docker/opensearch-docker-entrypoint-3.x.sh" "$home/opensearch-docker-entrypoint.sh"
cp "$opensearch_docker/opensearch-onetime-setup.sh" "$home/"
cp "$opensearch_docker/log4j2.properties" "$opensearch_docker/opensearch.yml" "$home/config/"
if [ -d "$home/config/opensearch-performance-analyzer" ]; then
  cp "$opensearch_docker/performance-analyzer.properties" "$home/config/opensearch-performance-analyzer/"
fi
chmod -R u+w "$home"
chmod 755 "$home/opensearch-docker-entrypoint.sh" "$home/opensearch-onetime-setup.sh"
PATH="$gnused/bin:$coreutils/bin:$gnugrep/bin:$PATH" DISABLE_INSTALL_DEMO_CONFIG=true DISABLE_SECURITY_PLUGIN=false \
  "$bash/bin/bash" "$home/opensearch-onetime-setup.sh"
"$gnused/bin/sed" -i "s|$home|/usr/share/opensearch|g" "$home/config/jvm.options"
mkdir -p "$home/data" "$home/logs"
closure "$jre" "$coreutils" "$bash" "$gnugrep" > "$build/opensearch.closure"
accounts opensearch opensearch 1000 1000 /usr/share/opensearch
mkimage "${acct[@]}" -spec images/opensearch/image.json -closure "$build/opensearch.closure" \
  -pkg "$coreutils" -pkg "$bash" -pkg "$gnugrep" -link /usr/bin/env=../../bin/env -link "/usr/share/opensearch/jdk=../../..$jre" \
  -file "/usr/share/opensearch=$home" -out "$out/opensearch.tar"

# Docker in Docker as the dind image lays it out: the Docker CLI with its
# buildx and Compose plugins, the entrypoint scripts' work, and a dockerd
# that serves the engine fwsd nests in a privileged container, whose
# socket serves Podman's API too, for the Podman client beside Docker's.
docker=$(cat_with docker-client docker)
podman=$(cat_with podman podman)
buildx=$(cat_out docker-buildx)
compose=$(cat_out docker-compose)
coreutils=$(pkg_with coreutils dirname)
wget=$(pkg_with wget wget)
closure "$docker" "$podman" "$buildx" "$compose" "$coreutils" "$wget" > "$build/dind.closure"
accounts dind
mkimage "${acct[@]}" -spec images/dind/image.json -closure "$build/dind.closure" -pkg "$docker" -pkg "$podman" -pkg "$coreutils" -pkg "$wget" \
  -link /usr/local/bin/docker=../../../bin/docker -link /usr/bin/env=../../bin/env \
  -link "/usr/local/libexec/docker/cli-plugins/docker-buildx=../../../../..$buildx/libexec/docker/cli-plugins/docker-buildx" \
  -link "/usr/local/libexec/docker/cli-plugins/docker-compose=../../../../..$compose/libexec/docker/cli-plugins/docker-compose" \
  -file "/usr/local/bin/dockerd-entrypoint.sh=$build/dind-entry" -file "/usr/local/bin/docker-entrypoint.sh=$build/dind-entry" \
  -file "/usr/local/bin/dockerd=$build/dockerd" -out "$out/dind.tar"

# Toxiproxy as its image runs it: the server at /toxiproxy and the CLI
# beside it.
toxiproxy=$(cat_with toxiproxy toxiproxy-server)
closure "$toxiproxy" > "$build/toxiproxy.closure"
accounts toxiproxy
mkimage "${acct[@]}" -spec images/toxiproxy/image.json -closure "$build/toxiproxy.closure" -pkg "$toxiproxy" \
  -link /toxiproxy=bin/toxiproxy-server -link /toxiproxy-cli=bin/toxiproxy-cli -out "$out/toxiproxy.tar"

# The Python and Node.js releases their projects support. nixpkgs marks its
# Python as managed by Nix, which keeps pip from installing into it; the
# official image's Python takes packages.
# Each release's package is kept as python_3_14, node_24 and so on, as
# macOS's bash has no associative arrays.
for v in 3.11 3.12 3.13 3.14 3.15; do
  printf -v "python_${v/./_}" '%s' "$(pkg_with "python${v/./}" "python$v")"
  p=python_${v/./_}
  p=${!p}
  closure "$p" > "$build/python$v.closure"
  accounts python
  mkimage "${acct[@]}" -spec images/python/image.json -tag "fws/python:$v" -closure "$build/python$v.closure" -pkg "$p" \
    -remove "$p/lib/python$v/EXTERNALLY-MANAGED" -file "/etc/ssl/certs/ca-certificates.crt=$cacert/etc/ssl/certs/ca-bundle.crt" -link /etc/ssl/cert.pem=certs/ca-certificates.crt -out "$out/python-$v.tar"
done

# Node.js as its official images, on Debian's buildpack-deps, carry it:
# node, npm and npx, and up to Node.js 24 corepack and Yarn 1, which
# Node.js 25 and its images dropped, in /usr/local/bin as well as /bin;
# what node-gyp builds native addons with: python3, make and the C
# toolchain above; and fws/base's commands and CA bundle, which nixpkgs'
# OpenSSL, Node.js's, reads where SSL_CERT_FILE names it. npm's node-gyp
# is nixpkgs', which takes Xcode's version as given rather than ask
# xcodebuild, which no image carries.
python3=$(pkg_with python3 python3)
yarn=$(output_with yarn -f images/node/yarn.nix --argstr nixpkgs "$nixpkgs")
node_tools=("${base_pkgs[@]}" "$python3")
for v in 22 24 26; do
  printf -v "node_$v" '%s' "$(pkg_with "nodejs_$v" node)"
  p=node_$v
  p=${!p}
  node_pkgs=("$p")
  if [ "$v" -lt 25 ]; then node_pkgs+=("$yarn"); fi
  closure "${node_tools[@]}" "$cctools" "$gnumake" "$cc" "$bintools" "$sdk" "${node_pkgs[@]}" > "$build/node$v.closure"
  # Node.js's headers where its official images have them, which
  # npm_config_nodedir names to node-gyp, so an addon builds against them
  # rather than headers it downloads.
  node_args=(-link "/usr/local/include/node=../../..$p/include/node")
  for q in "${node_tools[@]}" "${node_pkgs[@]}"; do node_args+=(-pkg "$q"); done
  for q in "${node_pkgs[@]}"; do
    for f in "$q"/bin/*; do node_args+=(-link "/usr/local/bin/${f##*/}=../../../bin/${f##*/}"); done
  done
  accounts node node 1000 1000 /home/node
  mkimage "${acct[@]}" -spec images/node/image.json -tag "fws/node:$v" -closure "$build/node$v.closure" \
    "${node_args[@]}" "${toolchain_args[@]}" -file "/bin/tar=$build/tar" -link /usr/bin/env=../../bin/env \
    -file "/etc/ssl/certs/ca-certificates.crt=$cacert/etc/ssl/certs/ca-bundle.crt" -link /etc/ssl/cert.pem=certs/ca-certificates.crt -out "$out/node-$v.tar"
done

# Bun as its official image lays it out: bun and bunx in /usr/local/bin,
# and bun as node in the directory its PATH ends with, for packages'
# scripts that run node; and fws/busybox's commands, which those scripts,
# run by /bin/sh, run.
bun=$(cat_with bun bun)
closure "$bun" "${busybox_pkgs[@]}" > "$build/bun.closure"
bun_args=()
for p in "${busybox_pkgs[@]}"; do bun_args+=(-pkg "$p"); done
accounts bun bun 1000 1000 /home/bun
mkimage "${acct[@]}" -spec images/bun/image.json -closure "$build/bun.closure" "${bun_args[@]}" -pkg "$bun" \
  -file "/bin/tar=$build/tar" -link /usr/bin/env=../../bin/env -link /usr/local/bin/bun=../../../bin/bun \
  -link /usr/local/bin/bunx=../../../bin/bunx -link /usr/local/bun-node-fallback-bin/node=../../../bin/bun -out "$out/bun.tar"

# Rust as its official image lays it out: the release's toolchain
# (images/rust) in CARGO_HOME's bin, which leads PATH, over the C toolchain
# above, which rustc links with and build scripts compile C with, and
# fws/base's commands and CA bundle. There is no rustup: the toolchain is
# the release's, for aarch64-apple-darwin alone.
rust=$(output_with rustc -f images/rust/rust.nix --argstr nixpkgs "$nixpkgs")
closure "$rust" "${base_pkgs[@]}" "$cctools" "$gnumake" "$cc" "$bintools" "$sdk" > "$build/rust.closure"
rust_args=()
for p in "${base_pkgs[@]}"; do rust_args+=(-pkg "$p"); done
for f in "$rust"/bin/*; do rust_args+=(-link "/usr/local/cargo/bin/${f##*/}=../../../..$f"); done
accounts rust
mkimage "${acct[@]}" -spec images/rust/image.json -closure "$build/rust.closure" "${rust_args[@]}" "${toolchain_args[@]}" \
  -file "/bin/tar=$build/tar" -link /usr/bin/env=../../bin/env \
  -file "/etc/ssl/certs/ca-certificates.crt=$cacert/etc/ssl/certs/ca-bundle.crt" -link /etc/ssl/cert.pem=certs/ca-certificates.crt -out "$out/rust.tar"

# Go as its official image lays it out: the Go project's release
# (images/golang) at /usr/local/go, GOPATH at /go, the C toolchain above,
# which cgo compiles and links with, and fws/base's commands and CA bundle,
# which go get's git reads. Each minor release the Go project supports gets
# a tag.
for v in 1.27 1.26; do
  go_dist=$(output_with go -f images/golang/go.nix --argstr nixpkgs "$nixpkgs" --argstr minor "$v")
  closure "$go_dist" "${base_pkgs[@]}" "$cctools" "$gnumake" "$cc" "$bintools" "$sdk" > "$build/golang$v.closure"
  go_args=()
  for p in "${base_pkgs[@]}"; do go_args+=(-pkg "$p"); done
  accounts golang
  mkimage "${acct[@]}" -spec images/golang/image.json -tag "fws/golang:$v" -closure "$build/golang$v.closure" \
    "${go_args[@]}" "${toolchain_args[@]}" -env "GOLANG_VERSION=$(basename "$go_dist" | sed 's/^[^-]*-go-//')" \
    -link "/usr/local/go=../..$go_dist/go" -file "/bin/tar=$build/tar" -link /usr/bin/env=../../bin/env \
    -file "/etc/ssl/certs/ca-certificates.crt=$cacert/etc/ssl/certs/ca-bundle.crt" -link /etc/ssl/cert.pem=certs/ca-certificates.crt -out "$out/golang-$v.tar"
done

# Java as the eclipse-temurin, maven and gradle images lay it out:
# Adoptium's JDK (images/eclipse-temurin) at /opt/java/openjdk, with
# fws/base's commands and CA bundle; Maven (images/maven) at
# /usr/share/maven, given the container's egress proxy by /etc/mavenrc;
# Gradle (images/gradle) at /opt/gradle, given it by an init script, and
# its user. The JVM reads no proxy from the environment, so both tools
# get it from the variables fws sets.
maven=$(output_with mvn -f images/maven/maven.nix --argstr nixpkgs "$nixpkgs")
gradle=$(output_with gradle -f images/gradle/gradle.nix --argstr nixpkgs "$nixpkgs")
java_args=()
for p in "${base_pkgs[@]}"; do java_args+=(-pkg "$p"); done
java_args+=(-file "/bin/tar=$build/tar" -link /usr/bin/env=../../bin/env
  -file "/etc/ssl/certs/ca-certificates.crt=$cacert/etc/ssl/certs/ca-bundle.crt" -link /etc/ssl/cert.pem=certs/ca-certificates.crt)
for v in 17 21 25; do
  jdk=$(output_with java -f images/eclipse-temurin/temurin.nix --argstr nixpkgs "$nixpkgs" --argstr major "$v")
  # The release's tag, as Adoptium names it (jdk-21.0.13.1+2), from the
  # store path's version (21.0.13.1_2).
  jdk_args=(-env "JAVA_VERSION=jdk-$(basename "$jdk" | sed 's/^[^-]*-temurin-jdk-//; s/_/+/')" -link "/opt/java/openjdk=../..$jdk")
  closure "$jdk" "${base_pkgs[@]}" > "$build/temurin$v.closure"
  accounts eclipse-temurin
  mkimage "${acct[@]}" -spec images/eclipse-temurin/image.json -tag "fws/eclipse-temurin:$v" -closure "$build/temurin$v.closure" \
    "${java_args[@]}" "${jdk_args[@]}" -out "$out/eclipse-temurin-$v.tar"
  if [ "$v" -lt 21 ]; then continue; fi
  closure "$jdk" "$maven" "${base_pkgs[@]}" > "$build/maven$v.closure"
  accounts maven
  mkimage "${acct[@]}" -spec images/maven/image.json -tag "fws/maven:3-eclipse-temurin-$v" -closure "$build/maven$v.closure" \
    "${java_args[@]}" "${jdk_args[@]}" -link "/usr/share/maven=../..$maven/share/maven" -link /usr/bin/mvn=../share/maven/bin/mvn \
    -file /etc/mavenrc=images/maven/mavenrc -out "$out/maven-$v.tar"
  closure "$jdk" "$gradle" "${base_pkgs[@]}" > "$build/gradle$v.closure"
  accounts gradle gradle 1000 1000 /home/gradle
  mkimage "${acct[@]}" -spec images/gradle/image.json -tag "fws/gradle:9-jdk$v" -closure "$build/gradle$v.closure" \
    "${java_args[@]}" "${jdk_args[@]}" -link "/opt/gradle=..$gradle/share/gradle" -link /usr/bin/gradle=../../opt/gradle/bin/gradle \
    -out "$out/gradle-$v.tar"
done

gitea=$(cat_with gitea gitea)
gitea_data=$(cat_out gitea.data)
git=$(pkg_with git git)
# Gitea's repository hooks are bash scripts, as in the official image.
bash=$(pkg_with bash bash)
closure "$gitea" "$gitea_data" "$git" "$bash" > "$build/gitea.closure"
accounts gitea git 1000 1000 /data/git
mkimage "${acct[@]}" -spec images/gitea/image.json -closure "$build/gitea.closure" -pkg "$gitea" -pkg "$git" -pkg "$bash" \
  -env "GITEA_DATA=$gitea_data" -file "/entry=$build/gitea-entry" -out "$out/gitea.tar"

dynamodb=$(pkg_with dynamodb-local dynamodb-local)
# The Java runtime nixpkgs packages DynamoDB Local with.
jre=
for p in $(nix-store -qR "$dynamodb"); do
  if [ -x "$p/bin/java" ]; then jre=$p; fi
done
[ -n "$jre" ] || { echo "DynamoDB Local's closure holds no Java runtime" >&2; exit 1; }
closure "$dynamodb" > "$build/dynamodb.closure"
# The jar and its native libraries in the working directory, as the
# official image has them, where Testcontainers' module runs
# java -jar DynamoDBLocal.jar.
accounts dynamodb dynamodblocal 1000 1000 /home/dynamodblocal
mkimage "${acct[@]}" -spec images/dynamodb/image.json -closure "$build/dynamodb.closure" -pkg "$jre" \
  -env "DYNAMODB_HOME=$dynamodb/share/dynamodb-local" -file "/entry=$build/dynamodb-entry" \
  -link "/home/dynamodblocal/DynamoDBLocal.jar=../..$dynamodb/share/dynamodb-local/DynamoDBLocal.jar" \
  -link "/home/dynamodblocal/DynamoDBLocal_lib=../..$dynamodb/share/dynamodb-local/DynamoDBLocal_lib" \
  -out "$out/dynamodb.tar"

rabbitmq=$(cat_with rabbitmq-server rabbitmq-server)
# RabbitMQ's scripts run the POSIX tools from PATH.
coreutils=$(pkg_with coreutils dirname)
gnused=$(pkg_with gnused sed)
gnugrep=$(pkg_with gnugrep grep)
gawk=$(pkg_with gawk awk)
closure "$rabbitmq" "$coreutils" "$gnused" "$gnugrep" "$gawk" > "$build/rabbitmq.closure"
accounts rabbitmq rabbitmq 999 999 /var/lib/rabbitmq
mkimage "${acct[@]}" -spec images/rabbitmq/image.json -closure "$build/rabbitmq.closure" -pkg "$rabbitmq" \
  -pkg "$coreutils" -pkg "$gnused" -pkg "$gnugrep" -pkg "$gawk" \
  -file "/entry=$build/rabbitmq-entry" -out "$out/rabbitmq.tar"

# The Lambda images: AWS's Runtime Interface Emulator, an interpreter, and
# the image's client of the Lambda Runtime API.
rie=$(pkg_with aws-lambda-rie aws-lambda-rie)

# The runtimes AWS Lambda offers.
for v in 3.11 3.12 3.13 3.14; do
  p=python_${v/./_}
  p=${!p}
  closure "$p" "$rie" > "$build/lambda-python$v.closure"
  accounts lambda-python sbx_user1051 993 990 /home/sbx_user1051
  mkimage "${acct[@]}" -spec images/lambda/python/image.json -tag "fws/lambda/python:$v" \
    -env "AWS_EXECUTION_ENV=AWS_Lambda_python$v" -closure "$build/lambda-python$v.closure" -pkg "$p" -pkg "$rie" \
    -remove "$p/lib/python$v/EXTERNALLY-MANAGED" \
    -file "/lambda-entrypoint=$build/lambda-entrypoint" -file "/var/runtime/bootstrap.py=images/lambda/python/bootstrap.py" -file "/var/runtime/bootstrap=images/lambda/python/bootstrap" \
    -file "/etc/ssl/certs/ca-certificates.crt=$cacert/etc/ssl/certs/ca-bundle.crt" -link /etc/ssl/cert.pem=certs/ca-certificates.crt -out "$out/lambda-python-$v.tar"
done
# shellcheck disable=SC2154 # set through printf -v above
node24=$node_24
for v in 22 24; do
  p=node_$v
  p=${!p}
  closure "$p" "$rie" > "$build/lambda-nodejs$v.closure"
  accounts lambda-nodejs sbx_user1051 993 990 /home/sbx_user1051
  mkimage "${acct[@]}" -spec images/lambda/nodejs/image.json -tag "fws/lambda/nodejs:$v" \
    -env "AWS_EXECUTION_ENV=AWS_Lambda_nodejs$v.x" -closure "$build/lambda-nodejs$v.closure" -pkg "$p" -pkg "$rie" \
    -file "/lambda-entrypoint=$build/lambda-entrypoint" -file "/var/runtime/bootstrap.mjs=images/lambda/nodejs/bootstrap.mjs" -file "/var/runtime/bootstrap=images/lambda/nodejs/bootstrap" \
    -file "/etc/ssl/certs/ca-certificates.crt=$cacert/etc/ssl/certs/ca-bundle.crt" -link /etc/ssl/cert.pem=certs/ca-certificates.crt -out "$out/lambda-nodejs-$v.tar"
done

# The Java runtime's libraries, from Maven Central, checked against their
# published digests.
jdk17=$(pkg_with jdk17_headless javac)
lib="$build/lambda-java/lib"
mkdir -p "$lib"
while read -r sum path; do
  curl -fsSL --retry 5 -o "$lib/$(basename "$path")" "https://repo1.maven.org/maven2/$path"
  echo "$sum  $lib/$(basename "$path")" | shasum -a 256 -c - >/dev/null
done <<'JARS'
59e36aa26029fbb8f542b023fff86422a5577105764d31839b56d495d73faa5c com/amazonaws/aws-lambda-java-core/1.2.3/aws-lambda-java-core-1.2.3.jar
c04993f33c0f845342653784f14f38373d005280e6359db5f808701cfae73c0c com/fasterxml/jackson/core/jackson-databind/2.17.2/jackson-databind-2.17.2.jar
721a189241dab0525d9e858e5cb604d3ecc0ede081e2de77d6f34fa5779a5b46 com/fasterxml/jackson/core/jackson-core/2.17.2/jackson-core-2.17.2.jar
873a606e23507969f9bbbea939d5e19274a88775ea5a169ba7e2d795aa5156e1 com/fasterxml/jackson/core/jackson-annotations/2.17.2/jackson-annotations-2.17.2.jar
JARS
mkdir -p "$build/lambda-java/classes"
"$jdk17/bin/javac" --release 17 -cp "$lib/*" -d "$build/lambda-java/classes" images/lambda/java/src/fws/lambda/Bootstrap.java
"$jdk17/bin/jar" --create --file "$lib/fws-lambda-runtime.jar" -C "$build/lambda-java/classes" .
closure "$jdk17" "$rie" > "$build/lambda-java.closure"
accounts lambda-java sbx_user1051 993 990 /home/sbx_user1051
mkimage "${acct[@]}" -spec images/lambda/java/image.json -closure "$build/lambda-java.closure" -pkg "$jdk17" -pkg "$rie" \
  -file "/lambda-entrypoint=$build/lambda-entrypoint" -file "/var/runtime/lib=$lib" -file "/var/runtime/bootstrap=images/lambda/java/bootstrap" \
  -file "/etc/ssl/certs/ca-certificates.crt=$cacert/etc/ssl/certs/ca-bundle.crt" -link /etc/ssl/cert.pem=certs/ca-certificates.crt -out "$out/lambda-java.tar"

# Playwright on Node.js 24: the playwright packages and its test runner,
# @playwright/test, of the version pinned here, and the mac-arm64 browsers
# its browsers.json names (revision, and Chrome's version), laid out under
# /ms-playwright as `playwright install` lays them out, marker files
# included: Chromium's headless shell, Chrome for Testing's build, which
# headless launches use; Firefox, Playwright's build with its Juggler protocol; and the ffmpeg that
# records videos. Each comes from Playwright's CDN at the path its registry
# (server/registry/index.ts) names, checked against the digest pinned here.
# Playwright's WebKit is left out (LIMITATIONS): it starts its web content
# and network processes as XPC services, which launchd runs outside the
# container's sandbox. So is Chromium itself, which aborts as it starts
# under the container's profile.
pw_version=1.65.1
pw_browsers="$build/playwright/browsers"
mkdir -p "$build/playwright/modules" "$pw_browsers"
# The install is retried as curl retries below: a runner's resolver drops a
# lookup now and then, and npm retries no failed lookup itself.
for attempt in 1 2 3 4 5; do
  if "$node24/bin/node" "$node24/lib/node_modules/npm/bin/npm-cli.js" install --prefix "$build/playwright/modules" \
    --no-audit --no-fund --no-package-lock "playwright@$pw_version" "playwright-core@$pw_version" "@playwright/test@$pw_version"; then
    break
  fi
  [ "$attempt" -lt 5 ] || exit 1
  sleep $((attempt * 2))
done
while read -r dir sum path; do
  curl -fsSL --retry 5 -o "$build/playwright/$dir.zip" "https://cdn.playwright.dev/builds/$path"
  echo "$sum  $build/playwright/$dir.zip" | shasum -a 256 -c - >/dev/null
  mkdir -p "$pw_browsers/$dir"
  unzip -q "$build/playwright/$dir.zip" -d "$pw_browsers/$dir"
  touch "$pw_browsers/$dir/INSTALLATION_COMPLETE" "$pw_browsers/$dir/DEPENDENCIES_VALIDATED"
done <<'BROWSERS'
chromium_headless_shell-1255 b08e7beaf02a19e2ee5ed6955f9c3853ab9176cd5bb57ba87afbb82e9f81cc29 cft/159.0.8154.6/mac-arm64/chrome-headless-shell-mac-arm64.zip
firefox-1572 9691b4a07405d8faf8a44f6378d66db480d36159d9e9c4ed1d6066687697e1f2 firefox/1572/firefox-mac-arm64.zip
ffmpeg-1013 63e48ce8d4a6d9d496383e5ac557b26466e719fa29126bbbd5f5f7016ac9229c ffmpeg/1013/ffmpeg-mac-arm64.zip
BROWSERS
# coreutils for the commands a dev container's tools run in it (cat,
# mkdir, sleep), as Microsoft's Debian-based image has them.
coreutils=$(pkg_with coreutils dirname)
closure "$node24" "$coreutils" > "$build/playwright.closure"
accounts playwright pwuser 1000 1000 /home/pwuser
mkimage "${acct[@]}" -spec images/playwright/image.json -closure "$build/playwright.closure" -pkg "$node24" -pkg "$coreutils" \
  -link /usr/bin/env=../../bin/env \
  -file "/entry=$build/playwright-entry" -file "/usr/local/lib/node_modules=$build/playwright/modules/node_modules" \
  -link /bin/playwright=../usr/local/lib/node_modules/@playwright/test/cli.js \
  -link /usr/local/bin/playwright=../lib/node_modules/@playwright/test/cli.js \
  -file "/ms-playwright=$pw_browsers" -file "/etc/ssl/certs/ca-certificates.crt=$cacert/etc/ssl/certs/ca-bundle.crt" -link /etc/ssl/cert.pem=certs/ca-certificates.crt -out "$out/playwright.tar"

"$build/fws-mkimage" -reuse -spec images/toolbox/image.json -file "/toolbox=$build/toolbox" -out "$out/toolbox.tar"

# BusyBox as scripts use its image: a POSIX shell and the commands they run
# in it, as separate programs from the GNU tools and others nixpkgs builds
# for darwin, since BusyBox builds for Linux alone, and a busybox command
# that runs them by name. /usr/bin/env is where scripts' shebangs look.
# Its tar is libarchive's, as macOS's is, which reads zip as well as tar,
# through images/tar, which keeps a zip on stdin in a file so that what it
# unpacks keeps its modes: the Dev Containers extension, in a container
# whose /etc/os-release names darwin, unpacks VS Code's server, a zip, with
# tar -xz from a pipe.
closure "${busybox_pkgs[@]}" > "$build/busybox.closure"
busybox_args=()
for p in "${busybox_pkgs[@]}"; do busybox_args+=(-pkg "$p"); done
accounts busybox
mkimage "${acct[@]}" -spec images/busybox/image.json -closure "$build/busybox.closure" \
  "${busybox_args[@]}" -file "/bin/busybox=$build/busybox" \
  -file "/bin/tar=$build/tar" -link /usr/bin/env=../../bin/env -out "$out/busybox.tar"

# A general base for images built FROM it, in place of Alpine or Debian,
# whose Linux userlands and package managers cannot run here: bash, the
# commands of fws/busybox, and curl, git, jq and less, with Mozilla's CA
# bundle where Debian's ca-certificates puts it.
closure "${base_pkgs[@]}" > "$build/base.closure"
base_args=()
for p in "${base_pkgs[@]}"; do base_args+=(-pkg "$p"); done
accounts base
mkimage "${acct[@]}" -spec images/base/image.json -closure "$build/base.closure" \
  "${base_args[@]}" -file "/bin/tar=$build/tar" -link /usr/bin/env=../../bin/env \
  -file "/etc/ssl/certs/ca-certificates.crt=$cacert/etc/ssl/certs/ca-bundle.crt" -link /etc/ssl/cert.pem=certs/ca-certificates.crt -out "$out/base.tar"

# Ryuk, Testcontainers' reaper, built from its 0.14.0 release.
ryuk_commit=b3726afd6cc2c36628abcc08e9cabac43f587384
ryuk_src=$(GOFLAGS="$GOFLAGS -mod=mod" go mod download -json "github.com/testcontainers/moby-ryuk@$ryuk_commit" | sed -n 's/.*"Dir": "\(.*\)",/\1/p')
cp -R "$ryuk_src" "$build/ryuk-src"
chmod -R u+w "$build/ryuk-src"
(cd "$build/ryuk-src" && GOFLAGS="$GOFLAGS -mod=mod" go build -o "$build/ryuk" .)
"$build/fws-mkimage" -reuse -spec images/ryuk/image.json -file "/bin/ryuk=$build/ryuk" \
  -file "/bin/nc=$build/nc" -out "$out/ryuk.tar"

# Kubernetes' control-plane images as its release lays them out: each
# binary in /usr/local/bin over go-runner as the entrypoint, with distroless
# static's accounts and CA bundle. An image holds its own binary and the
# data files the build references, not the other components.
k8s=$("${nix[@]}" build --no-link --print-out-paths --impure -f images/kubernetes/kubernetes.nix --argstr nixpkgs "$nixpkgs")
go_runner=$("${nix[@]}" build --no-link --print-out-paths --impure -f images/kubernetes/go-runner.nix --argstr nixpkgs "$nixpkgs")
deps_of "$k8s"
closure "${deps[@]}" > "$build/kubernetes.closure"
for c in kube-apiserver kube-controller-manager kube-scheduler kubectl; do
  accounts "$c" nonroot 65532 65532 /home/nonroot
  mkimage "${acct[@]}" -spec "images/$c/image.json" -closure "$build/kubernetes.closure" \
    -file "/go-runner=$go_runner/bin/go-runner" -file "/usr/local/bin/$c=$k8s/bin/$c" \
    -file "/etc/ssl/certs/ca-certificates.crt=$cacert/etc/ssl/certs/ca-bundle.crt" -link /etc/ssl/cert.pem=certs/ca-certificates.crt -out "$out/$c.tar"
done
pause=$("${nix[@]}" build --no-link --print-out-paths --impure -f images/kubernetes/pause.nix --argstr nixpkgs "$nixpkgs")
closure "$pause" > "$build/pause.closure"
accounts pause
mkimage "${acct[@]}" -spec images/pause/image.json -closure "$build/pause.closure" -file "/pause=$pause/bin/pause" -out "$out/pause.tar"
kubelet=$("${nix[@]}" build --no-link --print-out-paths --impure -f images/kubernetes/kubelet.nix --argstr nixpkgs "$nixpkgs")
deps_of "$kubelet"
closure "${deps[@]}" > "$build/kubelet.closure"
accounts kubelet
mkimage "${acct[@]}" -spec images/kubelet/image.json -closure "$build/kubelet.closure" \
  -file "/usr/local/bin/kubelet=$kubelet/bin/kubelet" -file "/usr/local/bin/fws-kube-proxy=$build/fws-kube-proxy" \
  -file "/etc/ssl/certs/ca-certificates.crt=$cacert/etc/ssl/certs/ca-bundle.crt" -link /etc/ssl/cert.pem=certs/ca-certificates.crt -out "$out/kubelet.tar"

# kind's node image from the parts above: kubeadm, the kubelet, kubectl
# and fws-kube-proxy, the control plane's images, which the entrypoint
# loads into the node's engine under the names kubeadm gives them, kind's
# /kind/version and its manifests, and coreutils and bash for the commands
# kind runs in a node. kubeadm runs through the entrypoint, which skips the addons
# whose Linux images a node has no use for, and so does the cp kind writes
# files with, which copies standard input itself. It stands in for ctr,
# containerd and journalctl too, which kind load and kind export logs run,
# and GNU tar packs the node's /var/log for kind export logs.
go build -o "$build/kind-node-entry" ./images/kind-node/entry
# crictl, upstream's, which kind and its users run in a node against the
# runtime's CRI, built from its module as the release builds it.
crictl_src=$(GOFLAGS="$GOFLAGS -mod=mod" go mod download -json "sigs.k8s.io/cri-tools@v1.37.0" | sed -n 's/.*"Dir": "\(.*\)",/\1/p')
cp -R "$crictl_src" "$build/crictl-src"
chmod -R u+w "$build/crictl-src"
(cd "$build/crictl-src" && CGO_ENABLED=0 GOFLAGS="$GOFLAGS -mod=mod" go build -o "$build/crictl" ./cmd/crictl)
gnutar=$(pkg_with gnutar tar)
k8s_version=$("$k8s/bin/kubeadm" version -o short)
"$k8s/bin/kubeadm" config images list --kubernetes-version="$k8s_version" > "$build/kubeadm-images"
: > "$build/kind-images.txt"
for c in kube-apiserver kube-controller-manager kube-scheduler etcd pause; do
  name=$(grep -E "/$c:" "$build/kubeadm-images")
  tag=$(tar -xOf "$out/$c.tar" manifest.json | sed -E 's/.*"RepoTags":\["([^"]+)".*/\1/')
  echo "$tag $name" >> "$build/kind-images.txt"
done
cat "$build/kind-images.txt"
echo "$k8s_version" > "$build/kind-version"
# bash, which kind runs in a node to restart containerd once it has patched
# containerd's configuration, and sh, as which it runs too.
bash=$(pkg_with bash bash)
deps_of "$k8s" "$kubelet"
closure "$coreutils" "$gnutar" "$bash" "${deps[@]}" > "$build/kind-node.closure"
images=()
for c in kube-apiserver kube-controller-manager kube-scheduler etcd pause; do
  images+=(-file "/kind/images/$c.tar=$out/$c.tar")
done
node_files=(-pkg "$coreutils" -pkg "$gnutar" -pkg "$bash" -link /bin/sh=bash
  -file "/usr/local/bin/entrypoint=$build/kind-node-entry" -file "/usr/local/bin/kubeadm=$build/kind-node-entry"
  -file "/usr/local/bin/cp=$build/kind-node-entry" -file "/usr/local/bin/ctr=$build/kind-node-entry"
  -file "/usr/local/bin/containerd=$build/kind-node-entry" -file "/usr/local/bin/journalctl=$build/kind-node-entry"
  -file "/usr/local/bin/crictl=$build/kind-node-entry" -file "/usr/local/libexec/fws/crictl=$build/crictl"
  -file "/usr/local/libexec/fws/kubeadm=$k8s/bin/kubeadm" -file "/usr/local/bin/kubectl=$k8s/bin/kubectl"
  -file "/usr/local/bin/kubelet=$kubelet/bin/kubelet" -file "/usr/local/bin/fws-kube-proxy=$build/fws-kube-proxy"
  -file "/kind/version=$build/kind-version" -file "/kind/images.txt=$build/kind-images.txt" "${images[@]}"
  -file "/kind/manifests/default-cni.yaml=$here/images/kind-node/manifests/default-cni.yaml"
  -file "/kind/manifests/default-storage.yaml=$here/images/kind-node/manifests/default-storage.yaml"
  -file "/kind/manifests/k3s-storage.yaml=$here/images/kind-node/manifests/k3s-storage.yaml"
  -file "/etc/ssl/certs/ca-certificates.crt=$cacert/etc/ssl/certs/ca-bundle.crt" -link /etc/ssl/cert.pem=certs/ca-certificates.crt)
accounts kind-node
mkimage "${acct[@]}" -spec images/kind-node/image.json -closure "$build/kind-node.closure" "${node_files[@]}" -out "$out/kind-node.tar"

# k3s as its image runs it, from the same parts: /bin/k3s is the
# entrypoint, whose k3s server brings up a single-node cluster with kubeadm
# and writes k3s's kubeconfig, as Testcontainers' k3s module reads it.
accounts k3s
mkimage "${acct[@]}" -spec images/k3s/image.json -closure "$build/kind-node.closure" "${node_files[@]}" \
  -file "/bin/k3s=$build/kind-node-entry" -out "$out/k3s.tar"

# An image the catalog no longer has leaves its archive behind.
for a in "$out"/*.tar; do
  if [ ! "$a.inputs" -nt "$started" ]; then
    echo "removing $a, which this build neither made nor kept"
    rm -f "$a" "$a.inputs"
  fi
done
ls -l "$out"
