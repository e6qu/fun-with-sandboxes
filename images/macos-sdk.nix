# The macOS SDK the images' C toolchain compiles and links with
# (scripts/build-images.sh): nixpkgs' SDK, with the libraries and headers
# nixpkgs takes out of Apple's put back as Apple ships them.
#
# nixpkgs builds its own of each (libresolv, zlib, libiconv, libxml2,
# SQLite and the rest of its list) and hands them to the builds of its
# packages, which a container's compiler is not: a link with -lresolv, as
# Go's net package asks for with cgo, or with -lz, failed, where on a Mac
# it links against the library every macOS carries. The stubs put back
# name the library at its place in macOS (/usr/lib/libresolv.9.dylib), so
# what is built runs on any Mac, as what Xcode builds does.
#
# Two stay out: libc++, which the wrapper compiles and links C++ with from
# nixpkgs, as two sets of its headers would clash, and corecrypto, which
# nixpkgs leaves out for its license.
{ nixpkgs, system ? builtins.currentSystem }:
let
  pkgs = (builtins.getFlake nixpkgs).legacyPackages.${system};
  inherit (pkgs) lib;
  sdk = pkgs.stdenv.cc.fallback_sdk;
  removed = lib.filter (p: !(lib.elem p.package [ "libc++" "corecrypto" ]))
    (lib.importJSON (pkgs.path + "/pkgs/by-name/ap/apple-sdk/metadata/disallowed-packages.json"));
  # Each a path in the SDK, or a pattern of them, as nixpkgs removes it.
  paths = lib.concatMap (p:
    map (h: "usr/include/${h}") (p.headers or [ ])
    ++ map (f: "System/Library/Frameworks/${f}") (p.frameworks or [ ])
    ++ map (l: "usr/lib/${l}") (p.libraries or [ ])) removed;
in
pkgs.runCommand "macos-sdk-${sdk.version}" { } ''
  # nixpkgs' SDK as links to its files, in directories of this one's own;
  # MacOSX.sdk and the other names of the SDK link to this one's.
  cp -rs ${sdk} "$out"
  find "$out" -type d -exec chmod u+w {} +
  sdks=Platforms/MacOSX.platform/Developer/SDKs
  for l in ${sdk}/$sdks/*; do
    if [ -L "$l" ]; then ln -sfn "$(readlink "$l")" "$out/$sdks/''${l##*/}"; fi
  done
  root=$out/$sdks/$(readlink ${sdk}/$sdks/MacOSX.sdk)
  [ -d "$root" ] && [ ! -L "$root" ]
  # Apple's SDK as fetched (${sdk.src}) holds what nixpkgs removed.
  cd ${sdk.src}
  shopt -s nullglob
  n=0
  for pattern in ${lib.escapeShellArgs paths}; do
    for f in $pattern; do
      # nixpkgs' list serves each SDK it packages, not all of them this one.
      if [ ! -e "$f" ] && [ ! -L "$f" ]; then continue; fi
      # Kept where nixpkgs put its own in place, as libiconv's headers.
      if [ -e "$root/$f" ] || [ -L "$root/$f" ]; then continue; fi
      mkdir -p "$root/$(dirname "$f")"
      cp -RP "$f" "$root/$f"
      n=$((n + 1))
    done
  done
  echo "put back $n of what nixpkgs removed from the SDK"
  [ -e "$root/usr/lib/libresolv.tbd" ] && [ -e "$root/usr/include/resolv.h" ]
  [ -e "$root/usr/lib/libz.tbd" ] && [ -e "$root/usr/include/zlib.h" ]
''
