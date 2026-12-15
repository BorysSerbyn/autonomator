#!/usr/bin/env bash
sha256() { shasum -a 256 "$@"; }
user_cache_dir() { echo "$HOME/Library/Caches"; }
