//go:build e2e && darwin

package e2e

import (
	"os/exec"
	"strings"
	"testing"
)

// goModule is a module that needs a module from the Go module proxy and
// compiles C with cgo, which go reaches through the egress proxy and
// builds with the image's clang. With cgo, Go's net package, which uuid
// imports, links libresolv, and the C links zlib, as a cgo binding does:
// both from macOS, through the SDK's stubs.
var goModule = map[string]string{
	"go.mod": `module example.com/hello

go 1.26

require github.com/google/uuid v1.6.0
`,
	"go.sum": `github.com/google/uuid v1.6.0 h1:NIvaJDMOsjHA8n1jAhLSgzrAzy1Hgr+hNrb57e+94F0=
github.com/google/uuid v1.6.0/go.mod h1:TIyPZe4MgqvfeYDBFedMoGGpEw/LqOeaOT+nhxU+yHo=
`,
	"main.go": `package main

/*
#cgo LDFLAGS: -lz
#include <zlib.h>

int add(int a, int b) { return a + b; }
int zlib_major(void) { return zlibVersion()[0] - '0'; }
*/
import "C"

import (
	"fmt"

	"github.com/google/uuid"
)

func double(n int) int { return 2 * n }

func main() {
	u := uuid.MustParse("f47ac10b-58cc-4372-a567-0e02b2c3d479")
	fmt.Printf("c says %d, zlib %d, uuid version %d\n", C.add(40, 2), C.zlib_major(), u.Version())
}
`,
	"main_test.go": `package main

import "testing"

func TestDouble(t *testing.T) {
	if double(21) != 42 {
		t.Fatal("double(21) != 42")
	}
}
`,
}

// The Go images build what the official images build: go fetches a
// module through the egress proxy, vets, tests and runs a program that
// compiles C with cgo, with debug info that go's linker gathers with the
// image's tools; and a Dockerfile FROM them builds a binary, with Go's build
// cache in a cache mount, that a second stage copies into fws/base.
func TestGoToolchain(t *testing.T) {
	for v, release := range map[string]string{"1.27": "go1.27.5", "1.26": "go1.26.12"} {
		t.Run(v, func(t *testing.T) {
			image := "fws/golang:" + v
			dir := t.TempDir()
			writeTree(t, dir, goModule)
			toolchainRun(t, image, dir, `go version
test "$(go env GOTOOLCHAIN GOPATH CGO_ENABLED | tr '\n' ' ')" = "local /go 1 "
test -z "$(gofmt -l .)"
go vet ./...
go test ./...
go run .`, "go version "+release+" darwin/arm64", "ok  \texample.com/hello", "c says 42, zlib 1, uuid version 4")

			ctx := t.TempDir()
			writeTree(t, ctx, goModule)
			writeTree(t, ctx, map[string]string{"Dockerfile": `FROM ` + image + ` AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN --mount=type=cache,target=/root/Library/Caches/go-build test "$(go env GOCACHE)" = /root/Library/Caches/go-build && \
  go build -o /out/hello . && test -n "$(ls /root/Library/Caches/go-build)"
FROM fws/base:1
COPY --from=build /out/hello /usr/local/bin/hello
CMD ["hello"]
`})
			tag := "e2e/go-hello:" + v
			if out, err := exec.Command("docker", "buildx", "build", "--load", "-t", tag, ctx).CombinedOutput(); err != nil {
				t.Fatalf("docker build FROM %s: %v\n%s", image, err, out)
			}
			defer docker(t, "rmi", tag)
			if out := mustDocker(t, "run", "--rm", tag); out != "c says 42, zlib 1, uuid version 4\n" {
				t.Errorf("the binary built FROM %s, run in fws/base:1: %q", image, out)
			}
		})
	}
}

// javaApp is a Maven and Gradle project that needs a library from Maven
// Central, which Maven and Gradle reach through the egress proxy.
var javaApp = map[string]string{
	"pom.xml": `<project xmlns="http://maven.apache.org/POM/4.0.0">
  <modelVersion>4.0.0</modelVersion>
  <groupId>example</groupId>
  <artifactId>app</artifactId>
  <version>1</version>
  <properties>
    <maven.compiler.release>21</maven.compiler.release>
    <project.build.sourceEncoding>UTF-8</project.build.sourceEncoding>
  </properties>
  <dependencies>
    <dependency>
      <groupId>org.apache.commons</groupId>
      <artifactId>commons-lang3</artifactId>
      <version>3.18.0</version>
    </dependency>
  </dependencies>
  <build>
    <plugins>
      <plugin>
        <groupId>org.apache.maven.plugins</groupId>
        <artifactId>maven-dependency-plugin</artifactId>
        <version>3.8.1</version>
        <executions>
          <execution>
            <phase>package</phase>
            <goals><goal>copy-dependencies</goal></goals>
            <configuration><outputDirectory>${project.build.directory}/lib</outputDirectory></configuration>
          </execution>
        </executions>
      </plugin>
    </plugins>
  </build>
</project>
`,
	"settings.gradle": "rootProject.name = 'app'\n",
	"build.gradle": `plugins { id 'application' }
repositories { mavenCentral() }
dependencies { implementation 'org.apache.commons:commons-lang3:3.18.0' }
application { mainClass = 'example.App' }
`,
	"src/main/java/example/App.java": `package example;

import org.apache.commons.lang3.StringUtils;

public class App {
    public static void main(String[] args) {
        System.out.println(StringUtils.capitalize("built") + " on Java " + Runtime.version().feature());
    }
}
`,
}

