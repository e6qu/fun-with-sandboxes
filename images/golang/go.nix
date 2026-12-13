# Go at its newest releases, as its official image carries it: the Go
# project's own macOS build (go.dev/dl), checked against the digest go.dev
# publishes, in go/, with go and gofmt linked into bin/.
{ nixpkgs, minor, system ? builtins.currentSystem }:
let
  pkgs = (builtins.getFlake nixpkgs).legacyPackages.${system};
  releases = {
    "1.27" = { version = "1.27.5"; sha256 = "fc3e42ad253316ca380b8c79650e5949a2070035240bcba14020400eef19d2b0"; };
    "1.26" = { version = "1.26.12"; sha256 = "8b4ad658d0e26c675a8ea1577dd19720e0abaa71d1b74745fb780e271889674d"; };
  };
  release = releases.${minor};
in
pkgs.stdenvNoCC.mkDerivation {
  pname = "go";
  inherit (release) version;
  src = pkgs.fetchurl {
    url = "https://go.dev/dl/go${release.version}.darwin-arm64.tar.gz";
    inherit (release) sha256;
  };
  dontConfigure = true;
  dontBuild = true;
  installPhase = ''
    runHook preInstall
    mkdir -p "$out/go" "$out/bin"
    cp -R . "$out/go"
    ln -s ../go/bin/go ../go/bin/gofmt "$out/bin/"
    runHook postInstall
  '';
  # The release's binaries load only macOS's libraries and are signed as
  # Go's linker signs them; its test data holds Mach-O files that strip
  # would change.
  dontFixup = true;
}
