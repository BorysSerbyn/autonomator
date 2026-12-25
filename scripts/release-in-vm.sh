#!/usr/bin/env bash
set -euo pipefail
scripts="$(cd "$(dirname "$0")" && pwd)"
die() { echo "release-in-vm: $*" >&2; exit 1; }
part=${1:?usage: release-in-vm.sh major|minor|patch}
vm=${MACOS_VM:-$HOME/VMs/macos-ci}
cert=${SIGNING_DIR:-$HOME/.local/share/autonomator-signing}
[[ -x $vm/run ]] || die "no macOS VM in $vm (MACOS_VM)"
[[ -f $cert/cert.p12 && -f $cert/password ]] || die "no cert.p12 and password in $cert (SIGNING_DIR)"
in_vm() { ssh -F "$vm/ssh_config" -o BatchMode=yes macos-ci "$@"; }
copy() { scp -q -F "$vm/ssh_config" "$@"; }

exec 9> "$vm/.lock"
flock -n 9 || { echo "release-in-vm: waiting for another run in the VM"; flock 9; }
export MACOS_VM_LOCKED=1
in_vm 'launchctl print gui/501 >/dev/null 2>&1' || "$vm/start" 9>&-

"$scripts/release.sh" "$part"
tag=$(git describe --tags --exact-match --match 'v[0-9]*.[0-9]*.[0-9]*' HEAD)
sha=$(git rev-parse HEAD)
out="$PWD/build/release/$tag"
rm -rf "$out" && mkdir -p "$out"
signing='' checks='' ready=''
cleanup() {
  [[ -z $checks ]] || wait "$checks" || true
  [[ -z $signing ]] || in_vm "rm -rf '$signing'" || true
  [[ -n $ready && -z ${DRY_RUN:-} ]] || git tag -d "$tag"
}
trap cleanup EXIT

GIT_SSH_COMMAND="ssh -F $vm/ssh_config" git push -qf macos-ci:repo.git "refs/tags/$tag" "$sha:refs/heads/release"
echo "release-in-vm: $tag: checking it, and building and signing its app"
"$vm/run" "$sha" > "$out/checks.log" 2>&1 & checks=$!
signing=$(in_vm 'mktemp -d')
copy "$cert/cert.p12" "$cert/password" "macos-ci:$signing/"
in_vm "bash -s '$sha' '$signing'" > "$out/build.log" 2>&1 <<'VM' || { tail -40 "$out/build.log" >&2; die "the macOS app wasn't built: nothing is released"; }
set -euo pipefail
export PATH=$HOME/sdk/go/bin:$PATH
src=$HOME/work/release
[ -d "$src" ] || git clone -q "$HOME/repo.git" "$src"
cd "$src"
git fetch -q --force --tags origin '+refs/heads/*:refs/remotes/origin/*'
git checkout -qf --detach "$1"
git clean -fdq
rm -rf build
SIGN_P12=$2/cert.p12 SIGN_P12_PASSWORD=$(cat "$2/password") scripts/with-signing-cert.sh make package MACOS_ARCH=arm64 SOURCE_DIR= < /dev/null
codesign --verify --deep --strict build/*.app
VM
copy "macos-ci:work/release/build/dist/*-macos.zip" "$out/"
passed=1
wait "$checks" || passed=''
checks=''
cat "$out/checks.log"
[[ -n $passed ]] || die "the macOS checks failed: nothing is released"
zip=$(find "$out" -name '*-macos.zip')
ready=1
MACOS_ZIP=$zip "$scripts/publish.sh" || die "$tag isn't published. Its app is built and checked: make publish-macos MACOS_ZIP=$zip tries again, git tag -d $tag gives it up"
