#!/bin/bash
# N43 golden recorder: the image's uci under qemu, savedir via -t (as on the node: /tmp/.uci), TSV out.
# usage: uci-golden-tsv.sh <rootfs> > golden.tsv   (fails if the rootfs or qemu is missing — never an empty golden)
set -u
R=${1:?rootfs}
Q=$(command -v qemu-aarch64-static || command -v qemu-aarch64) || { echo "FAIL no qemu-aarch64" >&2; exit 2; }
[ -x "$R/sbin/uci" ] || { echo "FAIL no $R/sbin/uci" >&2; exit 2; }
W=$(mktemp -d); trap 'rm -rf "$W"' EXIT; mkdir -p "$W/conf" "$W/save"
printf "config thing 'one'\n\toption name 'alpha'\n" > "$W/conf/demo"
printf 'config thing\n\toption broken "unterminated\n' > "$W/conf/bad"
echo "# argv0	args	rc	stdout	stderr  (recorded from $(basename "$R")/sbin/uci under qemu, savedir -t)"
for a0 in /sbin/uci uci; do
  for args in "get demo.one.name" "get demo.one.missing" "get demo.nosection.x" "get nosuchconfig.a.b" "get bad.@thing[0].broken"; do
    # shellcheck disable=SC2086   # $args is the uci argument list, split on purpose
    out=$(cd /; $Q -L "$R" -0 "$a0" "$R/sbin/uci" -c "$W/conf" -t "$W/save" $args 2>"$W/err"); rc=$?
    printf '%s\t%s\t%s\t%s\t%s\n' "$a0" "$args" "$rc" "$out" "$(cat "$W/err")"
  done
done
