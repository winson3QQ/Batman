#!/bin/bash
# tests/prov-p2/firstload-gate-255.sh — batman-ots-firstload is not a procd service (only boot()), so rc.common's
# gate does not cover it: its boot() asks the #255 gate itself, first (docs/design/255-state-layout.md §6.2; trace
# §7 "F1 / F5 時網路上的人拿不到存取"). The real boot() with its fixed paths moved into a temp root and a stub gate.
# Cases: a #255 image (batconverge present) refused -> nothing loaded, rc 1, logged; allowed -> proceeds; gate.sh
# missing on a #255 image -> refused; a pre-#255 image -> not gated. Written before the code. Nothing checked = FAIL.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
FL=$R/feed/batman-payload-host/files/etc/init.d/batman-ots-firstload
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/etc/init.d" "$T/usr/lib/batman" "$T/apps/ots/images" "$T/run" "$T/bin"; chmod 0755 "$T/run"
: > "$T/apps/ots/images/ots.tar"
printf 'RUNDIR=%s/run/batman\nbatman_rundir(){ mkdir -p -m 700 "$RUNDIR"; }\n' "$T" > "$T/usr/lib/batman/rundir.sh"
printf '#!/bin/sh\necho "LOG $*" >> %s/log\n' "$T" > "$T/bin/logger"
printf '#!/bin/sh\necho "SETSID" >> %s/log\n' "$T" > "$T/bin/setsid"
chmod +x "$T/bin/logger" "$T/bin/setsid"
# the init's boot() and its globals, paths moved into $T (sed on a copy; the shipped file is untouched)
sed -e "s#/usr/lib/batman/#$T/usr/lib/batman/#g" -e "s#/etc/init.d/batconverge#$T/etc/init.d/batconverge#g" \
	-e "s#^APPS=.*#APPS=$T/apps#" -e "s#/etc/init.d/\$g#$T/etc/init.d/\$g#g" "$FL" > "$T/fl.sh"
pass=0; bad=0
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "ok   $1"; else bad=$((bad+1)); echo "BAD  $1: got [$2] want [$3]"; fi; }
gate(){ printf 'batman_gate(){ [ "$1" = batman-ots-firstload ] && [ %s = allow ]; }\n' "$1" > "$T/usr/lib/batman/gate.sh"; }
run(){ : > "$T/log"; PATH="$T/bin:/usr/bin:/bin" sh -c ". '$T/fl.sh'; boot" >/dev/null 2>&1; rc=$?
	echo "rc=$rc load=$(grep -c SETSID "$T/log") refusal=$(grep -c 'gate refused' "$T/log")"; }
: > "$T/etc/init.d/batconverge"
gate deny;  ck "#255 image, gate refuses" "$(run)" "rc=1 load=0 refusal=1"
gate allow; ck "#255 image, gate allows"  "$(run)" "rc=0 load=1 refusal=0"
rm -f "$T/usr/lib/batman/gate.sh"; ck "#255 image, gate.sh missing" "$(run)" "rc=1 load=0 refusal=1"
rm -f "$T/etc/init.d/batconverge"; gate deny; ck "pre-#255 image, not gated" "$(run)" "rc=0 load=1 refusal=0"
echo "firstload-gate-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
