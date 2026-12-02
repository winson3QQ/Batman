#!/bin/bash
# tests/sl3/ota-gate-255.sh [batman-slot] — #255 SL-3 §9 / §10 (s6-maint-study G1, I8, N72): batman-slot writes or arms a
# slot only when the helper's ota-gate says so. ota_gate and its helpers are extracted from the real file and run with
# stubs (no root, no node): stage 1 asks `batman-provhelper --ota-gate` (rc 0 ok, else rc 19, the helper not running
# too) and records the answer; stage 2 (no helper: sysupgrade's ramfs) passes only on a stage-1 "ok" <= 600 s old;
# `allowed NO_MAINT` passes only on a bench rom. node_checks runs ota_gate and power_ok; `power-ok` is a subcommand.
# A run that executes zero cases FAILs. Negative control: a batman-slot without the gate → FAIL "ota_gate missing".
set -u
BS=$(readlink -f "${1:-feed/batman-provision/files/usr/sbin/batman-slot}")
[ -f "$BS" ] || { echo "FAIL missing $BS"; exit 1; }
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT; fails=0; cases=0
ok(){ echo "ok   $*"; }; no(){ echo "FAIL $*"; fails=$((fails+1)); }
fns=""
for f in bench_rom ota_gate_write ota_gate_refused ota_gate; do
	b=$(awk "/^$f\\(\\) \\{/,/^\\}/" "$BS")
	[ -n "$b" ] || { no "$f missing from $BS"; echo "OTA-GATE-255 cases=$cases fails=$fails"; exit 1; }
	fns="$fns$b
"
done
echo "$fns" | sed -e "s#/rom/etc/batman-build#$T/build#g" -e "s#/proc/uptime#$T/uptime#g" > "$T/gate.sh"
nc=$(awk '/^node_checks\(\) \{/,/^\}/' "$BS")
g=$(echo "$nc" | grep -n '^[[:space:]]*ota_gate' | head -1 | cut -d: -f1)
pw=$(echo "$nc" | grep -n '^[[:space:]]*power_ok' | head -1 | cut -d: -f1)
arm=$(awk '/^cmd_arm\(\) \{/,/^\}/' "$BS")
an=$(echo "$arm" | grep -n '^[[:space:]]*node_checks' | head -1 | cut -d: -f1)
ap=$(echo "$arm" | grep -n 'power_ok ota || die_c 20' | head -1 | cut -d: -f1)
p5=$(echo "$nc" | grep -n '^[[:space:]]*p5_freshness_gate' | head -1 | cut -d: -f1)
cases=$((cases+1)); [ -n "$g" ] && ok "node_checks runs ota_gate" || no "node_checks: no ota_gate"
# procd runs node_checks (sysupgrade's image validation) and waits; power_ok asks procd over ubus → deadlock, watchdog
cases=$((cases+1)); [ -z "$pw" ] && ok "node_checks does not run power_ok (procd deadlock)" || no "node_checks calls power_ok (line $pw): procd's validation deadlocks"
cases=$((cases+1)); [ -n "$an" ] && [ -n "$ap" ] && [ "$an" -lt "$ap" ] && ok "cmd_arm runs power_ok after node_checks (§10: before the apply)" || no "cmd_arm: node_checks=${an:-none} power_ok=${ap:-none}"
# SL-3 §11: the v1 p5 freshness gate judges a #255 node (R on p5) stale for good — node_checks must not call it
cases=$((cases+1)); [ -z "$p5" ] && ok "node_checks does not run the v1 p5 freshness gate" || no "node_checks still calls p5_freshness_gate (line $p5)"
cases=$((cases+1)); grep -q '^	power-ok)   power_ok ota || exit 1' "$BS" && ok "power-ok subcommand" || no "no power-ok subcommand"
cases=$((cases+1)); grep -q 'precheck-node|write|arm|disarm|bootinfo|power-ok) detect_layout' "$BS" && ok "power-ok detects the layout" || no "power-ok without detect_layout"
mkdir -p "$T/bin" "$T/run"
cat > "$T/stubs.sh" <<'STUBS'
die_c(){ echo "DIE $1 $2" >> "$LOG"; exit "$1"; }
warn(){ echo "WARN $*" >> "$LOG"; }
allowed(){ [ "$1" = NO_MAINT ] && [ "$G_ALLOW" = 1 ]; }
STUBS
# helper <rc> <line>: the stub batman-provhelper (stage 1); none = stage 2
helper(){
	rm -f "$T/bin/batman-provhelper"
	[ "$1" = none ] && return
	printf '#!/bin/sh\n[ "$1" = --ota-gate ] || exit 9\necho "%s"\nexit %s\n' "$2" "$1" > "$T/bin/batman-provhelper"
	chmod +x "$T/bin/batman-provhelper"
}
# run [ALLOW] [BENCH]
run(){
	rm -f "$T/log"; echo "${3:-5000}.12 1.0" > "$T/uptime"
	if [ "${2:-0}" = 1 ]; then echo BATMAN_BENCH_TRUST=T > "$T/build"; else echo BATMAN_VERSION=x > "$T/build"; fi
	env -i PATH="$T/bin:/usr/bin:/bin" LOG="$T/log" G_T="$T" G_ALLOW="${1:-0}" \
		bash -c 'RUNDIR=$G_T/run; RDOK=1; . "$G_T/stubs.sh"; OTAGATE=$RUNDIR/ota-gate.rc; OTAGATE_MAX_AGE=600; . "$G_T/gate.sh"; ota_gate; echo PASSED >> "$LOG"' </dev/null >/dev/null 2>&1
	RC=$?
}
passed(){ [ "$RC" = 0 ] && grep -q '^PASSED$' "$T/log"; }
refused(){ [ "$RC" = 19 ] && grep -q '^DIE 19 ' "$T/log" && ! grep -q '^PASSED$' "$T/log"; }
expect(){ cases=$((cases+1)); if eval "$2"; then ok "$1"; else no "$1 — rc=$RC log=[$(tr '\n' ' ' < "$T/log" 2>/dev/null)] rc-file=[$(cat "$T/run/ota-gate.rc" 2>/dev/null)]"; fi; }
rcfile(){ [ "$(cut -d' ' -f1 "$T/run/ota-gate.rc" 2>/dev/null)" = "$1" ]; }

