#!/bin/sh
# scripts/ci/ots-check/reader-test.sh <images dir> — #405 A group, the reader-test job (design
# docs/design/405-card-ots-design-v8.md §4.1 "reader-test job"; trace C6 = T-O2, T-O3, T-O5, T-O6). NOT in the input
# floor: it runs in its own job, reads the build job's artifact, and cannot change what is attested (attest downloads
# the build job's artifact by ID). Root (loop device, dockerd). Prints one result line per check; rc 0 = all hold.
#   - a fresh pinned dockerd 27.3.1 (with the tgz's containerd) whose data-root is a loop ext4 sized like the card's p6
#     (P6_MIN = ceil((T+I+M+2048 MiB) x 1.03 / MiB) + 128, mkfs -m 0); its free space is sampled during the load (T-O6)
#   - the tars are loaded by the REAL batman-ots-firstload loader (its boot(), paths moved into a temp root, run in the
#     foreground) — "reached the load segment" is checked, not assumed (T-O3)
#   - engine and containerd versions; every images.tags entry inspectable; the OTS package version inside the image
#     equals GATEWAY_OTS_VERSION from deploy/ots/profile.yaml (T-O5)
set -u
[ "$#" = 1 ] && [ -d "$1" ] || { echo "usage: reader-test.sh <images dir>" >&2; exit 2; }
R=$(cd "$(dirname "$0")/../../.." && pwd); IMG=$(cd "$1" && pwd)
LOCK=$R/deploy/ots/image/tools.lock; FL=$R/feed/batman-payload-host/files/etc/init.d/batman-ots-firstload
MIB=1048576; bad=0; n=0
ok(){ n=$((n + 1)); echo "ok   $*"; }; no(){ n=$((n + 1)); bad=$((bad + 1)); echo "FAIL $*"; }
W=$(mktemp -d); MNT=$W/p6; LO=""
cleanup(){ [ -f "$W/run/dockerd.pid" ] && sudo kill "$(sudo cat "$W/run/dockerd.pid")" 2>/dev/null; sleep 2
	sudo pkill -f "containerd --address $W/run/containerd.sock" 2>/dev/null
	mountpoint -q "$MNT" && sudo umount "$MNT"; [ -n "$LO" ] && sudo losetup -d "$LO"; sudo rm -rf -- "$W"; }
trap cleanup EXIT

