#!/usr/bin/env bash
engine_behind() {
  case $1 in
    *podman*) echo "$1" ;;
    *) if "$1" info --format '{{.Host.Security.Rootless}}' >/dev/null 2>&1; then echo podman; else echo "$1"; fi ;;
  esac
}
container_engine() {
  local e
  if [ -n "${CONTAINER:-}" ]; then
    command -v "$CONTAINER" >/dev/null || { echo "CONTAINER=$CONTAINER isn't installed" >&2; return 1; }
    "$CONTAINER" info >/dev/null 2>&1 || { echo "$CONTAINER doesn't answer: start it, or check that you may use it ($CONTAINER info says why)" >&2; return 1; }
    engine_behind "$CONTAINER"
    return
  fi
  for e in docker podman; do
    if command -v "$e" >/dev/null && "$e" info >/dev/null 2>&1; then engine_behind "$e"; return; fi
  done
  echo "neither Docker nor Podman answers: install or start one (on a Mac, OrbStack, Docker Desktop or Colima), or name one with CONTAINER=" >&2
  return 1
}
