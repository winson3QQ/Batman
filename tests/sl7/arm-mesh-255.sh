#!/bin/bash
# tests/sl7/arm-mesh-255.sh [feed/batman-provision/files] — #255 SL-7 §4.6 (owner 2026-12-04 "修": a node that has had
# neighbours takes an update while it is alone; trace rows M1-M4). On a #255 image the helper writes no prov-state, so
# autocommit never reached the member rule that reads ota-armed.mesh and required neighbours from any node with a
# mesh-joined marker: an update (or the try-other trial) of a node alone was reverted at the deadline (reproduced on 02,
# 2026-12-04, sl7/alone-repro.txt). Now:
#   M1 batman-slot arm_mesh_record <slot>: writes /opt/batdata/state/ota-armed.mesh "<boot_id 8> <slot> <joined|radio>"
#      (0600, atomic): joined when joinwatch recorded a join this boot ($RUNDIR/joinwatch.lastjoined), else radio; no p6 =
#      nothing written, rc 1
#   M2 cmd_arm calls it before the flag is set (the app update path); try_other too (tryboot-other and boot-tidy, #405)
#   M3 autocommit on a #255 image (batconverge present) without this boot's prov-state: the arm record decides — radio
#      for this slot from the arm boot = no neighbours required (radio must come up); joined / missing / another boot's /
#      another slot's / malformed = neighbours required (fail-closed). A node with no mesh marker needs none, as before.
#   M4 a pre-#255 image without prov-state keeps today's rule (markers only)
# The decision block is extracted from the real batman-autocommit and run with a fast `sleep` and temp paths.
# Written before the code: on main / 03a32bd M1 has no function and M3 radio requires neighbours = FAIL. Zero cases = FAIL.
set -u
F=$(readlink -f "${1:-$(dirname "$0")/../../feed/batman-provision/files}")
BS=$F/usr/sbin/batman-slot; AC=$F/usr/bin/batman-autocommit
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT; pass=0; bad=0
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "ok   $1"; else bad=$((bad+1)); echo "FAIL $1: got [$2] want [$3]"; fi; }
BID=$(cat /proc/sys/kernel/random/boot_id); B8=$(echo "$BID" | cut -c1-8)

# ---- M1
fn=$(sed -n '/^arm_mesh_record() {/,/^}/p' "$BS")
if [ -z "$fn" ]; then ck "M1 arm_mesh_record exists in batman-slot" no yes
else
	fn=$(echo "$fn" | sed -e "s#/opt/batdata#$T/opt#g" -e "s#/proc/mounts#$T/mounts#g")
	# m1 <joinwatch.state: joined|notjoined|stale|none> <lastjoined: yes|no> <p6: mounted|no>
	m1(){ rm -rf "$T/opt" "$T/rd"; mkdir -p "$T/opt/state" "$T/rd"; chmod 700 "$T/rd"; u=$(cut -d. -f1 /proc/uptime)
		case "$1" in joined) echo "JOINED $u plinks=1 batman=1" > "$T/rd/joinwatch.state" ;; notjoined) echo "NOT_JOINED $u x" > "$T/rd/joinwatch.state" ;;
			stale) echo "JOINED $((u - 300)) plinks=1 batman=1" > "$T/rd/joinwatch.state" ;; esac
		[ "$2" = yes ] && echo 123 > "$T/rd/joinwatch.lastjoined"
		if [ "$3" = mounted ]; then echo "/dev/x $T/opt ext4 rw 0 0" > "$T/mounts"; else : > "$T/mounts"; fi
		RUNDIR=$T/rd bash -c "st(){ :; }; warn(){ :; }; $fn
arm_mesh_record B"; echo "rc=$? file=[$(cat "$T/opt/state/ota-armed.mesh" 2>/dev/null)] mode=$(stat -c %a "$T/opt/state/ota-armed.mesh" 2>/dev/null)"; }
	# owner 2026-12-04: what counts is the mesh state WHEN the trial is armed — a node whose neighbours left earlier in
	# this boot is alone now (joinwatch.state, written every poll); only without a fresh state does "joined earlier this
	# boot" (lastjoined) decide, the conservative side
	ck "M1 joined now -> joined"                                   "$(m1 joined yes mounted)"    "rc=0 file=[$B8 B joined] mode=600"
	ck "M1 not joined now, joined earlier this boot -> radio"      "$(m1 notjoined yes mounted)" "rc=0 file=[$B8 B radio] mode=600"
	ck "M1 not joined now, never this boot -> radio"               "$(m1 notjoined no mounted)"  "rc=0 file=[$B8 B radio] mode=600"
	ck "M1 no fresh state (stale), joined earlier -> joined"       "$(m1 stale yes mounted)"     "rc=0 file=[$B8 B joined] mode=600"
	ck "M1 no state at all, joined earlier -> joined"              "$(m1 none yes mounted)"      "rc=0 file=[$B8 B joined] mode=600"
	ck "M1 no state at all, never joined -> radio"                 "$(m1 none no mounted)"       "rc=0 file=[$B8 B radio] mode=600"
	ck "M1 p6 not mounted -> rc 1, no file"                        "$(m1 joined yes no)"         "rc=1 file=[] mode="
