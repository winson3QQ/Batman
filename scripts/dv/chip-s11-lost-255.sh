#!/bin/bash
# scripts/dv/chip-s11-lost-255.sh — #255 chip backend trace T10 (255-chip-backend.md §3.7 row 4, state S4): on the
# white-box chip image a one-shot file /etc/batman-prov-test/se-fail-s11 (overlay: it survives the reboot; root 0700
# dir, regular file, consumed before it acts) makes that boot's S11 answer "chip not readable":
#   B1  the boot with the file: verdict f5 identity-lost, the file gone
#   B2  joinwatch takes its one automatic reboot after t_short (identity-lost: reboot_helps; AUTOREBOOT in join.log)
#   B3  the next boot: verdict valid, the helper serving
# The white-box image must be the COMMITTED slot (an operator `batman-slot commit` on a bench node: batman-autocommit
# never commits a BATMAN_WBOX image): a reboot from a trial lands on the committed slot, and `batman-slot tryboot-other`
# is refused on a valid verdict (only f5 too-new / broken try the other slot; seen on 6c89 2026-12-17), so a trial cannot
# be booted twice. joinwatch's reboot goes to the committed slot. Reboots the node twice. Needs BATMAN_WBOX=test on the
# committed running image (else INVALID).
CH_UNIT=chip-s11-lost-255
# shellcheck source=scripts/dv/chip-255.sh
. "$(dirname "$0")/chip-255.sh"
ch_pre 1 || { ch_result; exit 1; }
[ "$(verdict)" = valid ] || { inv "verdict before the run is [$(verdict)], not valid"; ch_result; exit 1; }
trial=$(q 'batman-slot is-trial >/dev/null 2>&1; echo $?'); slot=$(q 'batman-slot active')
say "white-box image on slot $slot (is-trial rc=$trial: 0 = a trial)"
[ "$trial" = 1 ] || { inv "the white-box image on slot $slot is a trial, not committed: a reboot leaves it and tryboot-other is refused on a valid verdict"; ch_result; exit 1; }
# nextboot <old boot id> <max s>: the first boot id that differs and answers ssh with uptime >= 20 s
nextboot(){ local t=0 b u; while [ "$t" -lt "$2" ]; do sleep 10; t=$((t + 10))
	b=$(bootid); u=$(q 'cut -d. -f1 /proc/uptime'); [ -n "$b" ] && [ "$b" != "$1" ] && [ "${u:-0}" -ge 20 ] && { echo "$b"; return 0; }; done; return 1; }
q "mkdir -p -m 0700 /etc/batman-prov-test && chown root:root /etc/batman-prov-test && chmod 0700 /etc/batman-prov-test && : > /etc/batman-prov-test/se-fail-s11 && sync"
[ "$(q '[ -f /etc/batman-prov-test/se-fail-s11 ] && echo there')" = there ] || { no "could not place the seam file"; ch_result; exit 1; }
b0=$(bootid)
q '(sleep 2; reboot) >/dev/null 2>&1 &'
b1=$(nextboot "$b0" 300) || { no "no new boot within 300 s of the reboot"; ch_result; exit 1; }
w=$(stamp BATMAN_WBOX); v=$(verdict); s=$(q 'batman-slot active')
say "B1 boot $b1: slot $s wbox=[$w] verdict=[$v]"
[ "$w" = test ] || { inv "boot $b1 is not the white-box image (slot $s): the seam was not exercised"; ch_result; exit 1; }
[ "$v" = "f5 identity-lost" ] && ok "B1 the boot with the seam file: verdict f5 identity-lost" || no "B1 verdict [$v] (want f5 identity-lost)"
[ "$(q '[ -e /etc/batman-prov-test/se-fail-s11 ] && echo left')" = left ] && no "B1 the seam file is still there (one-shot)" || ok "B1 the seam file was consumed"
b2=$(nextboot "$b1" 420) || { no "B2 joinwatch did not reboot within 420 s of boot $b1"; ch_result; exit 1; }
j=$(q "grep ' boot=$b1 ' /opt/batdata/log/join.log | grep -E ' (AUTO|NO)REBOOT ' | tail -1")
say "B2 join.log: $j"
case "$j" in *AUTOREBOOT*) up=$(sed -n 's/.* up=\([0-9]*\)s .*/\1/p' <<< "$j"); ok "B2 joinwatch AUTOREBOOT at up=${up}s (t_short; f5 identity-lost is one bounded reboot)" ;;
	*) no "B2 no AUTOREBOOT line for boot $b1 in join.log: [$j]" ;; esac
v=$(verdict); say "B3 boot $b2: slot $(q 'batman-slot active') $(stamp BATMAN_VERSION) verdict=[$v]"
[ "$v" = valid ] && ok "B3 the next boot: verdict valid" || no "B3 verdict [$v] (want valid)"
t=0; while [ "$t" -lt 60 ] && ! serving; do sleep 5; t=$((t + 5)); done
serving && ok "B3 helper serving" || no "B3 helper not serving"
ch_result
