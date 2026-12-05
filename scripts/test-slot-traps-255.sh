#!/bin/bash
# scripts/test-slot-traps-255.sh — offline test of batman-slot's cleanup traps (#255, bench finding 2026-12-05): a
# batman-slot that mounted the other slot's boot FAT and is then ended by SIGPIPE (its reader closed the pipe:
# `batman-slot bootinfo B | head -1`), SIGINT, SIGHUP or SIGTERM must unmount it. The trap lines are taken from the
# real script (feed/batman-provision/files/usr/sbin/batman-slot, or $SLOT_SRC) and run under busybox ash (the node's
# shell) and dash with umount / rmdir / sync replaced by recorders. No node, no mount. Zero cases run = FAIL.
# Negative control: SLOT_SRC=<a batman-slot without the PIPE/INT/HUP traps> -> the pipe, int and hup cases FAIL.
set -u
REPO=$(cd "$(dirname "$0")/.." && pwd)
SRC=${SLOT_SRC:-$REPO/feed/batman-provision/files/usr/sbin/batman-slot}
P=0; F=0
chk(){ if [ "$2" = "$3" ]; then echo "ok   $1"; P=$((P + 1)); else echo "FAIL $1: got [$2] want [$3]"; F=$((F + 1)); fi; }
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
# the trap lines between the MOUNTED_HERE initialisation and mbr_load, as the product has them
sed -n '/^MOUNTED_HERE=0; BM=""$/,/^mbr_load()/p' "$SRC" | grep '^trap ' > "$T/traps"
[ -s "$T/traps" ] || { echo "FAIL no trap lines found in $SRC"; echo "SLOT-TRAPS 0 passed, 1 failed"; exit 1; }
grep -q "' EXIT$" "$T/traps" || { echo "FAIL no EXIT trap among: $(cat "$T/traps")"; echo "SLOT-TRAPS 0 passed, 1 failed"; exit 1; }
# the body: recorders, the product's traps, "a FAT is mounted here", then what the case does
mk(){ { cat <<EOF2
umount(){ echo "umount \$1" >> "$T/rec"; }
rmdir(){ echo "rmdir \$1" >> "$T/rec"; }
sync(){ :; }
MBR_FILE=$T/mbr; : > "\$MBR_FILE"
MOUNTED_HERE=0; BM=""
EOF2
	cat "$T/traps"
	echo "BM=$T/mnt/slotboot.x; MOUNTED_HERE=1; echo ready > $T/ready"
	cat; } > "$T/body.sh"; }
SHS="dash"; command -v busybox >/dev/null && busybox ash -c true 2>/dev/null && SHS="busybox_ash dash"
for sh in $SHS; do
	run=${sh/_/ }
	# pipe: the reader takes one line and leaves; the shell's next echo gets SIGPIPE (the bench case)
	rm -f "$T/rec" "$T/ready"
	mk <<'EOF2'
echo line1
sleep 0.5
i=0; while [ $i -lt 200 ]; do echo "line $i"; i=$((i + 1)); done
EOF2
	$run "$T/body.sh" 2>/dev/null | head -1 >/dev/null
	chk "$sh pipe closed early: the FAT is unmounted" "$(cat "$T/rec" 2>/dev/null | tr '\n' ';')" "umount $T/mnt/slotboot.x;rmdir $T/mnt/slotboot.x;"
	for sg in INT HUP TERM; do
		rm -f "$T/rec" "$T/ready"
		mk <<'EOF2'
i=0; while [ $i -lt 100 ]; do sleep 0.1; i=$((i + 1)); done
EOF2
		# in the foreground under timeout: a background job of a non-interactive shell starts with SIGINT ignored,
		# and a trap cannot take an ignored signal back (the INT case would pass with or without the trap)
		timeout --preserve-status -s $sg 1 $run "$T/body.sh" >/dev/null 2>&1; rc=$?
		chk "$sh SIG$sg: the script was running when the signal came" "$(cat "$T/ready" 2>/dev/null)" "ready"
		chk "$sh SIG$sg: the FAT is unmounted" "$(cat "$T/rec" 2>/dev/null | tr '\n' ';')" "umount $T/mnt/slotboot.x;rmdir $T/mnt/slotboot.x;"
		case $sg in INT) w=130 ;; HUP) w=129 ;; TERM) w=143 ;; esac
		chk "$sh SIG$sg: exit code" "$rc" "$w"
	done
	# a normal end unmounts once (the EXIT trap alone)
	rm -f "$T/rec"; mk <<'EOF2'
exit 0
EOF2
	$run "$T/body.sh" >/dev/null 2>&1
	chk "$sh normal exit: unmounted once" "$(grep -c '^umount ' "$T/rec" 2>/dev/null)" "1"
done
echo "SLOT-TRAPS $P passed, $F failed"
[ "$P" -gt 0 ] && [ "$F" = 0 ]
