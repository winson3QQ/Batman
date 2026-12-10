#!/bin/bash
# tests/rtc174/harness-174.sh — the harness itself (lib.sh prep_script): a script run through it must fail on what the
# node's busybox lacks, and still work with what it has. Without this a harness bug passes every test (2026-12-10: a
# hand-typed applet list left out `head`, and the host's static busybox ignored PATH fakes — both found by hand).
set -u
. "$(dirname "$0")/lib.sh"
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT; mkdir -p "$T/fake"
printf '#!%s sh\necho FAKE-DATE\n' "$BB" > "$T/fake/date"; chmod 755 "$T/fake/date"
try(){ printf '#!/bin/sh\n%s\n' "$1" > "$T/s.src"; prep_script "$T/s.src" "$T/s" "$T/fake"
	env -i PATH=/usr/bin:/bin "$BB" sh "$T/s" >/dev/null 2>&1; echo $?; }
ck "stat is not on the node"          "$([ "$(try 'stat /')" != 0 ] && echo fails)" fails
ck "usleep is not on the node"        "$([ "$(try 'usleep 1')" != 0 ] && echo fails)" fails
ck "timeout is not on the node"       "$([ "$(try 'timeout 1 true')" != 0 ] && echo fails)" fails
ck "flock -w is not busybox's"        "$([ "$(try ': > '"$T"'/l; exec 3>'"$T"'/l; flock -w 1 3')" != 0 ] && echo fails)" fails
ck "flock -n works"                   "$(try ': > '"$T"'/l; exec 3>'"$T"'/l; flock -n 3')" 0
ck "head is on the node"              "$(try 'echo a | head -1 >/dev/null')" 0
ck "test -ef is on the node"          "$(try '[ / -ef / ]')" 0
ck "a fake wins over the host applet" "$(printf '#!/bin/sh\ndate\n' > "$T/d.src"; prep_script "$T/d.src" "$T/d" "$T/fake"; env -i PATH=/usr/bin:/bin "$BB" sh "$T/d")" FAKE-DATE
summary harness-174
