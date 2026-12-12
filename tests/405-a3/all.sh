#!/bin/sh
# #405 A3: every scenario, then one replay over all of them. root, in WSL.
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
export OUT=${OUT:-/root/a3}
dirs=""
for op in off on; do
	for mopt in rw,noatime rw,noatime,dirsync; do
		m=$( [ "$mopt" = rw,noatime ] && echo def || echo dsync )
		sh "$HERE/scenario.sh" "p3-$op-$m" p3 0 no "$op" "$mopt" >/dev/null
		dirs="$dirs $OUT/p3-$op-$m"
		for fill in 0 3 5 8 12 16 20; do
			for hole in no yes; do
				n="p1-$op-$m-f$fill-h$hole"
				sh "$HERE/scenario.sh" "$n" p1 "$fill" "$hole" "$op" "$mopt" >/dev/null
				dirs="$dirs $OUT/$n"
			done
		done
	done
done
python3 "$HERE/replay.py" $dirs