fi
# ---- M2
arm=$(sed -n '/^cmd_arm() {/,/^}/p' "$BS")
a1=$(echo "$arm" | grep -n 'arm_mesh_record' | head -1 | cut -d: -f1); a2=$(echo "$arm" | grep -n 'arm_tryboot' | head -1 | cut -d: -f1)
ck "M2 cmd_arm records the mesh state before arm_tryboot" "$([ -n "$a1" ] && [ -n "$a2" ] && [ "$a1" -lt "$a2" ] && echo yes)" yes
# #405 tidy-lock: the try-other checks and steps live in try_other, called by tryboot-other and by boot-tidy
tro=$(sed -n '/^try_other() {/,/^}/p' "$BS")
ck "M2 try_other uses arm_mesh_record (no fixed 'radio' line of its own)" "$(echo "$tro" | grep -c 'arm_mesh_record "\$T"')" 1
ck "M2 tryboot-other and boot-tidy both go through try_other" "$(sed -n '/^cmd_tryboot_other() {/,/^}/p' "$BS" | grep -c '^	try_other verb'):$(sed -n '/^cmd_boot_tidy() {/,/^}/p' "$BS" | grep -c 'try_other tidy')" "1:1"

# ---- M3 / M4: the decision block of autocommit
blk=$(sed -n '/^NEED_MESH=0; expected_in_mesh && NEED_MESH=1$/,/^log "mesh join required/p' "$AC")
if [ -z "$blk" ]; then ck "M3 decision block found" no yes; else
	exp=$(sed -n '/^expected_in_mesh(){/,/^}/p' "$AC")
	mkdir -p "$T/bin"; printf '#!/bin/sh\nexit 0\n' > "$T/bin/sleep"; chmod 755 "$T/bin/sleep"
	# m3 <image255 yes|no> <marker yes|no> <record line|-> -> "need=<NEED_MESH> radio=<RADIO_REQ>"
	m3(){ rm -rf "$T/st" "$T/log" "$T/rom"; mkdir -p "$T/st" "$T/log" "$T/rom/etc/init.d"
		[ "$1" = yes ] && : > "$T/rom/etc/init.d/batconverge"
		[ "$2" = yes ] && echo "first-joined boot=x" > "$T/st/mesh-joined"
		[ "$3" = - ] || echo "$3" > "$T/st/ota-armed.mesh"
		printf '20261204-000000 boot_id=aaaaaaaa prev=x\n20261204-000100 boot_id=%s prev=CLEAN\n20261204-000200 boot_id=cccccccc prev=CLEAN\n' "$B8" > "$T/log/boot-reasons.log"
		code=$(printf '%s\n%s\n' "$exp" "$blk" | sed -e "s#/opt/batdata/log/#$T/log/#g" -e "s#/rom/etc/init.d/batconverge#$T/rom/etc/init.d/batconverge#g" -e "s# /etc/init.d/batconverge# $T/none/batconverge#g")
		PATH="$T/bin:$PATH" ST=$T/st SLOT=B bash -c "log(){ :; }; otalog_k(){ :; }; $code
echo need=\$NEED_MESH radio=\$RADIO_REQ"; }
	ck "M3 #255, marker, record radio for this slot from the arm boot -> no neighbours, radio required" "$(m3 yes yes "$B8 B radio")" "need=0 radio=1"
	ck "M3 #255, marker, record joined -> neighbours required"            "$(m3 yes yes "$B8 B joined")"  "need=1 radio=1"
	ck "M3 #255, marker, no record -> neighbours required (fail-closed)"  "$(m3 yes yes -)"               "need=1 radio=1"
	ck "M3 #255, marker, record of another boot -> neighbours required"   "$(m3 yes yes "cccccccc B radio")" "need=1 radio=1"
	ck "M3 #255, marker, record for the other slot -> neighbours required" "$(m3 yes yes "$B8 A radio")" "need=1 radio=1"
	ck "M3 #255, marker, malformed record -> neighbours required"         "$(m3 yes yes "$B8 B radio extra")" "need=1 radio=1"
	ck "M3 #255, never in a mesh (no marker) -> none, as before"          "$(m3 yes no "$B8 B joined")"   "need=0 radio=0"
	ck "M4 pre-#255, marker, record radio, no prov-state -> today's rule (neighbours)" "$(m3 no yes "$B8 B radio")" "need=1 radio=0"
fi
echo "arm-mesh-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
