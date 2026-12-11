#!/usr/bin/env bash
# Static checks beyond go vet and staticcheck, none of which costs the
# engine anything at run time, for the target in GOOS/GOARCH:
#   ineffassign  assignments nothing reads
#   nilness      nil dereferences and comparisons the control flow decides
#   exhaustive   switches over the module's enums that miss a value (a
#                default case counts; //exhaustive:ignore with a reason
#                marks a switch partial by design)
#   unparam      parameters no caller varies, results always the same
#   unconvert    conversions to the type a value has already
#   deadcode     functions no program, probe or test reaches
#   gosec        security mistakes: zip slip, weak crypto, credentials in
#                source, SQL injection, servers without timeouts. Left
#                out are rules whose findings here are the engine's job
#                (G204/G304/G70x: it runs and opens what containers ask
#                for; G103: unsafe for system calls; G102: a container's
#                listener on all its interfaces), deliberate (G402: an
#                insecure registry the user names; G301/G302/G306: files
#                other processes read), or too noisy to gate on (G104,
#                G115, G110, G122), as reviewed in docs/HISTORY.md
#   ShellCheck   the scripts
#   actionlint   the workflows, and ShellCheck over their run steps
# Tools install into $GOBIN (or go env GOPATH/bin) at pinned versions;
# ShellCheck comes from the system's packages.
set -euo pipefail
cd "$(dirname "$0")/.." || exit
bin=${GOBIN:-$(go env GOPATH)/bin}
GOOS='' GOARCH='' GOBIN=$bin go install github.com/gordonklaus/ineffassign@v0.2.0
GOOS='' GOARCH='' GOBIN=$bin go install golang.org/x/tools/go/analysis/passes/nilness/cmd/nilness@v0.53.0
GOOS='' GOARCH='' GOBIN=$bin go install github.com/nishanths/exhaustive/cmd/exhaustive@v0.17.1
GOOS='' GOARCH='' GOBIN=$bin go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
GOOS='' GOARCH='' GOBIN=$bin go install mvdan.cc/unparam@v0.0.0-20261102141913-394cd0a56cd5
GOOS='' GOARCH='' GOBIN=$bin go install github.com/mdempsky/unconvert@v0.0.0-20261020133855-975dd2843474
GOOS='' GOARCH='' GOBIN=$bin go install golang.org/x/tools/cmd/deadcode@v0.53.0
GOOS='' GOARCH='' GOBIN=$bin go install github.com/securego/gosec/v2/cmd/gosec@v2.30.0
pkgs=()
while read -r p; do pkgs+=("$p"); done < <(go list ./... | grep -v /third_party/)
status=0
# Each reports third_party/buildkit's findings too, as it analyses it as a
# dependency; that code is upstream's (scripts/vet.sh).
own() { grep -v -e '/third_party/buildkit/' -e '^third_party/buildkit/' || true; }
for check in ineffassign nilness exhaustive unparam unconvert; do
  flags=()
  [ "$check" = exhaustive ] && flags=(-d)
  # A tool exits non-zero on findings, which own() then sifts.
  out=$({ "$bin/$check" ${flags[@]+"${flags[@]}"} "${pkgs[@]}" 2>&1 || true; } | own)
  if [ -n "$out" ]; then
    printf '%s\n' "$out"
    status=1
  fi
done
out=$("$bin/deadcode" -test ./cmd/... ./images/... ./internal/... 2>&1 | own)
if [ -n "$out" ]; then
  printf '%s\n' "$out"
  status=1
fi
"$bin/gosec" -quiet -exclude-dir=third_party \
  -exclude=G102,G103,G104,G110,G115,G122,G204,G301,G302,G304,G306,G402,G702,G703,G704,G706 ./... || status=1
(cd tests/e2e && GOFLAGS=-tags=e2e "$bin"/exhaustive -d ./...) || status=1
shellcheck scripts/*.sh images/maven/mavenrc || status=1
"$bin"/actionlint || status=1
exit $status
