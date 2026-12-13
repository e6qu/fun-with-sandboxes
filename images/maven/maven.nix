# Apache Maven at its newest release: the project's binary distribution,
# checked against the digest Apache publishes, laid out as its official
# image's MAVEN_HOME, with mvn and mvnDebug linked into bin/.
{ nixpkgs, system ? builtins.currentSystem }:
let
  pkgs = (builtins.getFlake nixpkgs).legacyPackages.${system};
  version = "3.10.3";
in
pkgs.stdenvNoCC.mkDerivation {
  pname = "maven";
  inherit version;
  src = pkgs.fetchurl {
    url = "https://archive.apache.org/dist/maven/maven-3/${version}/binaries/apache-maven-${version}-bin.tar.gz";
    sha512 = "7d3df2acfb4fd2a6e0e2bd19509e336484cc7c205e6c26bdba4cf5656a6513ee64d97e8de0350eb484b8e905c9b4b0058b9a14086293fed788599b593a3c16ff";
  };
  dontConfigure = true;
  dontBuild = true;
  installPhase = ''
    runHook preInstall
    mkdir -p "$out/share/maven"
    cp -R . "$out/share/maven"
    mkdir -p "$out/bin"
    ln -s ../share/maven/bin/mvn ../share/maven/bin/mvnDebug "$out/bin/"
    runHook postInstall
  '';
  # Java archives and sh scripts that run java from JAVA_HOME or PATH:
  # nothing to patch, and its scripts' #! lines name /bin/sh already.
  dontFixup = true;
}
