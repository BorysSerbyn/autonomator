#!/usr/bin/env bash
set -euo pipefail
repo="$(cd "$(dirname "$0")/.." && pwd)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail() { echo "test-build-linux-windows: $*" >&2; exit 1; }

mkdir -p "$tmp/bin" "$tmp/tray/windows"
printf 'module x\n\ngo 1.99.1\n' > "$tmp/tray/windows/go.mod"
echo 'package main' > "$tmp/tray/windows/main.go"
cat > "$tmp/bin/docker" <<'FAKE'
#!/usr/bin/env bash
echo "$*" >> "$FAKE_DOCKER_LOG"
case $1 in
  info|build) ;;
  volume)
    case $2 in
      ls) printf '%s\n' autonomator-windows-gomod autonomator-windows-gocache-go1.0.0 autonomator-windows-gocache-go1.99.1 ;;
    esac ;;
  image)
    case $2 in
      ls) printf '%s\n' autonomator-windows-build:go1.0.0 autonomator-windows-build:go1.99.1 ;;
    esac ;;
  run)
    for a in "$@"; do case $a in *:/out) dir=${a%:/out} ;; esac; done
    name=$(sed -E "s#.* '/out/([^']+)' -ldflags.*#\1#" <<<"${*: -1}")
    echo "built $(date +%s%N)" > "$dir/$name" ;;
esac
FAKE
chmod +x "$tmp/bin/docker"
export PATH="$tmp/bin:$PATH" FAKE_DOCKER_LOG="$tmp/docker.log" PA_BUILD_CACHE="$tmp/cache"
build() { "$repo/scripts/build-linux-windows.sh" "$tmp/tray" amd64 "$tmp/out/autonomator-windows" >/dev/null; }
runs() { grep -c '^run ' "$tmp/docker.log" || true; }

build
[[ $(runs) == 1 ]] || fail "the first build didn't run"
first=$(cat "$tmp/out/autonomator-windows")
grep -q 'volume rm autonomator-windows-gomod$' "$tmp/docker.log" || fail "an unversioned volume was kept"
grep -q 'volume rm autonomator-windows-gocache-go1.0.0' "$tmp/docker.log" || fail "another Go's volume was kept"
! grep -q 'volume rm autonomator-windows-gocache-go1.99.1' "$tmp/docker.log" || fail "this Go's volume was removed"
grep -q 'image rm autonomator-windows-build:go1.0.0' "$tmp/docker.log" || fail "another Go's image was kept"
grep -q -- '-v autonomator-windows-gomod-go1.99.1:/go/pkg/mod' "$tmp/docker.log" || fail "the module cache isn't this Go's volume"

rm "$tmp/out/autonomator-windows"
build
[[ $(runs) == 1 ]] || fail "the same sources were built again"
[[ $(cat "$tmp/out/autonomator-windows") == "$first" ]] || fail "the cached binary wasn't the one built"

NO_BUILD_CACHE=1 build
[[ $(runs) == 2 ]] || fail "NO_BUILD_CACHE=1 didn't build"

echo '// changed' >> "$tmp/tray/windows/main.go"
build
[[ $(runs) == 3 ]] || fail "changed sources weren't built"
"$repo/scripts/build-linux-windows.sh" "$tmp/tray" arm64 "$tmp/out/autonomator-windows" >/dev/null
[[ $(runs) == 4 ]] || fail "another architecture reused amd64's"
LINUX_WINDOWS_GO_CACHE="$tmp/go" NO_BUILD_CACHE=1 build
grep -q -- "-v $tmp/go/build:/root/.cache/go-build" "$tmp/docker.log" || fail "LINUX_WINDOWS_GO_CACHE's folder isn't Go's build cache"
mkdir "$tmp/window" && echo 'package main' > "$tmp/window/main.go"
own() { "$repo/scripts/build-linux-windows.sh" "$tmp/tray" amd64 "$tmp/out/autonomator-windows" "$tmp/window" >/dev/null; }
ran=$(runs)
own && own
[[ $(runs) == $((ran + 1)) ]] || fail "another app's window reused autonomator's, or was built twice"
grep -q -- "-v $tmp/window:/window:ro" "$tmp/docker.log" || fail "the container didn't get the other app's window"
echo '// changed' >> "$tmp/window/main.go"
own
[[ $(runs) == $((ran + 2)) ]] || fail "another app's changed window wasn't built"
echo "test-build-linux-windows: ok"