# ---- the p6-sized data-root
T=0; M=0; for f in "$IMG"/*.tar; do s=$(stat -c %s "$f"); T=$((T + s)); [ "$s" -gt "$M" ] && M=$s; done
I=$(cat "$IMG/images.size")
P6=$(( ( (T + I + M + 2048 * MIB) * 103 / 100 + MIB - 1 ) / MIB + 128 ))
truncate -s "${P6}M" "$W/p6.img"; mkfs.ext4 -q -F -b 4096 -m 0 "$W/p6.img"
LO=$(sudo losetup --show -f "$W/p6.img"); mkdir -p "$MNT"; sudo mount "$LO" "$MNT"
sudo mkdir -p "$MNT/docker" "$MNT/apps/opentakserver/images" "$MNT/log"
sudo cp "$IMG"/*.tar "$MNT/apps/opentakserver/images/"; sudo cp "$IMG/images.sha256" "$MNT/apps/opentakserver/images/manifest.sha256"
echo "p6 data-root: $P6 MiB (P6_MIN rule; T=$T I=$I M=$M)"

# ---- the pinned engine
mkdir -p "$W/dl" "$W/bin" "$W/run"
sh "$R/scripts/ci/ots-build/fetch-pinned.sh" --lock "$LOCK" dockerd "$W/dl" > /dev/null || { no "fetch dockerd"; exit 1; }
tar -xzf "$W/dl/dockerd" -C "$W/bin"; E=$W/bin/docker
sudo env PATH="$E:/usr/sbin:/usr/bin:/sbin:/bin" "$E/containerd" --address "$W/run/containerd.sock" --root "$W/cdata" --state "$W/run/cstate" > "$W/containerd.log" 2>&1 &
sudo env PATH="$E:/usr/sbin:/usr/bin:/sbin:/bin" "$E/dockerd" --containerd "$W/run/containerd.sock" --data-root "$MNT/docker" --exec-root "$W/exec" \
	--pidfile "$W/run/dockerd.pid" -H "unix://$W/run/docker.sock" --storage-driver overlay2 --bridge=none \
	--iptables=false --ip6tables=false > "$W/dockerd.log" 2>&1 &
i=0; until sudo "$E/docker" -H "unix://$W/run/docker.sock" version > /dev/null 2>&1; do i=$((i + 1)); [ "$i" -lt 60 ] || break; sleep 1; done
D(){ sudo "$E/docker" -H "unix://$W/run/docker.sock" "$@"; }
want=$(awk '$1 == "dockerd" {print $2}' "$LOCK")
[ "$(D version -f '{{.Server.Version}}' 2>/dev/null)" = "$want" ] && ok "T-O2 engine $want" || no "T-O2 engine is not $want"
cid=$(D info -f '{{.ContainerdCommit.ID}}' 2>/dev/null); "$E/containerd" --version | grep -q -- "$cid" && [ -n "$cid" ] \
	&& ok "T-O2 containerd is the tgz's ($cid)" || no "T-O2 containerd [$cid] is not the tgz's"

# ---- the real firstload loader, in the foreground, against this dockerd
FR=$W/fl; mkdir -p "$FR/lib" "$FR/bin" "$FR/run"
printf 'RUNDIR=%s/run/batman\nbatman_rundir(){ mkdir -p -m 700 "$RUNDIR"; }\n' "$FR" > "$FR/lib/rundir.sh"
printf '#!/bin/sh\nexec sudo %s -H unix://%s "$@"\n' "$E/docker" "$W/run/docker.sock" > "$FR/bin/docker"; chmod 755 "$FR/bin/docker"
printf '#!/bin/sh\nexec "$@"\n' > "$FR/bin/setsid"; chmod 755 "$FR/bin/setsid"
sed -e "s#/usr/lib/batman/#$FR/lib/#g" -e "s#/etc/init.d/batconverge#$FR/none#g" -e "s#/opt/batdata/apps#$MNT/apps#g" \
	-e "s#/opt/batdata/log#$MNT/log#g" -e "s#/etc/init.d/\$g#$FR/none#g" -e "s#/etc/rc.d/#$FR/none/#g" \
	-e "s#' >/dev/null 2>&1 </dev/null &#'#" "$FL" > "$FR/fl.sh"
( while :; do df -Pk "$MNT" | awk 'NR==2{print $4}' >> "$W/free.log"; sleep 1; done ) & SAMP=$!
sudo env PATH="$FR/bin:/usr/sbin:/usr/bin:/sbin:/bin" sh -c ". '$FR/fl.sh'; boot" > "$W/fl.out" 2>&1
kill "$SAMP" 2>/dev/null
grep -q "firstload start" "$MNT/log/firstload.log" 2>/dev/null && grep -q "firstload end" "$MNT/log/firstload.log" \
	&& ok "T-O3 the firstload load segment ran (start .. end in its log)" || no "T-O3 the firstload load segment did not run: $(tail -3 "$MNT/log/firstload.log" 2>/dev/null | tr '\n' '|')"
nl=$(ls "$MNT/apps/opentakserver/images/loaded/" 2>/dev/null | grep -c '\.tar$'); nt=$(ls "$IMG"/*.tar | wc -l)
[ "$nl" = "$nt" ] && [ -z "$(ls "$MNT/apps/opentakserver/images/failed/" 2>/dev/null)" ] \
	&& ok "T-O6 all $nt tars loaded in a P6_MIN-sized p6 (none quarantined)" || no "T-O6 loaded $nl of $nt (log: $(grep -m2 'FAILED\|MISMATCH' "$MNT/log/firstload.log" | tr '\n' '|'))"
low=$(sort -n "$W/free.log" | head -n 1); echo "T-O6 lowest free space during the load: $((low / 1024)) MiB of $P6 MiB"

# ---- tags and the OTS version
while read -r t; do D image inspect "$t" > /dev/null 2>&1 && ok "T-O2 $t inspectable" || no "T-O2 $t not loaded"; done < "$IMG/images.tags"
ots=$(grep '^batman/ots:' "$IMG/images.tags")
gw=$(sed -n 's/.*GATEWAY_OTS_VERSION: *"\([^"]*\)".*/\1/p' "$R/deploy/ots/profile.yaml" | head -n 1)
v=$(D run --rm --network none --entrypoint /app/venv/bin/python "$ots" -c 'import importlib.metadata as m; print(m.version("opentakserver"))' 2> "$W/t5.err")
[ -n "$gw" ] && [ "$v" = "$gw" ] && ok "T-O5 OTS $v = GATEWAY_OTS_VERSION" || { no "T-O5 OTS version [$v] != GATEWAY_OTS_VERSION [$gw]"
	echo "T-O5 docker run stderr:"; tail -n 20 "$W/t5.err"; echo "T-O5 dockerd log tail:"; sudo tail -n 20 "$W/dockerd.log"; }
echo "reader-test: $((n - bad)) ok, $bad fail, $n run"
[ "$n" -gt 0 ] && [ "$bad" = 0 ]
