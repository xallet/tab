#!/usr/bin/env bash
# Packs one model runtime adapter for a GitHub release: a sealed ext package archive for
# each target, the licences of the Go modules in it, and the index.json that ext installs from.
#
# Usage: scripts/release.sh ADAPTER VERSION BINARIES OUTDIR
#   ADAPTER   openvino, cuda or tensorrt
#   VERSION   X.Y.Z, the version in the adapter's descriptor.json
#   BINARIES  a directory of built programs named ADAPTER-OS-ARCH, with .exe on Windows
#   OUTDIR    a directory that must not exist yet
# Environment: EXT names the ext executable (default: ext on PATH; 0.7.0 or later).
set -euo pipefail

die() { echo "release: $*" >&2; exit 1; }
[ $# -eq 4 ] || die "usage: scripts/release.sh ADAPTER VERSION BINARIES OUTDIR"
adapter=$1 version=$2 binaries=$3 out=$4
ext=${EXT:-ext}
root=$(cd "$(dirname "$0")/.." && pwd)
descriptor=$root/$adapter/descriptor.json
[[ $adapter =~ ^[a-z0-9_]+$ && -f $descriptor ]] || die "no adapter $adapter with a descriptor.json"
[[ $version =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || die "version $version is not X.Y.Z"
# A host refuses a program that doesn't call itself what its package does.
grep -qF "\"version\": \"$version\"" "$descriptor" || die "$adapter/descriptor.json isn't version $version"
grep -qE "version += \"${version//./\\.}\"" "$root/$adapter/main.go" || die "$adapter/main.go isn't version $version"
[ ! -e "$out" ] || die "$out already exists"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$out"
found=
for binary in "$binaries/$adapter"-*; do
  [ -f "$binary" ] || continue
  target=$(basename "$binary" .exe)
  target=${target#"$adapter"-}
  os=${target%-*} arch=${target#*-}
  chmod +x "$binary"
  "$ext" package pack --descriptor "$descriptor" --protocol ext.intelligence.tensor/v1 \
    --os "$os" --arch "$arch" --binary "$binary" --output "$work/$target" >/dev/null
  "$ext" package pack "$work/$target" --output "$out/$adapter-$version-$target.zip" --os "$os" --arch "$arch" >/dev/null
  found=1
done
[ -n "$found" ] || die "no $adapter-OS-ARCH in $binaries"
"$ext" package index "$out/index.json" "$out"/*.zip >/dev/null

# The modules compiled in, for any target, and Go's own library.
cd "$root"
goroot=$(go env GOROOT)
{
  echo "$adapter $version contains the Go standard library and these Go modules."
  printf '\n==== Go\n\n'
  cat "$goroot/LICENSE" 2>/dev/null || cat "$goroot/../LICENSE" # where Homebrew puts it
  for os in linux darwin windows; do
    CGO_ENABLED=1 GOOS=$os GOARCH=amd64 go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' "./$adapter"
  done | sort -u | while read -r module number dir; do
    case $module in github.com/webong/ext/*) continue ;; esac
    printf '\n==== %s %s\n\n' "$module" "$number"
    cat "$dir"/LICENSE*
  done
} > "$work/licenses"
cp "$work/licenses" "$out/THIRD-PARTY-LICENSES.txt"
ls "$out"
