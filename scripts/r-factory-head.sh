#!/bin/sh
# r-factory-head.sh <p5 mountpoint> — write R's factory HEAD on a freshly made config partition (#255,
# docs/design/255-state-layout.md §3 / lifecycle "出廠（HEAD=factory）", T1): /v2/HEAD =
#   batman-r 1 / factory 0 / sum <first 16 hex of sha256(lines 1-2)>
# so a new card's first boot reads factory-pending (stage 2 then opens it for a claim), never "missing" (F5).
# Called by build-ab-image.sh right after mkfs; refuses a partition that already has /v2 (never overwrite R).
set -eu
mp=${1:?usage: r-factory-head.sh <p5 mountpoint>}
[ -d "$mp" ] || { echo "r-factory-head: $mp is not a directory" >&2; exit 1; }
d=$mp/v2
if [ -e "$d" ] || [ -L "$d" ]; then
	echo "r-factory-head: $d exists — refusing to write over R" >&2; exit 1
fi
umask 077
mkdir "$d"
sum=$(printf 'batman-r 1\nfactory 0\n' | sha256sum | cut -c1-16)
printf 'batman-r 1\nfactory 0\nsum %s\n' "$sum" > "$d/HEAD.tmp"
sync
mv "$d/HEAD.tmp" "$d/HEAD"
sync
