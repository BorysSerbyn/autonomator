#!/usr/bin/env bash
sha256() { sha256sum "$@"; }
user_cache_dir() { echo "${XDG_CACHE_HOME:-$HOME/.cache}"; }
