#!/bin/bash
# scripts/dv/chip-s89-fail-255.sh — #255 chip backend trace T36 (255-chip-backend.md §3.7 row 3, state S5): on the
# white-box chip image, the one-shot "se-fail" seam (seam.Dir/se-fail, a count; tmpfs, root 0700, read only by the helper
# at its start) makes the helper's chip sequences fail: the helper stays alive, loads no identity and serves nothing (no
# socket). The seam is consumed, so the next helper start reads the chip again and serves. Restarts the helper only:
# no reboot, nothing persistent written, no chip write. Needs BATMAN_WBOX=test (else INVALID).
CH_UNIT=chip-s89-fail-255
# shellcheck source=scripts/dv/chip-255.sh
. "$(dirname "$0")/chip-255.sh"
ch_pre 1 || { ch_result; exit 1; }
SEAM=/tmp/run/batman-prov-test
mark(){ M="chip-s89-$(date +%s%N)"; q "logger -t batman-dv-chip mark $M"; }
since(){ q "logread | sed -n '/batman-dv-chip: mark $M\$/,\$p' | grep -E 'batman-provhelper\\[[0-9]+\\]: '"; }
waitfor(){ local i; for i in $(seq 1 "$1"); do sleep 5; since | grep -qE "$2" && return 0; done; return 1; }
serving && ok "helper serving before the run" || { no "helper not serving before the run"; ch_result; exit 1; }
# a run cut off mid-way (signal, timeout) must not leave the helper idle or the seam armed for the next unit that
# restarts the helper: remove the seam and restart the helper on every exit after this point (review 2026-12-17 M2)
cleanup(){ q "rm -f $SEAM/se-fail; rmdir $SEAM 2>/dev/null; /etc/init.d/batman-provhelper restart >/dev/null 2>&1" >/dev/null; }
trap 'cleanup' EXIT; trap 'exit 130' INT TERM HUP
# arm: count 999 (every sequence of this helper process fails); the dir root 0700 like the seam requires
mark
q "mkdir -p -m 0700 $SEAM && chown root:root $SEAM && chmod 0700 $SEAM && printf '999\n' > $SEAM/se-fail && /etc/init.d/batman-provhelper restart >/dev/null 2>&1"
waitfor 6 'se-fail seam: the next 999 chip sequences fail' && ok "seam armed: 'the next 999 chip sequences fail'" || no "the helper did not take the seam: $(since | tail -3 | tr '\n' '|')"
# S89 tries the chip 6 x 10 s before it gives up; wait past that, then judge
sleep 75
l=$(since)
p=$(q 'pidof batman-provhelper')
[ -n "$p" ] && ok "helper alive (pid $p) after the chip failed" || no "helper not running after the chip failed (it must stay up, idle)"
[ "$(q '[ -S /tmp/run/batman-prov/helper.sock ] && echo sock')" = sock ] && no "helper.sock exists while the chip fails — it serves" || ok "no helper.sock: serves nothing"
grep -q ': serving$' <<< "$l" && no "the helper logged 'serving' with the seam armed" || ok "no 'serving' line with the seam armed"
[ "$(q "[ -e $SEAM/se-fail ] && echo left")" = left ] && no "$SEAM/se-fail still there (the seam is one-shot)" || ok "the seam file was consumed"
say "helper lines: $(echo "$l" | sed 's/.*batman-provhelper\[[0-9]*\]: //' | tail -4 | tr '\n' '|')"
# recover: the next start reads the chip again
mark
q "/etc/init.d/batman-provhelper restart >/dev/null 2>&1"
waitfor 18 ': serving$' && serving && ok "after a restart: serving again" || no "not serving after the restart: $(since | tail -3 | tr '\n' '|')"
since | grep -qE "identity: chip [0-9a-f]+ is R's node_id \(valid\)" && ok "after a restart: the chip identity is R's node_id (valid)" || no "no chip identity line after the restart: $(since | grep identity | tail -1)"
trap - EXIT; q "rm -f $SEAM/se-fail; rmdir $SEAM 2>/dev/null"
ch_result
