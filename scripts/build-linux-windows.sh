#!/usr/bin/env bash
set -euo pipefail
scripts="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=scripts/host.sh
. "$scripts/host.sh"
# shellcheck source=scripts/container-engine.sh
. "$scripts/container-engine.sh"
tray=${1:?usage: build-linux-windows.sh <tray-dir> <amd64|arm64|windows-amd64> <output-binary> [window-dir]}
arch=${2:?usage: build-linux-windows.sh <tray-dir> <amd64|arm64|windows-amd64> <output-binary> [window-dir]}
out=${3:?usage: build-linux-windows.sh <tray-dir> <amd64|arm64|windows-amd64> <output-binary> [window-dir]}
die() { echo "build-linux-windows.sh: $*" >&2; exit 1; }

goos=linux goarch=$arch ldflags='-s -w'
case $arch in
  amd64) triplet=x86_64-linux-gnu ;;
  arm64) triplet=aarch64-linux-gnu ;;
  windows-amd64) triplet=x86_64-w64-mingw32 goos=windows goarch=amd64 ldflags='-s -w -H windowsgui' ;;
  *) die "unknown architecture $arch (amd64, arm64, windows-amd64)" ;;
esac
tray=$(cd "$tray" && pwd) window=$(cd "${4:-$tray/windows}" && pwd)
go_version=$(sed -n 's/^go //p' "$tray/windows/go.mod")
[ -n "$go_version" ] || die "no go version in $tray/windows/go.mod"
mkdir -p "$(dirname "$out")"

sha() { sha256 | cut -d' ' -f1; }
sources_of() {
  local files=() f
  while IFS= read -r -d '' f; do files+=("$f"); done < <(cd "$1" && find . -type f ! -path './.git/*' -print0 | LC_ALL=C sort -z)
  (cd "$1" && sha256 "${files[@]}" | sha)
}
sources=$(sources_of "$tray") own=/src/windows mounts=()
if [[ $window != "$tray/windows" ]]; then
  sources+=" $(sources_of "$window")" own=/window mounts=(-v "$window:/window:ro")
fi
key=$(printf '%s\n' "$sources" "$arch" "$go_version" "$(sha < "$scripts/linux-windows.Dockerfile")" "$(sha < "$scripts/build-window.sh")" | sha)
cache="${PA_BUILD_CACHE:-$(user_cache_dir)/autonomator-build}/linux-windows"
if [[ -z ${NO_BUILD_CACHE:-} && -f $cache/$key/autonomator-windows ]]; then
  cp "$cache/$key/autonomator-windows" "$out"
  touch "$cache/$key"
  echo "build-linux-windows.sh: $arch reused (built before from the same sources: $cache/$key)"
  echo "$out"
  exit 0
fi

engine=$(container_engine) ||
  die "the windows app is built in a container (see docs/Guides/Developing.md); or, on Linux, build it here: LINUX_WINDOWS=native"
owner=$(id -u):$(id -g) options=()
case $engine in *podman*)
  options=(--security-opt label=disable)
  [[ $("$engine" info --format '{{.Host.Security.Rootless}}') != true ]] || owner=0:0 ;;
esac

image="autonomator-windows-build:go$go_version"
if [[ -n ${LINUX_WINDOWS_GO_CACHE:-} ]]; then
  mkdir -p "$LINUX_WINDOWS_GO_CACHE/mod" "$LINUX_WINDOWS_GO_CACHE/build"
  gomod=$(cd "$LINUX_WINDOWS_GO_CACHE/mod" && pwd) gocache=$(cd "$LINUX_WINDOWS_GO_CACHE/build" && pwd)
else
  gomod="autonomator-windows-gomod-go$go_version" gocache="autonomator-windows-gocache-go$go_version"
  for v in $("$engine" volume ls -q --filter name=autonomator-windows-go); do
    [[ $v == "$gomod" || $v == "$gocache" ]] || "$engine" volume rm "$v" >/dev/null 2>&1 || true
  done
fi
for i in $("$engine" image ls --format '{{.Repository}}:{{.Tag}}' autonomator-windows-build); do
  [[ ${i#localhost/} == "$image" ]] || "$engine" image rm "$i" >/dev/null 2>&1 || true
done
"$engine" build -q -t "$image" --build-arg "GO_IMAGE=docker.io/library/golang:$go_version-bookworm" - < "$scripts/linux-windows.Dockerfile" >/dev/null ||
  die "couldn't make the build image $image"

out_dir=$(cd "$(dirname "$out")" && pwd)
name=$(basename "$out")
"$engine" run --rm ${options[@]+"${options[@]}"} \
  -v "$tray:/src:ro" ${mounts[@]+"${mounts[@]}"} -v "$scripts/build-window.sh:/build-window.sh:ro" -v "$out_dir:/out" \
  -v "$gomod:/go/pkg/mod" -v "$gocache:/root/.cache/go-build" \
  -e GOOS="$goos" -e GOARCH="$goarch" -e CC="$triplet-gcc" \
  -e PKG_CONFIG_PATH= -e PKG_CONFIG_LIBDIR="/usr/lib/$triplet/pkgconfig:/usr/share/pkgconfig" \
  "$image" sh -c "/build-window.sh /src $own '/out/$name' -ldflags '$ldflags' && chown $owner '/out/$name'"

mkdir -p "$cache/$key.tmp"
cp "$out" "$cache/$key.tmp/autonomator-windows"
rm -rf "${cache:?}/${key:?}" && mv "$cache/$key.tmp" "$cache/$key"
# shellcheck disable=SC2012
ls -t "$cache" | tail -n +9 | while read -r old; do rm -rf "${cache:?}/$old"; done
echo "$out"
