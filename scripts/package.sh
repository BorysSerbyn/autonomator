#!/usr/bin/env bash
set -euo pipefail
scripts="$(cd "$(dirname "$0")" && pwd)"
kind=${1:?usage: package.sh macos|linux ...}
shift

env_var() { sed -n "s/^$2=//p" "$1" | tr -d '"'; }

case $kind in
  macos)
    app=$1 out=$2
    env="$app/Contents/Resources/install.env"
    version=$(env_var "$env" VERSION) folder=$(env_var "$env" FOLDER)
    mkdir -p "$out"
    zip="$out/$folder-$version-macos.zip"
    rm -f "$zip"
    ditto -c -k --keepParent "$app" "$zip"
    echo "$zip"
    ;;
  linux)
    core=$1 out=$2 arch=$3 env=$4 tray=$5 icons=$6 windows=${7:-}
    version=$(env_var "$env" VERSION) folder=$(env_var "$env" FOLDER) command=$(env_var "$env" COMMAND)
    templates=${TEMPLATES:-$scripts/../templates}
    name="$folder-$version-linux-$arch"
    stage=$(mktemp -d)
    trap 'rm -rf "$stage"' EXIT
    tree="$stage/$name"
    mkdir -p "$tree/bin" "$tree/share/$folder"
    cp "$core" "$tree/bin/$command"
    cp "$tray" "$tree/bin/autonomator-tray"
    chmod 755 "$tree/bin/$command" "$tree/bin/autonomator-tray"
    if [ -n "$windows" ]; then
      cp "$windows" "$tree/bin/autonomator-windows"
      chmod 755 "$tree/bin/autonomator-windows"
    fi
    cp -R "$icons" "$tree/share/$folder/tray"
    if [ -d "$templates" ]; then cp -R "$templates" "$tree/share/$folder/templates"; else mkdir "$tree/share/$folder/templates"; fi
    cp "$scripts/install-app.sh" "$scripts/scheduler.service.in" "$scripts/tray.desktop.in" "$scripts/app.desktop.in" "$scripts/windows.desktop.in" "$tree/share/$folder/"
    cp "$env" "$tree/share/$folder/install.env"
    cp "$scripts/../LICENSE.md" "$tree/share/$folder/LICENSE.md"
    mkdir -p "$out"
    out=$(cd "$out" && pwd)
    (cd "$stage" && COPYFILE_DISABLE=1 tar --no-xattrs -czf "$out/$name.tar.gz" "$name")
    echo "$out/$name.tar.gz"
    ;;
  windows)
    core=$1 out=$2 env=$3 start=$4 tray=$5 icons=$6 windows=${7:-}
    version=$(env_var "$env" VERSION) folder=$(env_var "$env" FOLDER) command=$(env_var "$env" COMMAND)
    templates=${TEMPLATES:-$scripts/../templates}
    name="$folder-$version-windows-amd64"
    stage=$(mktemp -d)
    trap 'rm -rf "$stage"' EXIT
    tree="$stage/$name"
    mkdir -p "$tree/bin" "$tree/share/$folder"
    cp "$core" "$tree/bin/$command.exe"
    cp "$start" "$tree/bin/autonomator-start.exe"
    cp "$tray" "$tree/bin/autonomator-tray.exe"
    if [ -n "$windows" ]; then cp "$windows" "$tree/bin/autonomator-windows.exe"; fi
    cp -R "$icons" "$tree/share/$folder/tray"
    if [ -d "$templates" ]; then cp -R "$templates" "$tree/share/$folder/templates"; else mkdir "$tree/share/$folder/templates"; fi
    cp "$scripts/install-app.ps1" "$tree/share/$folder/"
    cp "$env" "$tree/share/$folder/install.env"
    cp "$scripts/../LICENSE.md" "$tree/share/$folder/LICENSE.md"
    mkdir -p "$out"
    out=$(cd "$out" && pwd)
    rm -f "$out/$name.zip"
    (cd "$stage" && zip -qrX "$out/$name.zip" "$name")
    echo "$out/$name.zip"
    ;;
  relay)
    relay=$1 out=$2 version=$3 arch=$4
    name="autono-relay-$version-linux-$arch"
    stage=$(mktemp -d)
    trap 'rm -rf "$stage"' EXIT
    tree="$stage/$name"
    mkdir -p "$tree/bin" "$tree/share/autono-relay/examples"
    cp "$relay" "$tree/bin/autono-relay"
    chmod 755 "$tree/bin/autono-relay"
    cp "$scripts/../relay/examples/Dockerfile" "$scripts/../relay/examples/compose.yaml" \
      "$scripts/../relay/examples/autono-relay.service" "$tree/share/autono-relay/examples/"
    cp "$scripts/../LICENSE.md" "$tree/share/autono-relay/LICENSE.md"
    mkdir -p "$out"
    out=$(cd "$out" && pwd)
    (cd "$stage" && COPYFILE_DISABLE=1 tar --no-xattrs -czf "$out/$name.tar.gz" "$name")
    echo "$out/$name.tar.gz"
    ;;
  *) echo "package.sh: unknown kind $kind" >&2; exit 1 ;;
esac
