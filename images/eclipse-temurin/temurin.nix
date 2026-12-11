# Eclipse Temurin's JDK at the newest release of each line the catalog
# carries: Adoptium's own macOS build, checked against the digest Adoptium
# publishes, with the bundle's Contents/Home as the output, so bin/java is
# JAVA_HOME's.
{ nixpkgs, major, system ? builtins.currentSystem }:
let
  pkgs = (builtins.getFlake nixpkgs).legacyPackages.${system};
  releases = {
    "17" = { tag = "jdk-17.0.21.1+2"; file = "17.0.21.1_2"; sha256 = "2a88ccb044a8fb00957be93245da6357c11b55717511509d147cbcc5d93b2109"; };
    "21" = { tag = "jdk-21.0.13.1+2"; file = "21.0.13.1_2"; sha256 = "48067f2b7c958ed104a9d8a5749be7d25220b0a356b4d2d1bcfaab3e16ad0b14"; };
    "25" = { tag = "jdk-25.0.5.1+2"; file = "25.0.5.1_2"; sha256 = "248353ea41be39d5d2c1c67c7ce0ae4d1668966aacd0c5308464bc1be42f677b"; };
  };
  release = releases.${major};
in
pkgs.stdenvNoCC.mkDerivation {
  pname = "temurin-jdk";
  version = builtins.replaceStrings [ "jdk-" "+" ] [ "" "_" ] release.tag;
  src = pkgs.fetchurl {
    url = "https://github.com/adoptium/temurin${major}-binaries/releases/download/${builtins.replaceStrings [ "+" ] [ "%2B" ] release.tag}/OpenJDK${major}U-jdk_aarch64_mac_hotspot_${release.file}.tar.gz";
    inherit (release) sha256;
  };
  dontConfigure = true;
  dontBuild = true;
  installPhase = ''
    runHook preInstall
    cp -R Contents/Home "$out"
    runHook postInstall
  '';
  # Adoptium signs and notarizes its build, which a re-signing would undo.
  dontFixup = true;
}
