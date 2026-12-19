#!/bin/sh
# scripts/ci/ots-build/common.sh — helpers sourced by build.sh (#405 A). No commands of its own.
say(){ echo "ots-build: $*"; }
die(){ echo "ots-build: FAIL: $*" >&2; exit 1; }
# tarname <tag>: the filename contract — lowercase, "/" and ":" -> "_", ".tar"
tarname(){ printf '%s.tar' "$(printf '%s' "$1" | tr 'A-Z' 'a-z' | tr '/:' '__')"; }
