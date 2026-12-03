# Use cases


Each use case is a complete walk-through: what it is for, what it needs,
every file in full, and every command in order, ending with how to clean
up. Each starts in a new, empty directory and assumes:

- Go's install directory is on `PATH` ([Install](USAGE.md#install)), the engine
  is running and `DOCKER_HOST` names its socket
  ([Run the engine](USAGE.md#run-the-engine));
- the Docker CLI and the plugins it uses are installed ([Clients](USAGE.md#clients));
- `fws_get`, from [Get images](USAGE.md#get-images), is defined in the shell. Each
  use case names the images it needs.

The end-to-end suite (`tests/e2e`) runs the same invocations; a use case
names the test that does where there is one.

- [Start the engine and run a first container](#start-the-engine-and-run-a-first-container)
- [A web app with Postgres and Redis on Compose](#a-web-app-with-postgres-and-redis-on-compose)
- [Build images FROM the catalog and publish them](#build-images-from-the-catalog-and-publish-them)
- [Integration tests with Testcontainers](#integration-tests-with-testcontainers)
- [A dev container for a Node.js project](#a-dev-container-for-a-nodejs-project)
- [A dev container for a Rust project, with a feature of its own](#a-dev-container-for-a-rust-project-with-a-feature-of-its-own)
- [End-to-end tests with Playwright](#end-to-end-tests-with-playwright)
- [Docker in Docker and Docker outside of Docker](#docker-in-docker-and-docker-outside-of-docker)
- [A local Kubernetes cluster with kind](#a-local-kubernetes-cluster-with-kind)
- [A k3s cluster from Testcontainers](#a-k3s-cluster-from-testcontainers)
- [Podman: the remote client, pods and kube play](#podman-the-remote-client-pods-and-kube-play)
- [Networks, published ports and egress](#networks-published-ports-and-egress)
- [Hold containers to resource limits](#hold-containers-to-resource-limits)
- [Volumes, bind mounts, docker cp and backups](#volumes-bind-mounts-docker-cp-and-backups)
- [Health checks, restarts and docker wait](#health-checks-restarts-and-docker-wait)
- [A sandboxed graphical application](#a-sandboxed-graphical-application)
- [AWS Lambda functions locally](#aws-lambda-functions-locally)
- [CI on GitHub Actions' macOS runners](#ci-on-github-actions-macos-runners)
- [A troubleshooting walk-through](#a-troubleshooting-walk-through)

## Start the engine and run a first container

From nothing to a container answering on a port: install the engine, start
it, get an image and run it the ways Docker runs one.

**Needs:** a Mac with Apple silicon, Go, the Xcode Command Line Tools and
the Docker CLI ([Install](USAGE.md#install)).

Install the commands, put Go's install directory on `PATH` (add the same
line to `~/.zshrc` to keep it, [Install](USAGE.md#install)), and start the engine
in the background:

```bash
go install github.com/e6qu/fun-with-sandboxes/cmd/...@latest
```

```bash
export PATH="$(go env GOPATH)/bin:$PATH"
```

```bash
nohup fwsd > ~/fwsd.log 2>&1 &
```

```bash
export DOCKER_HOST=unix://$HOME/.fws/docker.sock
```

Wait until it answers; `~/fwsd.log` says why if it never does:

```bash
until docker version > /dev/null 2>&1; do sleep 1; done
```

The server reports macOS:

```bash
docker version --format '{{.Server.Os}}'
```

```
darwin
```

List what the catalog holds, then get Python under its `fws/` name, and
define `fws_get` ([Get images](USAGE.md#get-images)) for the images that follow:

```bash
fws catalog language
```

```bash
docker pull ghcr.io/e6qu/fws-python:3.14 && docker tag ghcr.io/e6qu/fws-python:3.14 fws/python:3.14
```

```bash
fws_get() { for i in "$@"; do docker pull "ghcr.io/e6qu/fws-$i" && docker tag "ghcr.io/e6qu/fws-$i" "fws/$i" || return; done; }
```

Run a command and exit:

```bash
docker run --rm fws/python:3.14 python3 -c 'import platform; print("hello from", platform.system(), platform.machine())'
```

```
hello from Darwin arm64
```

Run a server in the background, publish its port on loopback, and talk to
it:

```bash
docker run -d --name web -p 127.0.0.1:8000:8000 fws/python:3.14 python3 -m http.server 8000
```

```bash
curl -sI http://127.0.0.1:8000/
```

```bash
docker ps --filter name=web
```

```bash
docker logs web
```

```bash
docker exec web python3 -c 'import socket; print(socket.gethostname())'
```

```bash
docker stats --no-stream web
```

An interactive shell, in the catalog's base image:

```bash
fws_get base:1
```

```bash
docker run -it --rm fws/base:1
```

Clean up, and stop the engine (`SIGTERM` stops every container first):

```bash
docker rm -f web
```

```bash
pkill -x fwsd
```

## A web app with Postgres and Redis on Compose

A Node.js service that counts visits in Postgres and hits in Redis, built
from a Dockerfile and run with its databases as a Compose project; then
edited live with `docker compose watch`, run twice side by side, and taken
down with and without its data. `TestComposeWatch` and
`TestTestcontainersCompose` run the same Compose features.

**Needs:** `fws_get node:24 postgres:16 redis:8`; Docker Compose.

Create the project, named `visits` after its directory:

```bash
mkdir visits && cd visits && mkdir src
```

`package.json`:

```json
{
  "name": "visits",
  "private": true,
  "type": "module",
  "scripts": {"start": "node src/server.js"},
  "dependencies": {"pg": "^8", "redis": "^5"}
}
```

`src/server.js`:

```js
import http from "node:http";
import pg from "pg";
import { createClient } from "redis";

// fws/postgres allows ten connections; keep the pool small.
const db = new pg.Pool({ connectionString: process.env.DATABASE_URL, max: 2 });
const cache = await createClient({ url: process.env.REDIS_URL }).connect();
await db.query("CREATE TABLE IF NOT EXISTS visits (at timestamptz NOT NULL DEFAULT now())");

http.createServer(async (req, res) => {
  if (req.url === "/healthz") {
    res.end("ok\n");
    return;
  }
  await db.query("INSERT INTO visits DEFAULT VALUES");
  const { rows } = await db.query("SELECT count(*)::int AS visits FROM visits");
  const hits = await cache.incr("hits");
  res.setHeader("content-type", "application/json");
  res.end(JSON.stringify({ greeting: "hello", visits: rows[0].visits, hits }) + "\n");
}).listen(3000, () => console.log("listening on 3000"));
```

`Dockerfile`; `npm install` reaches the npm registry through the build's
egress proxy:

```dockerfile
FROM fws/node:24
WORKDIR /app
COPY package.json ./
RUN npm install --no-audit --no-fund
COPY src ./src
EXPOSE 3000
CMD ["node", "src/server.js"]
```

`.dockerignore`:

```
node_modules
```

`compose.yaml`. The databases' images carry health checks, so `web` waits
for them; `develop.watch` says what `docker compose watch` does with each
change:

```yaml
services:
  web:
    build: .
    environment:
      DATABASE_URL: postgres://postgres:secret@db:5432/app
      REDIS_URL: redis://cache:6379
    ports:
      - "127.0.0.1:${WEB_PORT:-3000}:3000"
    healthcheck:
      test: ["CMD", "curl", "-fsS", "http://127.0.0.1:3000/healthz"]
      interval: 2s
    depends_on:
      db: {condition: service_healthy}
      cache: {condition: service_healthy}
    develop:
      watch:
        - action: sync+restart
          path: ./src
          target: /app/src
        - action: rebuild
          path: package.json
  db:
    image: fws/postgres:16
    environment:
      POSTGRES_PASSWORD: secret
      POSTGRES_DB: app
    volumes:
      - pgdata:/var/lib/postgresql/data
  cache:
    image: fws/redis:8
    volumes:
      - redisdata:/data
volumes:
  pgdata: {}
  redisdata: {}
```

Build and start the project, and wait for every service to be healthy:

```bash
docker compose up -d --build --wait
```

```bash
docker compose ps
```

```bash
curl -s http://127.0.0.1:3000/
```

```
{"greeting":"hello","visits":1,"hits":1}
```

The services' logs, and commands in them:

```bash
docker compose logs web
```

```bash
docker compose exec db psql -U postgres -d app -c 'SELECT count(*) FROM visits'
```

```bash
docker compose exec cache redis-cli get hits
```

Edit the code while it runs. Start watching, in a second terminal:

```bash
docker compose watch --no-up
```

Change the greeting; Compose copies `src` into the container and restarts
the service, and its log says `Syncing` and then that the service
restarted:

```bash
sed -i '' 's/greeting: "hello"/greeting: "hello again"/' src/server.js
```

```bash
curl -s http://127.0.0.1:3000/
```

```
{"greeting":"hello again","visits":2,"hits":2}
```

A change to `package.json` rebuilds the image and recreates the service.
`Ctrl-C` stops watching. `docker compose watch` without `--no-up` builds
and starts the project itself first.

A second copy of the project runs beside the first, under another project
name, with containers, network, volumes and a block of host ports of its
own:

```bash
WEB_PORT=3001 docker compose -p visits-2 up -d --build --wait
```

```bash
curl -s http://127.0.0.1:3001/
```

```
{"greeting":"hello again","visits":1,"hits":1}
```

Clean up. `down` keeps the named volumes, so data outlives the containers;
`down -v` removes them:

```bash
docker compose -p visits-2 down -v
```

```bash
docker compose down && docker volume ls --filter label=com.docker.compose.project=visits
```

```bash
docker compose down -v
```

## Build images FROM the catalog and publish them

Images of your own build `FROM` the catalog's darwin images: `fws/base`
where you would use Alpine or Debian, and a language image for a toolchain.
Builds run on the engine's BuildKit, `RUN` steps under Seatbelt, with the
internet through a build-only proxy. `TestShellImages`, `TestBuildKit`,
`TestRustToolchain` and `TestRegistryLoginAndImport` run the same steps.

**Needs:** `fws_get base:1 python:3.14 rust:1.100 toolbox:1`; buildx.

Each of the three images is a project of its own, in a directory of its
own.

### A shell tool FROM fws/base

`fws/base` has `bash`, `curl`, `git`, `jq` and the everyday commands, and
no package manager ([IMAGES](IMAGES.md#fwsbase)).

```bash
mkdir stars && cd stars
```

`stars.sh`:

```bash
#!/bin/bash
set -euo pipefail
curl -fsS "https://api.github.com/repos/$1" | jq -r '"\(.full_name): \(.stargazers_count) stars"'
```

`Dockerfile`:

```dockerfile
FROM fws/base:1
COPY stars.sh /usr/local/bin/stars
RUN chmod 755 /usr/local/bin/stars
ENTRYPOINT ["stars"]
```

```bash
docker build -t stars:1 .
```

```bash
docker run --rm stars:1 golang/go
```

### A Python service FROM fws/python

pip is installed with `python3 -m ensurepip`; packages come from PyPI
through the build's egress proxy. There is no compiler in `fws/python`, so
packages need macOS wheels or to be pure Python.

```bash
mkdir ../flask && cd ../flask
```

`requirements.txt`:

```
flask>=3.1
```

`app.py`:

```python
from flask import Flask

app = Flask(__name__)


@app.get("/")
def index():
    return {"message": "hello from flask"}


if __name__ == "__main__":
    app.run(host="0.0.0.0", port=8000)
```

`Dockerfile`:

```dockerfile
FROM fws/python:3.14
WORKDIR /app
COPY requirements.txt ./
RUN python3 -m ensurepip && python3 -m pip install --no-cache-dir -r requirements.txt
COPY app.py ./
EXPOSE 8000
CMD ["python3", "app.py"]
```

```bash
docker build -t hello-flask:1 .
```

```bash
docker run -d --name flask -p 127.0.0.1:8000:8000 hello-flask:1
```

```bash
curl -s http://127.0.0.1:8000/
```

```
{"message":"hello from flask"}
```

```bash
docker rm -f flask
```

### A Rust binary in a multi-stage build

The binary is built in `fws/rust`, with the crate registry in a cache
mount that later builds reuse, and copied into `fws/base`. A third stage
holds the binary alone, for `--output` to write it to the host.

```bash
mkdir -p ../hello/src && cd ../hello
```

`Cargo.toml`:

```toml
[package]
name = "hello"
version = "0.1.0"
edition = "2024"
```

`src/main.rs`:

```rust
fn main() {
    println!("hello from {} {}", std::env::consts::OS, std::env::consts::ARCH);
}
```

`.dockerignore`:

```
target
```

`Dockerfile`:

```dockerfile
FROM fws/rust:1.100 AS build
WORKDIR /src
COPY . .
RUN --mount=type=cache,target=/usr/local/cargo/registry cargo build --release

FROM scratch AS bin
COPY --from=build /src/target/release/hello /hello

FROM fws/base:1
COPY --from=build /src/target/release/hello /usr/local/bin/hello
CMD ["hello"]
```

```bash
docker buildx build --load -t hello:1 .
```

```bash
docker run --rm hello:1
```

```
hello from macos aarch64
```

```bash
docker image inspect -f '{{.Os}}/{{.Architecture}}' hello:1
```

```
darwin/arm64
```

The binary is a macOS binary, so the one the `bin` stage holds runs on the
Mac itself:

```bash
docker buildx build --target bin --output type=local,dest=out .
```

```bash
./out/hello
```

### Push to a local registry

`fws/toolbox` serves a registry that keeps what is pushed to it in memory,
as the end-to-end suite runs one for kind (`TestKindLocalRegistry`). The
engine speaks plain HTTP to a registry on `localhost`:

```bash
docker run -d --name registry -p 127.0.0.1:5000:5000 fws/toolbox:1 registry 0.0.0.0:5000
```

```bash
docker tag hello:1 localhost:5000/hello:1 && docker push localhost:5000/hello:1
```

```bash
docker rmi localhost:5000/hello:1 && docker pull localhost:5000/hello:1
```

### Push to GitHub's registry

Log in with a token that may write packages, then tag and push. The image
is `darwin/arm64`; it runs on fws engines alone.

```bash
echo "$GHCR_TOKEN" | docker login ghcr.io -u your-user --password-stdin
```

```bash
docker tag hello:1 ghcr.io/your-user/hello:1 && docker push ghcr.io/your-user/hello:1
```

`docker save hello:1 -o hello.tar` and `docker load -i hello.tar` carry an
image to another Mac without a registry.

Clean up:

```bash
docker rm -f registry && docker rmi stars:1 hello-flask:1 hello:1 localhost:5000/hello:1
```

A service in an image MUST follow the container contract, finding its paths
and ports through the container library;
[IMAGE-AUTHORING](IMAGE-AUTHORING.md) explains it, what an image can and
cannot hold, and how to add an image to the catalog.

## Integration tests with Testcontainers

A test that starts Postgres and Redis for itself, in each language
Testcontainers serves, as `TestTestcontainersPython`,
`TestTestcontainersJava`, `TestTestcontainersNode` and
`TestTestcontainersRust` run them, and as `services_test.go` runs Go's
modules. [Testcontainers](USAGE.md#testcontainers) lists the settings each library
needs.

**Needs:** `fws_get postgres:16 redis:8 ryuk:0.14.0`, the language's
toolchain on the Mac, and `DOCKER_HOST` exported in the shell that runs the
tests. Each language's project is a directory of its own. Tag the reaper
as the version your library runs:

```bash
docker tag fws/ryuk:0.14.0 testcontainers/ryuk:0.14.0
```

Containers start in well under a second, so each test can start its own
rather than share one.

### Testcontainers for Go

```bash
go mod init example.com/store
```

`store_test.go`:

```go
package store_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	goredis "github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/modules/redis"
)

func TestStore(t *testing.T) {
	ctx := context.Background()

	pg, err := postgres.Run(ctx, "fws/postgres:16",
		postgres.WithDatabase("app"), postgres.WithPassword("secret"), postgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, pg)
	if err != nil {
		t.Fatal(err)
	}
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var two int
	if err := conn.QueryRow(ctx, "SELECT 1 + 1").Scan(&two); err != nil || two != 2 {
		t.Fatalf("SELECT 1 + 1: %d, %v", two, err)
	}

	rd, err := redis.Run(ctx, "fws/redis:8")
	testcontainers.CleanupContainer(t, rd)
	if err != nil {
		t.Fatal(err)
	}
	uri, err := rd.ConnectionString(ctx)
	if err != nil {
		t.Fatal(err)
	}
	opts, err := goredis.ParseURL(uri)
	if err != nil {
		t.Fatal(err)
	}
	client := goredis.NewClient(opts)
	defer client.Close()
	if err := client.Set(ctx, "greeting", "hello", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if got, _ := client.Get(ctx, "greeting").Result(); got != "hello" {
		t.Fatalf("GET greeting: %q", got)
	}
}
```

```bash
go get github.com/testcontainers/testcontainers-go@v0.45.0 github.com/testcontainers/testcontainers-go/modules/postgres@v0.45.0 github.com/testcontainers/testcontainers-go/modules/redis@v0.45.0 github.com/jackc/pgx/v5 github.com/redis/go-redis/v9
```

```bash
go test -v ./...
```

The reaper removes the containers if the test process dies.
`testcontainers.Run` with `network.WithNetwork`, for containers that reach
one another by alias, works the same way (`TestTestcontainersNetwork`).

### Testcontainers for Python

Testcontainers for Python 4.15.0 runs Ryuk 0.8.1; tag the catalog's reaper
under that name too:

```bash
docker tag fws/ryuk:0.14.0 testcontainers/ryuk:0.8.1
```

`test_store.py`:

```python
import psycopg
from testcontainers.community.postgres import PostgresContainer
from testcontainers.community.redis import RedisContainer
from testcontainers.core.container import DockerContainer
from testcontainers.core.network import Network


def test_postgres():
    # driver=None makes the URL psycopg 3 takes.
    with PostgresContainer("fws/postgres:16", driver=None) as pg:
        with psycopg.connect(pg.get_connection_url()) as conn:
            assert conn.execute("SELECT 1 + 1").fetchone()[0] == 2


def test_redis_on_a_network():
    with Network() as net:
        with RedisContainer("fws/redis:8").with_network(net).with_network_aliases("cache") as redis:
            client = redis.get_client()
            client.set("greeting", "hello")
            assert client.get("greeting") == b"hello"
            # Another container on the network reaches it by its alias.
            probe = DockerContainer("fws/redis:8").with_network(net).with_command(["redis-cli", "-h", "cache", "ping"])
            with probe:
                assert probe.wait() == 0
```

```bash
python3 -m venv venv && . venv/bin/activate
```

```bash
pip install testcontainers==4.15.0 redis 'psycopg[binary]' pytest
```

```bash
pytest -q
```

```
2 passed
```

### Testcontainers for Java

Testcontainers for Java refuses an engine whose `OSType` is not `linux`,
so the engine answers it with a blank one, which it accepts. Its startup
checks run `alpine`, a Linux image, so they MUST be turned off, with
`TESTCONTAINERS_CHECKS_DISABLE=true` or `checks.disable=true` in
`~/.testcontainers.properties`. It checks that a substitute image is
compatible, so a test names what `fws/postgres` stands for with
`asCompatibleSubstituteFor`.

`pom.xml`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<project xmlns="http://maven.apache.org/POM/4.0.0">
  <modelVersion>4.0.0</modelVersion>
  <groupId>example</groupId>
  <artifactId>store</artifactId>
  <version>1</version>
  <properties>
    <maven.compiler.release>17</maven.compiler.release>
    <project.build.sourceEncoding>UTF-8</project.build.sourceEncoding>
  </properties>
  <dependencyManagement>
    <dependencies>
      <dependency>
        <groupId>org.testcontainers</groupId>
        <artifactId>testcontainers-bom</artifactId>
        <version>2.0.5</version>
        <type>pom</type>
        <scope>import</scope>
      </dependency>
      <dependency>
        <groupId>org.junit</groupId>
        <artifactId>junit-bom</artifactId>
        <version>5.14.4</version>
        <type>pom</type>
        <scope>import</scope>
      </dependency>
    </dependencies>
  </dependencyManagement>
  <dependencies>
    <dependency>
      <groupId>org.testcontainers</groupId>
      <artifactId>testcontainers-postgresql</artifactId>
      <scope>test</scope>
    </dependency>
    <dependency>
      <groupId>org.junit.jupiter</groupId>
      <artifactId>junit-jupiter</artifactId>
      <scope>test</scope>
    </dependency>
    <dependency>
      <groupId>org.postgresql</groupId>
      <artifactId>postgresql</artifactId>
      <version>42.7.15</version>
      <scope>test</scope>
    </dependency>
    <dependency>
      <groupId>org.slf4j</groupId>
      <artifactId>slf4j-simple</artifactId>
      <version>2.0.20</version>
      <scope>test</scope>
    </dependency>
  </dependencies>
  <build>
    <plugins>
      <plugin>
        <groupId>org.apache.maven.plugins</groupId>
        <artifactId>maven-compiler-plugin</artifactId>
        <version>3.16.0</version>
      </plugin>
      <plugin>
        <groupId>org.apache.maven.plugins</groupId>
        <artifactId>maven-surefire-plugin</artifactId>
        <version>3.6.1</version>
      </plugin>
    </plugins>
  </build>
</project>
```

```bash
mkdir -p src/test/java/example
```

`src/test/java/example/StoreTest.java`:

```java
package example;

import static org.junit.jupiter.api.Assertions.assertEquals;

import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.sql.Connection;
import java.sql.DriverManager;
import java.sql.ResultSet;
import org.junit.jupiter.api.Test;
import org.testcontainers.containers.GenericContainer;
import org.testcontainers.containers.wait.strategy.Wait;
import org.testcontainers.postgresql.PostgreSQLContainer;
import org.testcontainers.utility.DockerImageName;

class StoreTest {
    static final DockerImageName POSTGRES =
        DockerImageName.parse("fws/postgres:16").asCompatibleSubstituteFor("postgres");

    @Test
    void postgres() throws Exception {
        try (PostgreSQLContainer pg = new PostgreSQLContainer(POSTGRES)) {
            pg.start();
            try (Connection c = DriverManager.getConnection(pg.getJdbcUrl(), pg.getUsername(), pg.getPassword());
                 ResultSet rs = c.createStatement().executeQuery("SELECT 1 + 1")) {
                rs.next();
                assertEquals(2, rs.getInt(1));
            }
        }
    }

    @Test
    void redis() throws Exception {
        try (GenericContainer<?> redis = new GenericContainer<>(DockerImageName.parse("fws/redis:8"))
                 .withExposedPorts(6379)
                 .waitingFor(Wait.forLogMessage(".*Ready to accept connections.*\\n", 1))) {
            redis.start();
            try (Socket s = new Socket(redis.getHost(), redis.getMappedPort(6379))) {
                s.getOutputStream().write("PING\r\n".getBytes(StandardCharsets.US_ASCII));
                var in = new BufferedReader(new InputStreamReader(s.getInputStream(), StandardCharsets.US_ASCII));
                assertEquals("+PONG", in.readLine());
            }
        }
    }
}
```

```bash
TESTCONTAINERS_CHECKS_DISABLE=true mvn -q test
```

It runs Ryuk privileged, which here gives the reaper an engine of its own
that it does not use; `TESTCONTAINERS_RYUK_CONTAINER_PRIVILEGED=false`
saves starting it.

### Testcontainers for Node.js and Bun

The same project runs under Node.js and under Bun.

`package.json`:

```json
{
  "name": "store",
  "private": true,
  "type": "module",
  "dependencies": {
    "@testcontainers/postgresql": "12.2.2",
    "@testcontainers/redis": "12.2.2",
    "pg": "8.23.1",
    "testcontainers": "12.2.2"
  }
}
```

`check.mjs`:

```js
import assert from "node:assert/strict";
import net from "node:net";
import pg from "pg";
import { PostgreSqlContainer } from "@testcontainers/postgresql";
import { RedisContainer } from "@testcontainers/redis";

const postgres = await new PostgreSqlContainer("fws/postgres:16").start();
try {
  const client = new pg.Client({ connectionString: postgres.getConnectionUri() });
  await client.connect();
  const { rows } = await client.query("SELECT 1 + 1 AS two");
  assert.equal(rows[0].two, 2);
  await client.end();
} finally {
  await postgres.stop();
}

const redis = await new RedisContainer("fws/redis:8").start();
try {
  const pong = await new Promise((resolve, reject) => {
    const s = net.connect(redis.getMappedPort(6379), redis.getHost());
    s.on("data", (b) => { s.end(); resolve(b.toString().trim()); });
    s.on("error", reject);
    s.write("PING\r\n");
  });
  assert.equal(pong, "+PONG");
} finally {
  await redis.stop();
}
console.log("passed");
```

```bash
npm install && node check.mjs
```

```bash
bun install && bun check.mjs
```

### testcontainers-rs

testcontainers-rs runs no reaper: a container goes when its handle is
dropped.

`Cargo.toml`:

```toml
[package]
name = "store"
version = "0.1.0"
edition = "2021"
publish = false

[dev-dependencies]
testcontainers = { version = "0.27", features = ["blocking"] }
testcontainers-modules = { version = "0.15", features = ["postgres", "redis", "blocking"] }
postgres = "0.19"
```

```bash
mkdir -p src tests && touch src/lib.rs
```

`tests/store.rs`:

```rust
use std::io::{BufRead, BufReader, Write};
use std::net::TcpStream;

use testcontainers::runners::SyncRunner;
use testcontainers::ImageExt;
use testcontainers_modules::{postgres::Postgres, redis::Redis};

#[test]
fn postgres() {
    let node = Postgres::default().with_name("fws/postgres").with_tag("16").start().unwrap();
    let url = format!(
        "host={} port={} user=postgres password=postgres dbname=postgres",
        node.get_host().unwrap(),
        node.get_host_port_ipv4(5432).unwrap()
    );
    let mut client = postgres::Client::connect(&url, postgres::NoTls).unwrap();
    let two: i32 = client.query_one("SELECT 1 + 1", &[]).unwrap().get(0);
    assert_eq!(two, 2);
}

#[test]
fn redis() {
    let cache = Redis::default().with_name("fws/redis").with_tag("8").start().unwrap();
    let addr = (cache.get_host().unwrap().to_string(), cache.get_host_port_ipv4(6379).unwrap());
    let mut s = TcpStream::connect(addr).unwrap();
    s.write_all(b"PING\r\n").unwrap();
    let mut line = String::new();
    BufReader::new(&s).read_line(&mut line).unwrap();
    assert_eq!(line.trim_end(), "+PONG");
}
```

```bash
cargo test -- --test-threads=1
```

Clean up: each library removes what it started. The reaper's own
container goes by itself a few seconds after the test process ends.

## A dev container for a Node.js project

A Node.js project developed inside `fws/node`, with the Dev Containers CLI
and with VS Code: the workspace mounted, dependencies installed after
creation, the server's port on the Mac. `TestDevcontainerUp`,
`TestDevcontainerAppPort`, `TestDevcontainerLifecycle` and
`TestVSCodeDevContainersCustomizations` run the same settings.

**Needs:** `fws_get node:24`; the Dev Containers CLI
(`npm install -g @devcontainers/cli`); for the second half, VS Code with
the Dev Containers extension.

`package.json`:

```json
{
  "name": "hello",
  "private": true,
  "type": "module",
  "scripts": {"start": "node src/server.js", "test": "node --test"}
}
```

`src/server.js`:

```js
import http from "node:http";

export const greet = (name) => `hello, ${name}`;

if (process.argv[1] === new URL(import.meta.url).pathname) {
  http.createServer((req, res) => res.end(greet("dev container") + "\n")).listen(3000);
}
```

`test/greet.test.js`:

```js
import test from "node:test";
import assert from "node:assert/strict";
import { greet } from "../src/server.js";

test("greets", () => assert.equal(greet("you"), "hello, you"));
```

`.devcontainer/devcontainer.json`. `appPort` publishes the container's
port 3000 on the Mac's loopback; the lifecycle commands run in the
container:

```json
{
  "name": "hello",
  "image": "fws/node:24",
  "containerEnv": {"NODE_ENV": "development"},
  "postCreateCommand": "npm install",
  "postStartCommand": "node --version",
  "postAttachCommand": "echo attached",
  "appPort": ["127.0.0.1:3000:3000"],
  "customizations": {
    "vscode": {
      "extensions": ["dbaeumer.vscode-eslint"],
      "settings": {"editor.formatOnSave": true}
    }
  }
}
```

With the CLI, create the container and run the tests in it:

```bash
devcontainer up --workspace-folder .
```

```bash
devcontainer exec --workspace-folder . npm test
```

Start the server in the background; the process outlives the `exec`:

```bash
devcontainer exec --workspace-folder . sh -c 'nohup npm start > /tmp/server.log 2>&1 &'
```

```bash
curl -s http://127.0.0.1:3000/
```

```
hello, dev container
```

`devcontainer up` again reopens the same container;
`--remove-existing-container` rebuilds it from scratch:

```bash
devcontainer up --workspace-folder . --remove-existing-container
```

In VS Code, start it where it sees the engine (`code .` from a shell with
`DOCKER_HOST` set, or after `docker context use fws`), and run **Dev
Containers: Reopen in Container**. VS Code installs its macOS server and
the extensions `customizations.vscode` names, applies the settings, runs
`postAttachCommand`, and lends the container your Git configuration and
SSH agent. A port listed in `forwardPorts` instead of `appPort` is
forwarded by VS Code rather than published by the engine.

Clean up: the CLI labels the container with the workspace's path:

```bash
docker rm -f $(docker ps -aq --filter label=devcontainer.local_folder="$PWD")
```

## A dev container for a Rust project, with a feature of its own

A Rust project in `fws/rust`, with a named volume that keeps downloaded
crates across rebuilds, and a dev container feature of the workspace's own
that adds a `check` command. Features from the containers.dev collection
install Linux packages and fail; a feature whose `install.sh` installs
darwin programs, or scripts, works (`TestDevcontainerDockerfileAndFeature`,
`TestDevcontainerRegistryFeature`).

**Needs:** `fws_get rust:1.100`; the Dev Containers CLI.

Make the crate first, with the image's own cargo:

```bash
docker run --rm -v "$PWD:/app" -w /app fws/rust:1.100 cargo init --vcs none --name hello .
```

`.devcontainer/check/devcontainer-feature.json`:

```json
{
  "id": "check",
  "version": "1.0.0",
  "name": "check",
  "options": {"clippy": {"type": "string", "default": "-D warnings"}},
  "containerEnv": {"CHECK_INSTALLED": "1"}
}
```

`.devcontainer/check/install.sh`; a feature's options reach it as
upper-case variables:

```bash
#!/bin/sh
set -e
cat > /usr/local/bin/check <<EOF
#!/bin/sh
set -e
cargo fmt --check
cargo clippy --all-targets -- $CLIPPY
cargo test
EOF
chmod 755 /usr/local/bin/check
```

`.devcontainer/devcontainer.json`:

```json
{
  "name": "rust",
  "image": "fws/rust:1.100",
  "features": {"./check": {"clippy": "-D warnings"}},
  "mounts": ["source=cargo-registry,target=/usr/local/cargo/registry,type=volume"],
  "postCreateCommand": "cargo fetch"
}
```

The CLI builds an image with the feature through buildx, then starts it:

```bash
devcontainer up --workspace-folder .
```

```bash
devcontainer exec --workspace-folder . check
```

```bash
devcontainer exec --workspace-folder . cargo run
```

Rebuilding keeps the crates in the `cargo-registry` volume:

```bash
devcontainer up --workspace-folder . --remove-existing-container
```

Clean up:

```bash
docker rm -f $(docker ps -aq --filter label=devcontainer.local_folder="$PWD") && docker volume rm cargo-registry
```

## End-to-end tests with Playwright

Playwright's test runner over a project's specs, with Chromium in a plain
container and Firefox in one granted the user's session, as
`TestPlaywrightTest` runs them; then against a service of a Compose
project.

**Needs:** `fws_get playwright:1.65`. No Node.js on the Mac: the image's
own `@playwright/test` runs the specs.

`playwright.config.ts`:

```ts
import { defineConfig, devices } from "@playwright/test";

export default defineConfig({
  reporter: "list",
  use: { baseURL: process.env.BASE_URL, video: "on", screenshot: "on" },
  projects: [
    { name: "chromium", use: { ...devices["Desktop Chrome"] } },
    { name: "firefox", use: { ...devices["Desktop Firefox"] } },
  ],
});
```

`tests/page.spec.ts`:

```ts
import { test, expect } from "@playwright/test";

test("renders a page", async ({ page, browserName }) => {
  await page.setContent(`<title>rendered in fws</title><p id=p>painted by ${browserName}</p>`);
  await expect(page).toHaveTitle("rendered in fws");
  await expect(page.locator("#p")).toHaveText(`painted by ${browserName}`);
});
```

Chromium runs in a container like any other:

```bash
docker run --rm -v "$PWD:/app" fws/playwright:1.65 npx playwright test --project chromium --output test-results/chromium
```

It ends with `1 passed`.

macOS Firefox starts AppKit even headless, so it MUST run in a container
granted the user's session, as your user:

```bash
docker run --rm --security-opt seatbelt=gui --user "$(id -u):$(id -g)" -e HOME=/tmp -v "$PWD:/app" fws/playwright:1.65 npx playwright test --project firefox --output test-results/firefox
```

Screenshots and videos land in `test-results/` in the project.

To test the Compose project of
[A web app with Postgres and Redis on Compose](#a-web-app-with-postgres-and-redis-on-compose),
with that project up, add a spec that visits the service, and run the
tests on the project's network, `visits_default`, with the service's name
in `BASE_URL`:

`tests/visits.spec.ts`:

```ts
import { test, expect } from "@playwright/test";

test("counts visits", async ({ page }) => {
  test.skip(!process.env.BASE_URL, "BASE_URL names the app");
  await page.goto("/");
  await expect(page.locator("body")).toContainText('"hits"');
});
```

```bash
docker run --rm --network visits_default -e BASE_URL=http://web:3000 -v "$PWD:/app" fws/playwright:1.65 npx playwright test --project chromium
```

There is no WebKit and no headed or full Chromium
([IMAGES](IMAGES.md#fwsplaywright)). The same image serves a dev
container, `{"image": "fws/playwright:1.65"}`, where
`devcontainer exec --workspace-folder . npx playwright test --project chromium`
runs the specs (`TestDevcontainerPlaywright`).

Clean up:

```bash
rm -rf test-results
```

## Docker in Docker and Docker outside of Docker

Two ways to run Docker from a container. Docker in Docker gives a
container an engine of its own, for a CI job that builds and runs
containers in isolation; Docker outside of Docker hands a container the
engine's own socket, so what it starts are its siblings. `TestDockerInDocker`,
`TestDockerInDockerTLS` and `TestDevcontainerDockerOutsideOfDocker` run
both.

**Needs:** `fws_get dind:29 python:3.14`.

### An engine of its own

`--privileged` gives the container an engine of its own, nothing more.
`-e DOCKER_TLS_CERTDIR=` serves the nested engine without TLS:

```bash
docker run -d --privileged --name dind -e DOCKER_TLS_CERTDIR= fws/dind:29
```

Its `dockerd` logs `API listen on` once it serves; wait for it:

```bash
until docker logs dind 2>&1 | grep 'API listen on'; do sleep 1; done
```

```bash
docker exec dind docker version --format '{{.Server.Os}}'
```

```
darwin
```

The nested engine pulls on its own; give it an image from the outer one:

```bash
docker save fws/python:3.14 | docker exec -i dind docker load
```

```bash
docker exec dind docker run --rm fws/python:3.14 python3 -c 'print("nested")'
```

Compose runs in it too. Copy a project in and bring it up:

`compose.yaml`:

```yaml
services:
  web:
    image: fws/python:3.14
    command: ["python3", "-m", "http.server", "8000"]
    ports: ["8000:8000"]
```

```bash
docker exec dind mkdir -p /work && docker cp compose.yaml dind:/work/compose.yaml
```

```bash
docker exec dind docker compose -f /work/compose.yaml -p inner up -d
```

```bash
docker exec dind docker ps --format '{{.Names}}'
```

The outer engine does not list the nested engine's containers:

```bash
docker ps --format '{{.Names}}'
```

Removing the container removes its engine and everything in it:

```bash
docker rm -f dind
```

With TLS, as Docker's image serves by default, the daemon makes its
certificates in `/certs`; publish 2376 and use the client certificate:

```bash
docker run -d --privileged --name dind-tls -p 127.0.0.1::2376 fws/dind:29
```

```bash
until docker logs dind-tls 2>&1 | grep -q 'API listen on .*:2376'; do sleep 1; done
```

```bash
mkdir -p certs && docker cp dind-tls:/certs/client/. certs
```

The certificates name `localhost`:

```bash
docker --tlsverify --tlscacert certs/ca.pem --tlscert certs/cert.pem --tlskey certs/key.pem -H "tcp://localhost:$(docker port dind-tls 2376 | cut -d: -f2)" version --format '{{.Server.Os}}'
```

```bash
docker rm -f dind-tls && rm -rf certs
```

Testcontainers for Go's DinD module runs
`fws/dind:29` the same way (`TestTestcontainersDinD`).

### The engine's own socket

Mount the engine's socket at `/var/run/docker.sock`; `fws/dind`'s Docker
CLI, given a command, talks to it and starts no daemon:

```bash
docker run --rm -v "$HOME/.fws/docker.sock:/var/run/docker.sock" fws/dind:29 docker ps --format '{{.Names}}'
```

A sibling that mounts a workspace names it by its path on the Mac, which
the container does not see; pass it in:

```bash
docker run --rm -v "$HOME/.fws/docker.sock:/var/run/docker.sock" -e HOST_PWD="$PWD" fws/dind:29 sh -c 'docker run --rm -v "$HOST_PWD:/w" fws/python:3.14 python3 -c "import os; print(os.listdir(\"/w\"))"'
```

In a dev container, the same is two settings
([Docker outside of Docker](USAGE.md#docker-outside-of-docker)).

## A local Kubernetes cluster with kind

A two-node cluster with kind, an image of your own loaded into it,
deployed with `kubectl apply`, and reached through a NodePort and through
`kubectl port-forward`. `TestKindCluster` runs the same steps.

**Needs:** `fws_get kind-node:1.37 nginx:1`; kind and kubectl
(`brew install kind kubectl`).

An image to deploy, built `FROM fws/nginx:1`.

`index.html`:

```html
<!doctype html>
<title>site</title>
<p>served by kind on fws</p>
```

`Dockerfile`:

```dockerfile
FROM fws/nginx:1
COPY index.html /usr/share/nginx/html/index.html
```

```bash
docker build -t site:1 .
```

`kind.yaml`: a control plane and a worker, the worker's port 30080 on the
Mac's loopback:

```yaml
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes:
  - role: control-plane
  - role: worker
    extraPortMappings:
      - containerPort: 30080
        hostPort: 30080
        listenAddress: 127.0.0.1
```

```bash
kind create cluster --name dev --image fws/kind-node:1.37 --config kind.yaml
```

```bash
kubectl get nodes -o wide
```

The nodes pull nothing from Docker Hub; load the image into them:

```bash
kind load docker-image --name dev site:1
```

`site.yaml`:

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: site
spec:
  replicas: 2
  selector:
    matchLabels: {app: site}
  template:
    metadata:
      labels: {app: site}
    spec:
      containers:
        - name: nginx
          image: site:1
          imagePullPolicy: IfNotPresent
          ports:
            - containerPort: 80
          resources:
            limits: {memory: 128Mi, cpu: 500m}
---
apiVersion: v1
kind: Service
metadata:
  name: site
spec:
  type: NodePort
  selector: {app: site}
  ports:
    - port: 80
      targetPort: 80
      nodePort: 30080
```

```bash
kubectl apply -f site.yaml
```

```bash
kubectl rollout status deployment/site
```

Through the NodePort kind publishes:

```bash
curl -s http://127.0.0.1:30080/
```

Through `kubectl port-forward`, in a second terminal:

```bash
kubectl port-forward service/site 8080:80
```

```bash
curl -s http://127.0.0.1:8080/
```

Logs, a shell, and what a node holds:

```bash
kubectl logs -l app=site
```

The image has a shell but no `cat`; the shell reads the file:

```bash
kubectl exec deployment/site -- sh -c 'while IFS= read -r l; do echo "$l"; done < /usr/share/nginx/html/index.html'
```

```bash
docker exec dev-worker crictl images
```

Clean up:

```bash
kind delete cluster --name dev && docker rmi site:1
```

[kind](USAGE.md#kind) lists what else works, and
[LIMITATIONS](../LIMITATIONS.md#kubernetes) what differs.

## A k3s cluster from Testcontainers

A single-node cluster for a Go test, from Testcontainers' k3s module, as
`TestK3sModule` runs it: the module starts `fws/k3s`, hands back a
kubeconfig, and loads images into the node.

**Needs:** `fws_get k3s:1.37 nginx:1 ryuk:0.14.0`,
`docker tag fws/ryuk:0.14.0 testcontainers/ryuk:0.14.0`, Go.

```bash
go mod init example.com/cluster
```

`cluster_test.go`:

```go
package cluster_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/testcontainers/testcontainers-go"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
	"github.com/testcontainers/testcontainers-go/modules/k3s"
)

func TestCluster(t *testing.T) {
	ctx := context.Background()
	c, err := k3s.Run(ctx, "fws/k3s:1.37")
	testcontainers.CleanupContainer(t, c)
	if err != nil {
		t.Fatal(err)
	}

	// A kubeconfig for clients on the Mac, client-go's or kubectl's.
	kubeconfig, err := c.GetKubeConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "kubeconfig")
	if err := os.WriteFile(path, kubeconfig, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := c.LoadImages(ctx, "fws/nginx:1"); err != nil {
		t.Fatal(err)
	}
	kubectl := func(args ...string) string {
		t.Helper()
		code, r, err := c.Exec(ctx, append([]string{"k3s", "kubectl"}, args...), tcexec.Multiplexed())
		if err != nil {
			t.Fatalf("kubectl %v: %v", args, err)
		}
		b, _ := io.ReadAll(r)
		if code != 0 {
			t.Fatalf("kubectl %v: exit status %d\n%s", args, code, b)
		}
		return string(b)
	}
	kubectl("run", "web", "--image=fws/nginx:1", "--image-pull-policy=Never")
	kubectl("wait", "--for=condition=Ready", "--timeout=3m", "pod/web")
	t.Log(kubectl("get", "pods", "-o", "wide"))
}
```

```bash
go get github.com/testcontainers/testcontainers-go@v0.45.0 github.com/testcontainers/testcontainers-go/modules/k3s@v0.45.0
```

```bash
go test -v -timeout 10m ./...
```

The node MUST have an address outside loopback, which the default bridge
the module uses gives it. Traefik, ServiceLB, the metrics server and the
Helm controller are absent ([IMAGES](IMAGES.md#fwsk3s)).

## Podman: the remote client, pods and kube play

Podman's remote client, a pod whose members share a network, Kubernetes
YAML run with `podman kube play`, and a Compose file with
`podman-compose`. `TestPodmanRemote`, `TestPodmanInfraPod`,
`TestPodmanKubePlay` and `TestPodmanCompose` run the same steps.

**Needs:** `fws_get python:3.14 pause:3.10.2`; `brew install podman
podman-compose`. No Podman machine: the engine serves Podman's API.

```bash
export CONTAINER_HOST=unix://$HOME/.fws/docker.sock
```

```bash
podman --remote version
```

```bash
podman --remote run --rm fws/python:3.14 python3 -c 'print("from podman")'
```

A pod: its infra container runs `fws/pause`, and its members reach one
another on `localhost`:

```bash
podman --remote pod create --name web
```

```bash
podman --remote run -d --name web-server --pod web fws/python:3.14 python3 -m http.server 8000
```

```bash
podman --remote run --rm --pod web fws/python:3.14 python3 -c 'import time, urllib.request
for _ in range(50):
    try:
        print(urllib.request.urlopen("http://127.0.0.1:8000/").status); break
    except OSError:
        time.sleep(0.1)'
```

```
200
```

```bash
podman --remote pod ps
```

The pod stops, starts and is removed as one:

```bash
podman --remote pod stop web && podman --remote pod start web
```

```bash
podman --remote pod rm -f web
```

### Kubernetes YAML with kube play

`pod.yaml`: a ConfigMap's value in a variable, a claim's volume an init
container fills, and a server on host port 8000:

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: site-settings
data:
  greeting: hello from a ConfigMap
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: site-data
---
apiVersion: v1
kind: Pod
metadata:
  name: site
spec:
  volumes:
    - name: data
      persistentVolumeClaim:
        claimName: site-data
  initContainers:
    - name: prepare
      image: fws/python:3.14
      command: ["python3", "-c", "import os; open('/data/index.html', 'w').write(os.environ['GREETING'] + '\\n')"]
      env:
        - name: GREETING
          valueFrom:
            configMapKeyRef: {name: site-settings, key: greeting}
      volumeMounts:
        - {name: data, mountPath: /data}
  containers:
    - name: server
      image: fws/python:3.14
      command: ["python3", "-m", "http.server", "8000", "--directory", "/data"]
      ports:
        - containerPort: 8000
          hostPort: 8000
      volumeMounts:
        - {name: data, mountPath: /data}
      resources:
        limits: {memory: 128Mi}
```

```bash
podman --remote kube play pod.yaml
```

The init container runs first; the server answers once it has:

```bash
until curl -fs http://127.0.0.1:8000/; do sleep 1; done
```

```
hello from a ConfigMap
```

The pod's containers are named `<pod>-<container>`:

```bash
podman --remote logs site-server
```

```bash
podman --remote kube generate site
```

```bash
podman --remote kube down pod.yaml && podman --remote volume rm site-data
```

### podman-compose

`compose.yaml`:

```yaml
services:
  web:
    image: fws/python:3.14
    command: ["python3", "-m", "http.server", "8000"]
    healthcheck:
      test: ["CMD", "python3", "-c", "import urllib.request; urllib.request.urlopen('http://localhost:8000')"]
      interval: 1s
  client:
    image: fws/python:3.14
    command: ["python3", "-c", "import time; time.sleep(600)"]
```

```bash
podman-compose -p demo -f compose.yaml up -d
```

```bash
podman --remote wait --condition healthy demo_web_1
```

```bash
podman-compose -p demo -f compose.yaml exec client python3 -c "import urllib.request; print(urllib.request.urlopen('http://web:8000').status)"
```

```bash
podman-compose -p demo -f compose.yaml down
```

## Networks, published ports and egress

User-defined networks with subnets and aliases, published ports and who
may reach them, what containers may reach on the internet, and how fast.
`TestNetworkSubnets`, `TestSharedNetworks`, `TestIngressAllowList`,
`TestEgressAllowLists`, `TestNetworkDriverOptions` and `TestBandwidthLabels`
run the same settings.

**Needs:** `fws_get redis:8 python:3.14 base:1`.

### A network with a subnet and aliases

```bash
docker network create --subnet 172.30.0.0/24 app-net
```

```bash
docker run -d --name cache-1 --network app-net --network-alias cache --ip 172.30.0.10 fws/redis:8
```

Another member reaches it by its alias, its name or its address:

```bash
docker run --rm --network app-net fws/redis:8 redis-cli -h cache ping
```

```
PONG
```

```bash
docker run --rm --network app-net fws/redis:8 redis-cli -h 172.30.0.10 ping
```

```bash
docker network inspect app-net -f '{{range .Containers}}{{.Name}} {{.IPv4Address}}{{println}}{{end}}'
```

A running container joins and leaves networks:

```bash
docker run -d --name client fws/python:3.14 python3 -c 'import time; time.sleep(600)'
```

```bash
docker network connect app-net client && docker exec client python3 -c 'import socket; print(socket.gethostbyname("cache"))'
```

```bash
docker network disconnect app-net client
```

An `--internal` network has no internet access; one created with
`--opt com.docker.network.bridge.enable_icc=false` keeps its members from
reaching one another.

### Published ports and who may reach them

`-p 127.0.0.1::8000` publishes on a free loopback port, which `docker port`
reports:

```bash
docker run -d --name echo -p 127.0.0.1::8000 fws/python:3.14 python3 -m http.server 8000
```

```bash
curl -sI "http://$(docker port echo 8000)/"
```

The label `fws.ingress.allow` holds published ports to the addresses and
prefixes it names; a connection from anywhere else is refused:

```bash
docker run -d --name lan-only -p 8001:8000 --label fws.ingress.allow=192.168.0.0/16 fws/python:3.14 python3 -m http.server 8000
```

```bash
curl -sS --max-time 3 http://127.0.0.1:8001/ || echo refused
```

### What containers may reach on the internet

Containers reach the internet through their stack's egress proxy. The label
`fws.egress.allow` narrows what a container reaches:

```bash
docker run --rm --label fws.egress.allow=github.com:443 fws/base:1 curl -fsSI https://github.com/
```

```bash
docker run --rm --label fws.egress.allow=github.com:443 fws/base:1 curl -fsSI https://example.com/
```

```
curl: (56) CONNECT tunnel failed, response 403
```

A network's option of the same name narrows it for every member; a
destination is reached only when it is on every list that applies:

```bash
docker network create --opt fws.egress.allow='*.github.com,github.com' gh-only
```

```bash
docker run --rm --network gh-only fws/base:1 curl -fsSI https://api.github.com/
```

### Bandwidth

The labels `kubernetes.io/ingress-bandwidth` and
`kubernetes.io/egress-bandwidth` set a container's rate in bits a second.
A server that sends 4 MB, and a client held to 8 Mbit/s, about 1 MB a
second:

```bash
docker run -d --name blob --network app-net fws/python:3.14 python3 -c 'import http.server
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200); self.send_header("Content-Length", "4000000"); self.end_headers(); self.wfile.write(b"x" * 4000000)
http.server.HTTPServer(("0.0.0.0", 8000), H).serve_forever()'
```

```bash
docker run --rm --network app-net --label kubernetes.io/ingress-bandwidth=8M fws/python:3.14 python3 -c 'import os, time, urllib.request
os.environ.pop("http_proxy", None); os.environ.pop("HTTP_PROXY", None)
t = time.time(); n = len(urllib.request.urlopen("http://blob:8000").read()); print(n, "bytes in", round(time.time() - t, 1), "s")'
```

```
4000000 bytes in 4.0 s
```

Clean up:

```bash
docker rm -f cache-1 client echo lan-only blob && docker network rm app-net gh-only
```

## Hold containers to resource limits

Memory, CPU, process and disk limits, held by the container's supervisor
without cgroups, and changed on a running container with `docker update`.
`TestMemoryLimit`, `TestCPUQuota`, `TestPidsLimit`, `TestUlimits`,
`TestStorageQuota` and `TestPauseUnpauseUpdate` run the same limits.

**Needs:** `fws_get python:3.14 base:1`.

A process past `--memory` is killed and the container reports it:

```bash
docker run --name hog --memory 64m fws/python:3.14 python3 -c 'b = b"x" * (512 << 20); print("allocated")'; echo "exit $?"
```

```
exit 137
```

```bash
docker inspect -f '{{.State.ExitCode}} {{.State.OOMKilled}}' hog
```

```
137 true
```

`--cpus` holds a busy loop to its share:

```bash
docker run -d --name busy --cpus 0.5 fws/python:3.14 python3 -c 'while True: pass'
```

```bash
docker stats --no-stream --format '{{.Name}} {{.CPUPerc}} {{.MemUsage}} {{.PIDs}}' busy
```

`--pids-limit` counts processes; `fork` fails with `EAGAIN` at the limit:

```bash
docker run --rm --pids-limit 5 fws/python:3.14 python3 -c 'import os, time
n = 0
try:
    while n < 20:
        if os.fork() == 0:
            time.sleep(5); os._exit(0)
        n += 1
except OSError as e:
    print("fork", n + 1, "failed:", e.strerror)'
```

```
fork 5 failed: Resource temporarily unavailable
```

A health check's command is a process too, and counts against the limit.

`--ulimit nofile` and a disk quota on the container's root:

```bash
docker run --rm --ulimit nofile=256:256 fws/python:3.14 python3 -c 'import resource; print(resource.getrlimit(resource.RLIMIT_NOFILE))'
```

```bash
docker run --rm --storage-opt size=100M fws/base:1 dd if=/dev/zero of=/big bs=1M count=200
```

```
dd: error writing '/big': No space left on device
```

Change a running container's limits and restart policy:

```bash
docker run -d --name worker --memory 256m --cpus 2 --pids-limit 100 fws/python:3.14 python3 -m http.server 8000
```

```bash
docker update --memory 128m --cpus 1 --pids-limit 50 --restart on-failure:3 worker
```

```bash
docker inspect -f '{{.HostConfig.Memory}} {{.HostConfig.NanoCpus}} {{.HostConfig.PidsLimit}} {{.HostConfig.RestartPolicy.Name}}' worker
```

```
134217728 1000000000 50 on-failure
```

A running container's memory limit can be lowered, not raised; raising it,
or changing `--cpuset-cpus`, needs a stop first:

```bash
docker stop worker && docker update --memory 512m worker && docker start worker
```

`docker pause` stops every process with `SIGSTOP`; connections wait until
`docker unpause`.

Clean up:

```bash
docker rm -f hog busy worker
```

## Volumes, bind mounts, docker cp and backups

Data kept apart from a container: named volumes, host directories, files
copied in and out, and a volume's backup and restore.
`TestBindVolume`, `TestTmpfsVolume`, `TestVolumeSubpathAndNoCopy` and
`TestDockerCp` run the same mounts.

**Needs:** `fws_get postgres:16 base:1`.

A named volume outlives its containers:

```bash
docker volume create pgdata
```

```bash
docker run -d --name db -e POSTGRES_PASSWORD=secret -v pgdata:/var/lib/postgresql/data fws/postgres:16
```

```bash
until [ "$(docker inspect -f '{{.State.Health.Status}}' db)" = healthy ]; do sleep 1; done
```

```bash
docker exec db psql -U postgres -c 'CREATE TABLE notes (body text)' -c "INSERT INTO notes VALUES ('kept')"
```

```bash
docker rm -f db && docker run -d --name db -e POSTGRES_PASSWORD=secret -v pgdata:/var/lib/postgresql/data fws/postgres:16
```

```bash
until [ "$(docker inspect -f '{{.State.Health.Status}}' db)" = healthy ]; do sleep 1; done; docker exec db psql -U postgres -tAc 'SELECT body FROM notes'
```

```
kept
```

Back the volume up to a tarball on the Mac, with the server stopped, and
restore it into a new volume:

```bash
docker stop db
```

```bash
docker run --rm -v pgdata:/data:ro -v "$PWD:/backup" fws/base:1 tar -czf /backup/pgdata.tgz -C /data .
```

```bash
docker volume create pgdata-restored && docker run --rm -v pgdata-restored:/data -v "$PWD:/backup:ro" fws/base:1 tar -xzf /backup/pgdata.tgz -C /data
```

```bash
docker run -d --name db2 -e POSTGRES_PASSWORD=secret -v pgdata-restored:/var/lib/postgresql/data fws/postgres:16
```

A bind mount shares a directory of the Mac; `:ro` makes it read-only:

```bash
mkdir -p site && echo 'from the Mac' > site/index.html
```

```bash
docker run --rm -v "$PWD/site:/srv:ro" fws/base:1 cat /srv/index.html
```

A volume can stand for a host directory, as Compose's `driver_opts` asks:

```bash
docker volume create --opt type=none --opt o=bind --opt device="$PWD/site" site
```

```bash
docker run --rm -v site:/data fws/base:1 sh -c 'echo "written in a container" > /data/note' && cat site/note
```

`docker cp` copies into and out of a container, running or stopped:

```bash
docker run -d --name box fws/base:1 sleep 600
```

```bash
docker cp site/index.html box:/tmp/ && docker exec box cat /tmp/index.html
```

```bash
docker cp box:/tmp/index.html ./copied.html
```

`--tmpfs /scratch` gives a directory emptied at each start, and
`--read-only` makes the root read-only; `--mount type=image` mounts another
image's files.

Clean up:

```bash
docker rm -f db db2 box && docker volume rm pgdata pgdata-restored site && rm -rf site pgdata.tgz copied.html
```

## Health checks, restarts and docker wait

A container's health, what waits on it, and what the engine does when a
container exits. Health checks behave as in Docker, with Docker's events.

**Needs:** `fws_get python:3.14 base:1`.

A health check from the command line, probing the server on loopback:

```bash
docker run -d --name web --health-cmd 'python3 -c "import urllib.request; urllib.request.urlopen(\"http://localhost:8000\")"' --health-interval 5s --health-start-period 30s --health-start-interval 200ms fws/python:3.14 python3 -m http.server 8000
```

```bash
until [ "$(docker inspect -f '{{.State.Health.Status}}' web)" = healthy ]; do sleep 1; done; echo healthy
```

`docker events --filter event=health_status` streams each change of
health as it happens.

```bash
docker inspect -f '{{.State.Health.Status}} {{(index .State.Health.Log 0).ExitCode}}' web
```

The catalog's services carry health checks of their own, so
`docker compose up --wait` and `condition: service_healthy` wait for them;
`--no-healthcheck` turns an image's off.

A restart policy restarts a container that exits, with Docker's back-off.
`on-failure:3` tries three times:

```bash
docker run -d --name flaky --restart on-failure:3 fws/base:1 sh -c 'echo started; exit 1'
```

```bash
sleep 5; docker inspect -f '{{.RestartCount}} {{.State.Status}} {{.State.ExitCode}}' flaky
```

```
3 exited 1
```

```bash
docker logs flaky
```

`unless-stopped` and `always` restart a container whenever it exits, and
start it again when the engine starts, unless it was stopped by hand:

```bash
docker run -d --name keeper --restart unless-stopped fws/python:3.14 python3 -m http.server 8000
```

`docker wait` blocks until a container exits and prints its status:

```bash
docker run -d --name job fws/base:1 sh -c 'sleep 2; exit 7' && docker wait job
```

```
7
```

Clean up:

```bash
docker rm -f web flaky keeper job
```

## A sandboxed graphical application

A macOS application in a container: it opens its windows on your desktop
and uses the pasteboard, and reads none of your files but its mount.
`TestElectronInAContainer` runs this one.

**Needs:** `fws_get base:1`. The container MUST be granted the user's
session (`--security-opt seatbelt=gui`) and run as your user; a
Chromium-based application MUST run with `--no-sandbox`
([LIMITATIONS](../LIMITATIONS.md#isolation)).

Electron, as its project ships it for macOS:

```bash
curl -fsSLO https://github.com/electron/electron/releases/download/v38.2.0/electron-v38.2.0-darwin-arm64.zip
```

```bash
mkdir -p ~/electron && ditto -xk electron-v38.2.0-darwin-arm64.zip ~/electron
```

`~/electron/main.js`:

```js
const { app, BrowserWindow, clipboard } = require("electron");

app.whenReady().then(async () => {
  const win = new BrowserWindow({ width: 400, height: 300 });
  await win.loadURL("data:text/html,<title>drawn in fws</title><h1>drawn in a container</h1>");
  console.log("title", win.getTitle());
  clipboard.writeText("copied in a container");
});
app.on("window-all-closed", () => app.quit());
```

```bash
docker run --rm --security-opt seatbelt=gui --user "$(id -u):$(id -g)" -v ~/electron:/app fws/base:1 /app/Electron.app/Contents/MacOS/Electron --no-sandbox /app/main.js
```

A window opens. In another terminal, the pasteboard holds what the
container wrote:

```bash
pbpaste
```

```
copied in a container
```

Closing the window ends the container. The keychain stays denied, so an
application that keeps secrets there needs a fallback, such as VS Code's
`--use-mock-keychain` ([Graphical applications](USAGE.md#graphical-applications)).
When an application misbehaves, [Seatbelt's log](USAGE.md#seatbelt-denials) says
what it was refused.

Clean up:

```bash
rm -rf ~/electron electron-v38.2.0-darwin-arm64.zip
```

## AWS Lambda functions locally

A function's handler run under AWS's Runtime Interface Emulator, invoked
over HTTP as the Lambda base images take invocations. `TestLambdaPython`,
`TestLambdaNode` and `TestLambdaJava` run the same functions.

**Needs:** `fws_get lambda/python:3.14 lambda/nodejs:24 lambda/java:17`.

The emulator takes invocations on the container's port 8080 at
`/2015-03-31/functions/function/invocations`, and the image's one argument
is the handler.

### Python

`app.py`:

```python
import os


def handler(event, context):
    if event.get("fail"):
        raise ValueError("asked to fail")
    return {"greeting": "hello " + event["name"], "runtime": os.environ["AWS_EXECUTION_ENV"]}
```

```bash
docker run -d --name fn-py -p 127.0.0.1:9000:8080 -v "$PWD:/var/task:ro" fws/lambda/python:3.14 app.handler
```

```bash
curl -s -d '{"name": "lambda"}' http://127.0.0.1:9000/2015-03-31/functions/function/invocations
```

```
{"greeting": "hello lambda", "runtime": "AWS_Lambda_python3.14"}
```

A handler's exception comes back as Lambda reports it:

```bash
curl -s -d '{"fail": true}' http://127.0.0.1:9000/2015-03-31/functions/function/invocations
```

```bash
docker logs fn-py
```

### Node.js

`index.mjs`:

```js
export const handler = async (event, context) => ({
  greeting: "hello " + event.name,
  requestId: context.awsRequestId,
  runtime: process.env.AWS_EXECUTION_ENV,
});
```

```bash
docker run -d --name fn-node -p 127.0.0.1:9001:8080 -v "$PWD:/var/task:ro" fws/lambda/nodejs:24 index.handler
```

```bash
curl -s -d '{"name": "lambda"}' http://127.0.0.1:9001/2015-03-31/functions/function/invocations
```

### Java, built into an image

`fws/lambda/java` carries a JDK, so a build compiles the handler against
the runtime's libraries.

`App.java`:

```java
package example;

import com.amazonaws.services.lambda.runtime.Context;
import com.amazonaws.services.lambda.runtime.RequestHandler;

public class App implements RequestHandler<App.Request, App.Response> {
    public static class Request { public String name; }
    public static class Response { public String greeting; public String requestId; }

    public Response handleRequest(Request in, Context ctx) {
        Response r = new Response();
        r.greeting = "hello " + in.name;
        r.requestId = ctx.getAwsRequestId();
        return r;
    }
}
```

`Dockerfile`:

```dockerfile
FROM fws/lambda/java:17
COPY App.java ./
RUN ["javac", "-cp", "../runtime/lib/*", "-d", ".", "App.java"]
CMD ["example.App::handleRequest"]
```

```bash
docker buildx build --load -t fn-java:1 .
```

```bash
docker run -d --name fn-java -p 127.0.0.1:9002:8080 fn-java:1
```

```bash
curl -s -d '{"name": "lambda"}' http://127.0.0.1:9002/2015-03-31/functions/function/invocations
```

Clean up:

```bash
docker rm -f fn-py fn-node fn-java && docker rmi fn-java:1
```

## CI on GitHub Actions' macOS runners

A workflow that starts the engine on a GitHub-hosted Apple silicon runner,
gets the images a project's tests use, and runs them: Compose and
Testcontainers alike. The repository's own `e2e` job
(`.github/workflows/ci.yml`) does the same at scale.

**Needs:** a repository whose tests reach the engine through `DOCKER_HOST`.

`.github/workflows/test.yml`:

```yaml
name: test
on:
  push:
  pull_request:
jobs:
  test:
    runs-on: macos-15
    timeout-minutes: 30
    steps:
      - uses: actions/checkout@v5
      - uses: actions/setup-go@v6
        with:
          go-version: stable
      - name: install the Docker CLI, Compose and buildx
        run: |
          brew install docker docker-compose docker-buildx
          mkdir -p ~/.docker
          echo "{\"cliPluginsExtraDirs\": [\"$(brew --prefix)/lib/docker/cli-plugins\"]}" > ~/.docker/config.json
      - name: start fws
        run: |
          go install github.com/e6qu/fun-with-sandboxes/cmd/...@latest
          nohup "$(go env GOPATH)/bin/fwsd" > "$RUNNER_TEMP/fwsd.log" 2>&1 &
          echo "DOCKER_HOST=unix://$HOME/.fws/docker.sock" >> "$GITHUB_ENV"
          for _ in $(seq 60); do
            DOCKER_HOST=unix://$HOME/.fws/docker.sock docker version > /dev/null 2>&1 && exit 0
            sleep 1
          done
          cat "$RUNNER_TEMP/fwsd.log"
          exit 1
      - name: get the images
        run: |
          "$(go env GOPATH)/bin/fws" catalog -published postgres redis ryuk |
            while read -r name ref; do docker pull "$ref" && docker tag "$ref" "$name"; done
          docker tag fws/ryuk:0.14.0 testcontainers/ryuk:0.14.0
          # The web app's Dockerfile builds FROM fws/node:24.
          docker pull ghcr.io/e6qu/fws-node:24 && docker tag ghcr.io/e6qu/fws-node:24 fws/node:24
      - name: test
        run: go test ./...
      # A project with a compose.yaml, such as the web app above.
      - name: integration test with Compose
        run: |
          docker compose up -d --build --wait
          curl -fsS http://127.0.0.1:3000/
          docker compose down -v
      - name: the engine's log and Seatbelt's denials
        if: failure()
        run: |
          cat "$RUNNER_TEMP/fwsd.log"
          log show --last 20m --style compact --predicate 'sender == "Sandbox"' |
            sed -n 's/.*Sandbox: \([^(]*\)([0-9]*) \(deny.*\)/\1 \2/p' | sort | uniq -c | sort -rn
```

GitHub's macOS runners have the Xcode Command Line Tools, which `fwsd`
builds its container library with as it starts. The runners also carry
Python, Java with Maven, Node.js and rustup, so Testcontainers for those
languages needs only the reaper's tag of the version each runs
([Integration tests with Testcontainers](#integration-tests-with-testcontainers)).
To save the pulls on each run, `docker save` the images into an
`actions/cache` directory and start the engine with `-image-archives` on
it, which loads each the first time a test asks for it, as the
repository's CI does ([CONTRIBUTING](../CONTRIBUTING.md#ci)).

## A troubleshooting walk-through

How to find out why a container failed: what the engine refused, what the
sandbox denied, and where a program lost its way among paths.

**Needs:** `fws_get python:3.14 base:1`.

**An option the engine cannot honour** fails at create, with the reason;
nothing is silently ignored (`TestSettingsTheEngineRefuses`):

```bash
docker run --rm --oom-score-adj 500 fws/base:1 true
```

```
docker: Error response from daemon: OOM score adjustments are not supported …
```

[LIMITATIONS](../LIMITATIONS.md) lists every refusal and why. A Linux image
fails at pull, a multi-platform one with `image platforms (linux/amd64, …)
do not include the engine platform (darwin/arm64)` and a single-platform one with `image platform
(linux/amd64) does not match the engine platform (darwin/arm64)`: use the
catalog's, or build `FROM` it.

**The engine's view.** Restart the engine with `-debug` to log every API
request and the steps of each container's create and start:

```bash
pkill -x fwsd; while pgrep -x fwsd > /dev/null; do sleep 1; done; nohup fwsd -debug > ~/fwsd.log 2>&1 &
```

```bash
until docker version > /dev/null 2>&1; do sleep 1; done
```

```bash
docker run --rm fws/base:1 true && tail -n 20 ~/fwsd.log
```

**What the sandbox denied.** A container that fails with `Operation not
permitted`, or a program that gives up quietly, was most likely denied
something by Seatbelt. Watch the denials while it runs, in a second
terminal:

```bash
log stream --style compact --predicate 'sender == "Sandbox"'
```

```bash
docker run --rm fws/base:1 cat /Users/Shared/anything
```

The stream shows a line such as `Sandbox: cat(12345) deny(1)
file-read-data /Users/Shared/anything`: the process, the operation and
what it named. A container reads its root, its mounts and the macOS system
tree, not the rest of your files, so the fix is a mount (`-v`). Afterwards,
each distinct denial once:

```bash
log show --last 10m --style compact --predicate 'sender == "Sandbox"' | sed -n 's/.*Sandbox: \([^(]*\)([0-9]*) \(deny.*\)/\1 \2/p' | sort | uniq -c | sort -rn
```

The container's own profile is in its state directory
([SEATBELT](SEATBELT.md#reading-a-containers-profile)):

```bash
docker run -d --name probe fws/base:1 sleep 600
```

```bash
cat ~/.fws/stacks/*/c/$(docker inspect -f '{{.Id}}' probe | cut -c1-12)/profile.sb | head -n 40
```

**Where a program looked for a file.** `FWS_TRACE=1` has the container
library print each call that asks about a file's place, what the path
mapped to and what came back ([Tracing paths](USAGE.md#tracing-paths)):

```bash
docker run --rm -e FWS_TRACE=1 fws/python:3.14 python3 -c 'import os; os.stat("/etc/hosts")' 2>&1 | grep '^fws: ' | tail -n 5
```

The last calls before a failure show where the program lost its way.

**A container that cannot reach something.** From inside a container, a
server on the Mac is refused (`ECONNREFUSED`): run the server in a
container on the same network instead. A `403` from the proxy means the
destination is off an `fws.egress.allow` list or is the Mac itself:

```bash
docker run --rm fws/base:1 sh -c 'env | grep -i _proxy'
```

Clean up:

```bash
docker rm -f probe
```

[Common errors](USAGE.md#common-errors) maps the other messages to their causes.
