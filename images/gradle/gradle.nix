# Gradle at its newest release: the project's binary distribution, checked
# against the digest Gradle publishes, laid out as its official image's
# GRADLE_HOME, with the init script that gives Gradle the container's
# egress proxy (egress-proxy.gradle) in init.d, which Gradle applies to
# every build, and gradle linked into bin/.
{ nixpkgs, system ? builtins.currentSystem }:
let
  pkgs = (builtins.getFlake nixpkgs).legacyPackages.${system};
  version = "9.9.4";
in
pkgs.stdenvNoCC.mkDerivation {
  pname = "gradle";
  inherit version;
  src = pkgs.fetchurl {
    url = "https://services.gradle.org/distributions/gradle-${version}-bin.zip";
    sha256 = "b2e9488498a2495d12f499d55c9a16fc48b1961ef051d384e13276e333de9f9b";
  };
  nativeBuildInputs = [ pkgs.unzip ];
  dontConfigure = true;
  dontBuild = true;
  installPhase = ''
    runHook preInstall
    mkdir -p "$out/share/gradle"
    cp -R . "$out/share/gradle"
    mkdir -p "$out/share/gradle/init.d" "$out/bin"
    cp ${./egress-proxy.gradle} "$out/share/gradle/init.d/fws-egress-proxy.gradle"
    ln -s ../share/gradle/bin/gradle "$out/bin/gradle"
    runHook postInstall
  '';
  # Java archives, among them native-platform's, whose libraries Gradle
  # unpacks into its user home as it starts, and an sh script.
  dontFixup = true;
}
