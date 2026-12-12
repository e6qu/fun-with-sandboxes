# Eclipse Temurin's JDK at the newest release of each line the catalog
# carries: Adoptium's own macOS build, checked against the digest Adoptium
# publishes, with the bundle's Contents/Home as the output, so bin/java is
# JAVA_HOME's.
#
# One change is made to it. The macOS JDK keeps java.util.prefs in the
# preferences daemon, which a container cannot reach (and which would keep
# them on the host), so jshell, which keeps its history there, fails as it
# exits. The JDK's runtime image is linked again, from Adoptium's jmods
# (shipped apart from the JDK from 25 on), with the module in ./prefs, which
# keeps them in files below the user's home as the Linux JDK does; and the
# class-data-sharing archives the release ships, which hold the old image's
# classes, are made again for the new one.
{ nixpkgs, major, system ? builtins.currentSystem }:
let
  pkgs = (builtins.getFlake nixpkgs).legacyPackages.${system};
  releases = {
    "17" = { tag = "jdk-17.0.21.1+2"; file = "17.0.21.1_2"; sha256 = "2a88ccb044a8fb00957be93245da6357c11b55717511509d147cbcc5d93b2109"; };
    "21" = { tag = "jdk-21.0.13.1+2"; file = "21.0.13.1_2"; sha256 = "48067f2b7c958ed104a9d8a5749be7d25220b0a356b4d2d1bcfaab3e16ad0b14"; };
    "25" = { tag = "jdk-25.0.5.1+2"; file = "25.0.5.1_2"; sha256 = "248353ea41be39d5d2c1c67c7ce0ae4d1668966aacd0c5308464bc1be42f677b"; jmods = "a0ed7960eb9c59bdbebfdb11597760ef76de4a2ac45487fa9cbeabf58ebe4e1a"; };
  };
  release = releases.${major};
  asset = kind: "https://github.com/adoptium/temurin${major}-binaries/releases/download/${builtins.replaceStrings [ "+" ] [ "%2B" ] release.tag}/OpenJDK${major}U-${kind}_aarch64_mac_hotspot_${release.file}.tar.gz";
  jmods = if release ? jmods then pkgs.fetchurl { url = asset "jmods"; sha256 = release.jmods; } else null;
in
pkgs.stdenvNoCC.mkDerivation {
  pname = "temurin-jdk";
  version = builtins.replaceStrings [ "jdk-" "+" ] [ "" "_" ] release.tag;
  src = pkgs.fetchurl {
    url = asset "jdk";
    inherit (release) sha256;
  };
  dontConfigure = true;
  dontBuild = true;
  installPhase = ''
    runHook preInstall
    cp -R Contents/Home "$out"
    ${if jmods == null then ''
      jmods=$out/jmods
    '' else ''
      mkdir "$TMPDIR/jmods"
      tar -xzf ${jmods} -C "$TMPDIR/jmods" --strip-components=1
      jmods=$TMPDIR/jmods
    ''}
    "$out/bin/javac" --release 17 -d "$TMPDIR/prefs" $(find ${./prefs} -name '*.java')
    "$out/bin/jlink" --module-path "$jmods:$TMPDIR/prefs" --add-modules ALL-MODULE-PATH --output "$TMPDIR/linked"
    cp "$TMPDIR/linked/lib/modules" "$out/lib/modules"
    modules=$(grep '^MODULES=' "$TMPDIR/linked/release")
    grep -q '^MODULES=' "$out/release"
    sed -i "s|^MODULES=.*|$modules|" "$out/release"
    for jsa in "$out"/lib/server/*.jsa; do
      case ''${jsa##*/} in
        classes.jsa) flags= ;;
        classes_nocoops.jsa) flags=-XX:-UseCompressedOops ;;
        classes_coh.jsa) flags=-XX:+UseCompactObjectHeaders ;;
        classes_nocoops_coh.jsa) flags="-XX:-UseCompressedOops -XX:+UseCompactObjectHeaders" ;;
        *) echo "$jsa: an archive of flags not known here" >&2; exit 1 ;;
      esac
      rm "$jsa"
      "$out/bin/java" -Xshare:dump -XX:SharedArchiveFile="$jsa" -Xmx128M -Xms128M $flags
    done
    # The JDK uses the module, and shares classes from the new archive.
    version=$("$out/bin/java" -version 2>&1)
    case $version in *", sharing)"*) ;; *) echo "$version: no classes shared" >&2; exit 1 ;; esac
    echo 'class Check { public static void main(String[] a) { System.out.println(java.util.prefs.Preferences.userRoot().getClass().getName()); } }' > "$TMPDIR/Check.java"
    [ "$("$out/bin/java" -Duser.home="$TMPDIR" "$TMPDIR/Check.java")" = fws.prefs.FilePreferences ]
    runHook postInstall
  '';
  # Adoptium signs and notarizes its build, which a re-signing would undo;
  # what is changed here is data its binaries read, not one of them.
  dontFixup = true;
}
