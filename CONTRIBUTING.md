# Contributing

How to set up, test and change fws. What it sets out to do is in
[PLAN](PLAN.md); the other documents are listed in the
[README](README.md#documentation).

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.rfc-editor.org/info/rfc2119).

## Ground rules

- **Keep [PLAN](PLAN.md#constraints)'s constraints.** A change MUST NOT
  break one of them.
- **Refuse what cannot be honoured.** An option the engine cannot enforce
  MUST return a Docker API error; it MUST NOT be accepted and silently
  ignored. Only an option that asks for no more confinement than a
  container already has MAY be accepted and change nothing;
  [LIMITATIONS](LIMITATIONS.md) lists them.
- **Tests run everything they name.** A test MUST NOT call `t.Skip` for a
  missing tool: install the tool in CI instead.
- **Flaky tests are bugs.** A flaky test's cause MUST be found and fixed,
  not retried. A test MUST wait on the event it needs (a Docker event, a
  health status, a connection), never on a fixed sleep.
- **Requirements use RFC 2119.** Docs and code comments use the RFC 2119
  key words, uppercase, for requirements and only for them. A document
  that uses them MUST carry RFC 2119's boilerplate paragraph, as this one
  does; a code comment follows the convention without it.

## Set up

You need:

- **macOS** on Apple silicon, for everything beyond the portable unit
  tests and the cross-build;
- **Go**, at the version `go.mod` names;
- **the Xcode Command Line Tools** (`xcode-select --install`), whose clang
  builds the container library and the spawn helper;
- **[Nix](https://nixos.org/download)**, to build the image catalog;
- **[ShellCheck](https://www.shellcheck.net)** (`brew install shellcheck`),
  for `scripts/lint.sh`;
- on Linux, libarchive's `bsdtar` (`apt-get install libarchive-tools`),
  which `images/tar`'s unit tests run; macOS ships it;
- for the end-to-end suite, the Docker CLI, Docker Compose, buildx,
  Podman, `podman-compose`, `crictl`, the Dev Containers CLI, and the
  toolchains the Testcontainers tests drive: Python 3, Java with Maven,
  Node.js, Bun and Rust's `cargo`:

  ```bash
  brew install docker docker-compose docker-buildx podman podman-compose cri-tools
  ```

  ```bash
  npm install -g @devcontainers/cli
  ```

  The Docker CLI finds Homebrew's Compose and buildx plugins only when
  told where they are ([USAGE](docs/USAGE.md#clients)):

  ```bash
  mkdir -p ~/.docker && echo "{\"cliPluginsExtraDirs\": [\"$(brew --prefix)/lib/docker/cli-plugins\"]}" > ~/.docker/config.json
  ```

Run the engine from a checkout; `fwsd` looks for `fws-shim` beside it
([USAGE](docs/USAGE.md#run-the-engine) has its flags):

```bash
go build -o bin/ ./cmd/fwsd ./cmd/fws-shim
```

```bash
bin/fwsd
```

```bash
export DOCKER_HOST=unix://$HOME/.fws/docker.sock
```

## Layout

[ARCHITECTURE](docs/ARCHITECTURE.md#packages) lists every Go package.
Beyond them:

- `images/`: the catalog's specs, Nix expressions and entry programs;
- `scripts/`: building, packing and publishing the catalog, vet, lint,
  fuzzing, the end-to-end shards, the docs' link check and the BuildKit
  sync;
- `third_party/`: the vendored BuildKit and its patches;
- `tests/e2e`: the end-to-end suite, a module of its own.

## Test

The checks CI runs, in the order to run them locally. Steps 1 to 3 run on
any machine; the unit tests' probes and the end-to-end suite need macOS.

1. **Formatting, the docs' links and the cross-build.**
   `scripts/check-links.py` (Python 3) checks that every relative Markdown
   link names a file that exists and, with a `#fragment`, a heading in it;
   it prints nothing when all hold.

   ```bash
   test -z "$(gofmt -l .)"
   ```

   ```bash
   python3 scripts/check-links.py
   ```

   ```bash
   GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build ./...
   ```

2. **Static checks** for the macOS build: vet, staticcheck
   (`go install honnef.co/go/tools/cmd/staticcheck@v0.8.2`;
   `staticcheck.conf` names the checks left out), govulncheck
   (`go install golang.org/x/vuln/cmd/govulncheck@v1.9.0`), and
   `scripts/lint.sh`, whose header lists the further checks it installs at
   pinned versions. CI also runs the first three on `tests/e2e` with
   `-tags e2e`. A `switch` over one of the module's enum types names every
   value or has a `default`; one partial by design MUST carry
   `//exhaustive:ignore` alone on the line above it and a comment saying
   why.

   ```bash
   GOOS=darwin GOARCH=arm64 scripts/vet.sh
   ```

   ```bash
   GOOS=darwin GOARCH=arm64 staticcheck $(go list ./... | grep -v /third_party/)
   ```

   ```bash
   GOOS=darwin GOARCH=arm64 govulncheck ./...
   ```

   ```bash
   GOOS=darwin GOARCH=arm64 scripts/lint.sh
   ```

3. **Fuzzing** of each `Fuzz` target for the time given; a failing input
   lands in its package's `testdata/fuzz` and runs with the tests after:

   ```bash
   scripts/fuzz.sh 30s
   ```

4. **Unit tests.** On Linux these are the portable ones; on macOS they also
   build the container library and run probes under the real sandbox:

   ```bash
   go test -race -count=3 ./...
   ```

5. **End to end, on macOS.** Build the catalog's image archives:

   ```bash
   scripts/build-images.sh images-out
   ```

   Most packages come from Nix's binary cache; a first build also compiles
   what no cache holds for darwin (the `prebuilt` groups below), which
   takes hours on one machine. Then run the whole suite:

   ```bash
   cd tests/e2e && FWS_E2E_IMAGES=../../images-out go test -tags e2e -v -count=1 -timeout 90m ./...
   ```

   or one shard of four, as CI runs it:

   ```bash
   cd tests/e2e && FWS_E2E_IMAGES=../../images-out go test -tags e2e -v -count=1 -timeout 75m -run "$(../../scripts/e2e-shard.sh 4 1)" ./...
   ```

   The suite starts its own engine under its own state directory, leaving
   `~/.fws` alone. That engine runs with `-debug`, loads an archive only
   when a test first asks for one of its images (`-image-archives`), and
   at the end prints the time it took to serve each endpoint.

### CI

`.github/workflows/ci.yml` runs on pull requests, pushes to `main` and by
hand. Each job waits for those its `needs:` names:

```mermaid
flowchart LR
  L["linux"] --> IM
  M["macos: macOS 15 and 26"] --> IM
  P["prebuilt: nine groups"] -->|"Nix store artifacts"| IM["images"]
  IM -->|"fws-images artifact"| E["e2e: four shards"]
  IM -->|"fws-images artifact"| PUB["publish: pushes to main only"]
  E --> PUB
  PUB -->|"crane push"| G["ghcr.io"]
```

- `linux`: formatting, the docs' links (`scripts/check-links.py`), the
  cross-build, the static checks, the portable unit tests, 30 s of each
  fuzz target, that the end-to-end shards hold every test once, and that
  `third_party/buildkit` matches its sync script.
- `macos`, on macOS 15 and 26:
  - the unit tests, then the probes again with the container library and
    spawn helper built under UndefinedBehaviorSanitizer (`FWS_CFLAGS`);
  - the C sources under extra warnings, and clang's static analyzer over
    the spawn helper;
  - two minutes of the path mapping fuzzer under AddressSanitizer and
    UndefinedBehaviorSanitizer (`TestPathMappingFuzz`; the printed
    `FWS_PATH_FUZZ_SEED` replays a run);
  - the jetsam and Network.framework experiments;
  - benchmarks of each interposed system call, a container's start and
    compiling a profile.
- `prebuilt`: what Nix builds from source that no cache holds for darwin,
  one group per runner (`scripts/build-images.sh --prebuilt GROUP`):
  MySQL; MariaDB; the `images/catalog` packages at releases nixpkgs lacks,
  in five groups (Qdrant, Meilisearch, InfluxDB, Gitea with Mailpit, and
  the tools); Kubernetes with etcd; and Consul. Each group is cached by
  its derivations and handed to `images` as an artifact; a stopped run
  keeps what it finished.
- `images`, after the three above: the catalog's archives, cached under a
  hash of the files the build reads (`scripts/build-images.sh --inputs`),
  so a push that changes none of them skips the build. Otherwise it
  restores the newest earlier catalog that the same `fws-mkimage` made
  (`--mkimage-digest`), rebuilds only the archives whose inputs changed
  (`fws-mkimage -reuse`), and checks that every tag
  `fws catalog -published` lists publishes to a local registry as a darwin
  image. `scripts/catalog-store.sh` packs the catalog, each layer once, for
  the cache and for the artifact the later jobs take.
- `e2e`: the end-to-end suite in four shards, each on its own runner.
  `scripts/e2e-shard.sh` spreads the tests by their durations in
  `tests/e2e/durations.txt` (an unlisted test counts as 30 seconds);
  refresh the file from a run's `--- PASS` lines when a test's time
  changes much. A failed shard prints the runner's crash reports and every
  distinct Seatbelt denial of its last 20 minutes;
  [SEATBELT](docs/SEATBELT.md) shows how to read the same locally.
- `publish`: on pushes to `main`, once the suite passes, the archives to
  `ghcr.io/e6qu/fws-*` (`scripts/publish-images.sh`).

## Change things

- **The Seatbelt profile.** A new rule goes in
  `internal/seatbelt/profile.go` and MUST come with a check of its text in
  `profile_test.go` and a probe that tries to break it in
  `sandbox_darwin_test.go`.
- **The container library.** `internal/pathmap/src/fwsroot.c` runs inside
  every container process, so:
  - It MUST build with `-Wall -Werror`; CI also compiles it and the spawn
    helper with `-Wextra -Wshadow -Wsign-compare`.
  - Its path and socket mapping MUST NOT take a lock libSystem might hold,
    so it MUST NOT call `snprintf`, `strtoul` or any other locale-aware
    function there.
  - It MUST NOT keep thread-local state.
  - Each behaviour MUST have a probe under `internal/pathmap/testdata`, run
    by `pathmap_darwin_test.go`.
  - `FWS_TRACE=1` in a container's environment traces its path mapping
    ([USAGE](docs/USAGE.md#tracing-paths)).
- **The Docker API.** An endpoint MUST answer as dockerd does, with the
  same status codes and error text, and a change MUST come with an
  end-to-end test that drives it through the Docker CLI or Compose.
- **An image or a release.** See
  [IMAGE-AUTHORING](docs/IMAGE-AUTHORING.md#catalog-images).
- **BuildKit.** Change the packages it copies with
  `scripts/sync-buildkit.sh`, and patches in `third_party/buildkit-patches`.
  `third_party/buildkit` MUST NOT be edited by hand: CI checks it matches
  the script's output.
- **The docs.** A change MUST update, in the same pull request, every
  document that describes what it changes. Each fact lives in one
  document, which the others link to; the
  [README](README.md#documentation) lists which document holds what.

## Write

- **Commit messages** SHOULD state the behaviour the change gives, in a
  sentence: "Stack members reach one another by name", not "Add member
  support".
- **Comments** SHOULD say what the code cannot: a constraint, a quirk of
  macOS or of Docker, a choice whose obvious alternative is wrong. They
  SHOULD NOT repeat what the next line already says.
- **Docs** SHOULD use the active voice and name things by their real names:
  Seatbelt, APFS, Docker Compose.

## Send a pull request

A pull request MUST describe what changed and how it is tested. Every CI
job MUST pass before review. A pull request is squash-merged under a
one-line title.