helper 0 "ota-gate: ok";                                         run;       expect "stage 1, ok" 'passed && rcfile ok'
helper 1 "ota-gate: refused: not in maintenance mode";           run;       expect "stage 1, refused" 'refused && rcfile refused && grep -q "not in maintenance mode" "$T/log"'
helper 2 "ota-gate: refused: the helper is not reachable (x)";   run;       expect "stage 1, the helper not running (N72)" 'refused'
helper 1 "ota-gate: refused: not in maintenance mode";           run 1 1;   expect "stage 1, refused, override on a bench rom (I8)" 'passed && grep -q "^WARN OVERRIDE allow-no-maint" "$T/log" && rcfile override'
helper none;                                                     run 0 0 5100; expect "stage 2 after a bench override: passes without /rom (the ramfs has none)" 'passed'
helper 1 "ota-gate: refused: not in maintenance mode";           run 1 0;   expect "stage 1, refused, override on a production rom" 'refused'
helper 0 "ota-gate: ok"; run; helper none;                       run 0 0 5300; expect "stage 2, stage-1 ok 300 s old (G1)" 'passed'
                                                                 run 0 0 5601; expect "stage 2, stage-1 ok 601 s old" 'refused'
helper 1 "ota-gate: refused: x"; run; helper none;               run 0 0 5010; expect "stage 2, stage 1 refused" 'refused'
rm -f "$T/run/ota-gate.rc";                                      run;       expect "stage 2, no stage-1 answer" 'refused'
echo "ok 4990" > "$T/run/real"; ln -s "$T/run/real" "$T/run/ota-gate.rc"; run; expect "stage 2, a symlinked answer" 'refused'
rm -f "$T/run/ota-gate.rc"; echo "ok x" > "$T/run/ota-gate.rc";  run;       expect "stage 2, a malformed answer" 'refused'
rm -f "$T/run/ota-gate.rc";                                      run 1 1;   expect "stage 2, no answer, override on a bench rom" 'passed'
echo "OTA-GATE-255 cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
