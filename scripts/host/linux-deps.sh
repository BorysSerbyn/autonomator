#!/usr/bin/env bash
set -euo pipefail
die() { echo "linux-deps.sh: $*" >&2; exit 1; }

windows_libs_dnf=(mesa-libGL-devel mesa-libEGL-devel libX11-devel libXcursor-devel libXrandr-devel libXinerama-devel libXi-devel libXxf86vm-devel wayland-devel libxkbcommon-devel)
windows_libs_apt=(libgl-dev libegl-dev libx11-dev libxcursor-dev libxrandr-dev libxinerama-dev libxi-dev libxxf86vm-dev libwayland-dev libxkbcommon-dev)
if command -v dnf >/dev/null; then
  sudo dnf install -y golang ShellCheck gcc pkgconf-pkg-config "${windows_libs_dnf[@]}"
elif command -v apt-get >/dev/null; then
  sudo apt-get update
  sudo apt-get install -y golang-go shellcheck gcc pkg-config "${windows_libs_apt[@]}"
else
  die "no dnf or apt-get here: install Go, shellcheck, gcc, pkg-config and the X11, OpenGL and Wayland headers yourself, then run this again for golangci-lint"
fi

[ -n "$(go env GOTOOLCHAIN)" ] || die "this Go ($(go env GOVERSION)) is older than 1.21, so it can't fetch the version core/go.mod asks for: install a newer one (https://go.dev/dl), then run this again"
bin=${BIN_DIR:-$HOME/.local/bin}
go_version=$(sed -n 's/^go //p' "$(dirname "$0")/../../core/go.mod")
GOTOOLCHAIN="go$go_version+auto" GOBIN="$bin" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
case ":$PATH:" in *":$bin:"*) ;; *) echo "linux-deps.sh: golangci-lint is in $bin, which isn't on your PATH" ;; esac
command -v docker >/dev/null || command -v podman >/dev/null || echo "linux-deps.sh: neither Docker nor Podman is installed: make package-linux, install and ci need one for the windows app (or LINUX_WINDOWS=native, which builds it with these libraries)"
