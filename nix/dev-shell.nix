{
  lib,
  stdenv,
  mkShellNoCC,
  fetchurl,
  patchelf,
}:

let
  # npm pack must produce the exact tarballs recorded in the frozen Pi closure.
  nodeVersion = lib.trim (builtins.readFile ../.node-version);
  nodeHashes = {
    darwin-arm64 = "1f5ac075be50bed4780ea3be19a007fda95ea4d527d28d76d0b91de47d915115";
    darwin-x64 = "6965578fd823e72c1b5387f5ab84cb25368f886e02eb8779e6f0fce6b91c27b7";
    linux-arm64 = "eb187837a2230d4047161ac0be008584e16b46f726e9c9490ee35dc6b17d9ba8";
    linux-x64 = "48cc0e21e048790e54c0cf5749c2725005313d652651c40b7a21feb9697aaf75";
  };
  platform = "${stdenv.hostPlatform.node.platform}-${stdenv.hostPlatform.node.arch}";
  node = stdenv.mkDerivation {
    pname = "nodejs-bin";
    version = nodeVersion;
    src = fetchurl {
      url = "https://nodejs.org/dist/v${nodeVersion}/node-v${nodeVersion}-${platform}.tar.xz";
      sha256 = nodeHashes.${platform};
    };
    # Sorting the official Linux binary's ELF headers makes Node crash on startup.
    dontPatchELF = true;
    dontStrip = true;
    postFixup = lib.optionalString stdenv.hostPlatform.isLinux ''
      ${lib.getExe patchelf} --no-sort --set-interpreter "${stdenv.cc.bintools.dynamicLinker}" \
        --set-rpath "${lib.makeLibraryPath [ stdenv.cc.cc ]}" "$out/bin/node"
    '';
    installPhase = ''
      mkdir -p "$out"
      cp -r bin lib "$out/"
    '';
  };

  # Match automation/ci/install-zstd.sh: PiG compares compressed bytes, not just decoded contents.
  rows = lib.splitString "\n" (builtins.readFile ../automation/dev/toolchains.lock);
  pin = lib.splitString "\t" (
    lib.findSingle (lib.hasPrefix "zstd-source\t") (throw "missing zstd-source pin")
      (throw "duplicate zstd-source pin")
      rows
  );
  zstd = stdenv.mkDerivation {
    pname = "zstd";
    version = builtins.elemAt pin 1;
    src = fetchurl {
      url = builtins.elemAt pin 5;
      sha256 = builtins.elemAt pin 6;
    };
    makeFlags = [
      "HAVE_ZLIB=0"
      "HAVE_LZMA=0"
    ];
    buildFlags = [ "zstd" ];
    enableParallelBuilding = true;
    installPhase = ''
      install -Dm755 programs/zstd "$out/bin/zstd"
    '';
  };
in
mkShellNoCC {
  packages = [
    node
    zstd
  ];
  PIG_ZSTD = lib.getExe' zstd "zstd";
  shellHook = ''
    export PATH="$PWD/automation/ci/npm-toolchain/node_modules/.bin:$PATH"
    export PIG_NODE_MODULES_STORE="''${PIG_NODE_MODULES_STORE:-''${XDG_CACHE_HOME:-$HOME/.cache}/pig-node-modules}"
    if command -v go >/dev/null; then
      export GOCACHE="$(go env GOCACHE)"
      export GOMODCACHE="$(go env GOMODCACHE)"
    fi
  '';
}
