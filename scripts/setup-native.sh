#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
sdk_root=$(pwd)
case "$(uname -s)/$(uname -m)" in
  Darwin/arm64) gmsh_platform=MacOSARM; gmsh_directory=MacOSX; gmsh_library=libgmsh.dylib ;;
  Darwin/x86_64) gmsh_platform=MacOSX; gmsh_directory=MacOSX; gmsh_library=libgmsh.dylib ;;
  Linux/x86_64) gmsh_platform=Linux64; gmsh_directory=Linux; gmsh_library=libgmsh.so ;;
  *) printf '%s\n' 'Native setup supports macOS arm64/x86_64 and Linux x86_64. Prepare matching SDKs manually on other platforms.' >&2; exit 1 ;;
esac
if test -f vendor-sdk/include/gmshc.h && test -f "vendor-sdk/lib/$gmsh_library" && test -f vendor-manifold/build/src/libmanifold.a && test -f vendor-manifold/build/include/manifold/version.h; then
  printf '%s\n' 'Native dependencies are ready.'
  exit 0
fi
for sdk_tool in curl tar cmake; do command -v "$sdk_tool" >/dev/null 2>&1 || { printf 'Required tool: %s\n' "$sdk_tool" >&2; exit 1; }; done
sdk_tmp=$(mktemp -d)
trap 'rm -rf "$sdk_tmp"' 0 1 2 15
digest() {
  if command -v shasum >/dev/null 2>&1; then shasum -a 256 "$1" | awk '{print $1}';
  else sha256sum "$1" | awk '{print $1}'; fi
}
gmsh_url="https://gmsh.info/bin/$gmsh_directory/gmsh-4.15.2-$gmsh_platform-sdk.tgz"
curl -fsSL --retry 2 "$gmsh_url" -o "$sdk_tmp/gmsh.tgz"
curl -fsSL --retry 2 "$gmsh_url.sha256" -o "$sdk_tmp/gmsh.sha256"
gmsh_expected=$(awk 'NR==1 {print $1}' "$sdk_tmp/gmsh.sha256")
test "$(digest "$sdk_tmp/gmsh.tgz")" = "$gmsh_expected" || { printf '%s\n' 'Gmsh checksum mismatch' >&2; exit 1; }
mkdir "$sdk_tmp/gmsh"
tar -xzf "$sdk_tmp/gmsh.tgz" -C "$sdk_tmp/gmsh" --strip-components=1
mkdir -p "$sdk_root/vendor-sdk/include" "$sdk_root/vendor-sdk/lib"
cp "$sdk_tmp/gmsh/include/gmshc.h" "$sdk_root/vendor-sdk/include/"
case "$gmsh_library" in
  *.dylib) cp -P "$sdk_tmp/gmsh/lib/"*.dylib "$sdk_root/vendor-sdk/lib/" ;;
  *.so) cp -P "$sdk_tmp/gmsh/lib/"libgmsh.so* "$sdk_root/vendor-sdk/lib/" ;;
esac
curl -fsSL --retry 2 https://github.com/elalish/manifold/archive/refs/tags/v3.3.2.tar.gz -o "$sdk_tmp/manifold.tgz"
test "$(digest "$sdk_tmp/manifold.tgz")" = 92a37034c407156f71446f9ca03bd4487adeb1b8246a03d1c047b859b1b9d211 || { printf '%s\n' 'Manifold checksum mismatch' >&2; exit 1; }
mkdir "$sdk_tmp/manifold"
tar -xzf "$sdk_tmp/manifold.tgz" -C "$sdk_tmp/manifold" --strip-components=1
cmake -S "$sdk_tmp/manifold" -B "$sdk_tmp/manifold/build" \
  -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF \
  -DMANIFOLD_CROSS_SECTION=OFF -DMANIFOLD_TEST=OFF -DMANIFOLD_PYBIND=OFF \
  -DMANIFOLD_PAR=OFF -DMANIFOLD_CBIND=OFF -DMANIFOLD_STRICT=OFF
cmake --build "$sdk_tmp/manifold/build" --parallel 4
mkdir -p "$sdk_root/vendor-manifold/build/src"
cp -R "$sdk_tmp/manifold/include" "$sdk_root/vendor-manifold/"
cp -R "$sdk_tmp/manifold/build/include" "$sdk_root/vendor-manifold/build/"
cp "$sdk_tmp/manifold/build/src/libmanifold.a" "$sdk_root/vendor-manifold/build/src/"
printf '%s\n' 'Native dependencies are ready.'
