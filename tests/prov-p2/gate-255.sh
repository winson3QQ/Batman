#!/bin/bash
# tests/prov-p2/gate-255.sh — /usr/lib/batman/gate.sh `batman_gate <service>` (docs/design/255-state-layout.md §6.2;
# trace rows §5 "RUNDIR verdict / converged" read side, §7 "F1 / F5 時網路上的人拿不到存取", "一律 fail-closed", N28).
# A copy of gate.sh with its fixed paths pointed into a temp tree (production takes no path from the environment,
# #280); rundir.sh is the real one with RUNDIR moved. Every case runs the gate in busybox-compatible sh.
# Written before the code (TDD, owner 2026-11-30). Nothing checked = FAIL.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
G=${GATE:-$R/feed/batman-provision/files/usr/lib/batman/gate.sh}
RD=$R/feed/batman-provision/files/usr/lib/batman/rundir.sh
[ -f "$G" ] || { echo "FAIL no $G"; exit 1; }
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/lib" "$T/run" "$T/rom/etc"; chmod 0755 "$T/run"
BID=0b2c3d4e-1111-2222-3333-444455556666
echo "$BID" > "$T/boot_id"
sed "s#^RUNDIR=.*#RUNDIR=$T/run/batman#" "$RD" > "$T/lib/rundir.sh"
sed -e "s#/usr/lib/batman/rundir.sh#$T/lib/rundir.sh#g" -e "s#/proc/sys/kernel/random/boot_id#$T/boot_id#g" \
	-e "s#/rom/etc/batman-build#$T/rom/etc/batman-build#g" "$G" > "$T/lib/gate.sh"
# logger stub (the gate logs refusals)
mkdir -p "$T/bin"; printf '#!/bin/sh\necho "LOG $*" >> %s/log\n' "$T" > "$T/bin/logger"; chmod +x "$T/bin/logger"
pass=0; bad=0
gate(){ PATH="$T/bin:/usr/bin:/bin" sh -c ". '$T/lib/gate.sh'; batman_gate '$1'" >/dev/null 2>&1 && echo allow || echo deny; }
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); else bad=$((bad+1)); echo "BAD  $1: got $2 want $3"; fi; }
state(){ # <verdict line or -> <converged content or -> [bench]
	rm -rf "$T/run/batman"; mkdir -m 700 "$T/run/batman"
	# %b: callers spell a newline as \n (a $(...) would drop a real trailing one)
	[ "$1" = - ] || printf '%b' "$1" > "$T/run/batman/verdict"
	[ "$2" = - ] || printf '%b' "$2" > "$T/run/batman/converged"
	if [ "${3:-}" = bench ]; then printf 'BATMAN_VERSION=x.bench\nBATMAN_BENCH_TRUST=T\n' > "$T/rom/etc/batman-build"
	else printf 'BATMAN_VERSION=x\n' > "$T/rom/etc/batman-build"; fi
}
v(){ printf 'v1 %s %s\\n' "$BID" "$*"; }
C="$BID\\n"
# the table (production rom)
for code in valid f1 factory-pending "f5 broken"; do
	state "$(v $code)" "$C"
	for s in dropbear uhttpd rpcd openmanetd dockerd batman-ots-firstload batman-payload-ots network wpad mesh11sd batman-provd log; do
		case "$s:${code%% *}" in
		dropbear:valid|uhttpd:valid|rpcd:valid) want=allow ;;
		dropbear:*|uhttpd:*|rpcd:*) want=deny ;;
		openmanetd:f5) want=deny ;; openmanetd:*) want=allow ;;
		dockerd:valid|batman-ots-firstload:valid|batman-payload-ots:valid) want=allow ;;
		dockerd:*|batman-ots-firstload:*|batman-payload-ots:*) want=deny ;;
		*) want=allow ;;   # not gated: network, wpad, mesh11sd, provd, the rest
		esac
		ck "prod $code $s" "$(gate $s)" "$want"
	done
done
# bench rom: dropbear runs in every verdict (it accepts only the lab keys converge wrote); the rest unchanged
for code in valid f1 factory-pending "f5 broken"; do
	state "$(v $code)" "$C" bench
	ck "bench $code dropbear" "$(gate dropbear)" allow
	ck "bench $code uhttpd" "$(gate uhttpd)" "$([ "$code" = valid ] && echo allow || echo deny)"
done
# fail closed: anything not a settled verdict of THIS boot
state "$(v valid)" -;                                ck "no converged" "$(gate uhttpd)" deny
state - "$C";                                        ck "no verdict" "$(gate uhttpd)" deny
state "$(v valid)" "other-boot
";                                                   ck "converged other boot" "$(gate uhttpd)" deny
state "v1 other-boot valid
" "$C";                                              ck "verdict other boot" "$(gate uhttpd)" deny
state "v2 $BID valid
" "$C";                                              ck "verdict v2" "$(gate uhttpd)" deny
state "v1 $BID valid" "$C";                          ck "verdict torn (no newline)" "$(gate uhttpd)" deny
state "v1 $BID valid extra
" "$C";                                              ck "verdict extra field" "$(gate uhttpd)" deny
state "v1 $BID open
" "$C";                                              ck "verdict unknown code" "$(gate uhttpd)" deny
state "v1 $BID f7
" "$C";                                                ck "f7 (dropped 2026-12-01) is malformed" "$(gate openmanetd)" deny
state "v1 $BID f5
" "$C";                                              ck "f5 without reason (openmanetd)" "$(gate openmanetd)" deny
state "$(v valid)
$(v valid)
" "$C";                                              ck "verdict two lines" "$(gate uhttpd)" deny
state "$(v valid)" "$C"; mv "$T/run/batman/verdict" "$T/v"; ln -s "$T/v" "$T/run/batman/verdict"
                                                     ck "verdict symlink" "$(gate uhttpd)" deny
state "$(v valid)" "$C"; mv "$T/run/batman/converged" "$T/c"; ln -s "$T/c" "$T/run/batman/converged"
                                                     ck "converged symlink" "$(gate uhttpd)" deny
state "$(v valid)" "$C"; chmod 0755 "$T/run/batman"; ck "RUNDIR not 0700" "$(gate uhttpd)" deny
state "$(v valid)" "$C"; rm -f "$T/boot_id";        ck "boot_id unreadable" "$(gate uhttpd)" deny; echo "$BID" > "$T/boot_id"
state "v1 $BID valid\\nx" "$C";                       ck "verdict line then an unterminated tail" "$(gate uhttpd)" deny
# a bench rom is fail-closed too: no settled verdict, or a malformed one, keeps dropbear down
state "$(v f1)" - bench;                             ck "bench, no converged: dropbear" "$(gate dropbear)" deny
state "v1 $BID f5\\n" "$C" bench;                     ck "bench, f5 without reason (malformed): dropbear" "$(gate dropbear)" deny
state "$(v valid)" "$C"; ck "control: valid allows uhttpd" "$(gate uhttpd)" allow
# a refusal is logged with the service and the code, never more
: > "$T/log"; state "$(v f5 broken)" "$C"; gate rpcd >/dev/null
grep -q "rpcd" "$T/log" && grep -q "f5" "$T/log" && ck "refusal logged" ok ok || ck "refusal logged" "$(cat "$T/log")" "a line naming rpcd and f5"
echo "gate-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