// The Java images run what the official images run: each JDK compiles and
// runs a program; runs jshell, whose agent JVM it reaches over loopback,
// and which keeps its history in java.util.prefs as it exits; and keeps
// preferences one JVM sets for the next, in the container's home. Maven
// and Gradle build a project whose library they fetch from Maven Central
// through the egress proxy, which neither the JVM nor they read from the
// environment, Gradle once alone and twice through its daemon; and a
// Dockerfile FROM Maven builds a jar that a second stage runs on the JDK.
func TestJavaToolchain(t *testing.T) {
	for _, v := range []string{"17", "21", "25"} {
		t.Run("eclipse-temurin:"+v, func(t *testing.T) {
			dir := t.TempDir()
			writeTree(t, dir, map[string]string{"Hello.java": `public class Hello {
    public static void main(String[] args) {
        System.out.println("hello from " + System.getProperty("java.vendor") + " " + Runtime.version().feature());
    }
}
`, "Prefs.java": `import java.util.prefs.Preferences;

public class Prefs {
    public static void main(String[] args) throws Exception {
        Preferences p = Preferences.userRoot().node("fws/e2e");
        if (args.length > 0) {
            p.put("answer", args[0]);
            p.flush();
        } else {
            System.out.println("prefs kept " + p.get("answer", "nothing"));
        }
    }
}
`})
			toolchainRun(t, "fws/eclipse-temurin:"+v, dir, `java -version 2>&1
javac -d /tmp/classes Hello.java && java -cp /tmp/classes Hello
printf 'System.out.println("jshell says " + (6 * 7));\n/exit\n' | jshell -q
java Prefs.java 42 && java Prefs.java`,
				`openjdk version "`+v, "Temurin", "hello from Eclipse Adoptium "+v, "jshell says 42", "prefs kept 42")
		})
	}
	for _, v := range []string{"21", "25"} {
		t.Run("maven:3-eclipse-temurin-"+v, func(t *testing.T) {
			dir := t.TempDir()
			writeTree(t, dir, javaApp)
			toolchainRun(t, "fws/maven:3-eclipse-temurin-"+v, dir, `mvn -v
mvn -B -q package
java -cp 'target/app-1.jar:target/lib/*' example.App`, "Apache Maven 3.10.3", "Built on Java "+v)
		})
		t.Run("gradle:9-jdk"+v, func(t *testing.T) {
			dir := t.TempDir()
			writeTree(t, dir, javaApp)
			toolchainRun(t, "fws/gradle:9-jdk"+v, dir, `gradle --version
gradle -q --no-daemon run
gradle -q run
gradle -q run
gradle -q --stop`, "Gradle 9.9.4", "Built on Java "+v)
		})
	}

	ctx := t.TempDir()
	writeTree(t, ctx, javaApp)
	writeTree(t, ctx, map[string]string{"Dockerfile": `FROM fws/maven:3-eclipse-temurin-25 AS build
WORKDIR /src
COPY pom.xml .
COPY src src
RUN mvn -B -q package
FROM fws/eclipse-temurin:25
COPY --from=build /src/target/app-1.jar /src/target/lib/ /app/
CMD ["java", "-cp", "/app/*", "example.App"]
`})
	if out, err := exec.Command("docker", "buildx", "build", "--load", "-t", "e2e/java-app:1", ctx).CombinedOutput(); err != nil {
		t.Fatalf("docker build FROM fws/maven: %v\n%s", err, out)
	}
	defer docker(t, "rmi", "e2e/java-app:1")
	if out := mustDocker(t, "run", "--rm", "e2e/java-app:1"); strings.TrimSpace(out) != "Built on Java 25" {
		t.Errorf("the jar built FROM fws/maven, run on fws/eclipse-temurin:25: %q", out)
	}
}
