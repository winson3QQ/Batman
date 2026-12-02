#!/bin/bash
# tests/sl2/wireless-gate-255.sh — `batman_wireless_gate` in /usr/lib/batman/gate.sh (docs/design/255-state-layout.md
# §6.1; trace §8 N40). The rom netifd-wireless.sh setup dispatch asks it before a radio comes up (teardown never asks).
# rc 0 = this radio may come up now. Allowed only when: no batconverge in /rom nor /etc (a v1.6 image: not gated), or
# RUNDIR/wireless-verified is one line "<this boot_id> <sha256>", /tmp/.uci/wireless is absent or 0 bytes, and
# /etc/config/wireless (a regular file) hashes to that sha256. It never reads `converged` or `verdict`.
# A copy of gate.sh with its fixed paths pointed into a temp tree (production takes no path from the environment,
# #280). Written before the code (SL-2 re-freeze 2026-12-01). Nothing checked = FAIL.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
G=${GATE:-$R/feed/batman-provision/files/usr/lib/batman/gate.sh}
RD=$R/feed/batman-provision/files/usr/lib/batman/rundir.sh
[ -f "$G" ] || { echo "FAIL no $G"; exit 1; }
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/lib" "$T/run" "$T/rom/etc/init.d" "$T/etc/init.d" "$T/etc/config" "$T/tmp/.uci" "$T/bin"; chmod 0755 "$T/run"
BID=0b2c3d4e-1111-2222-3333-444455556666
echo "$BID" > "$T/boot_id"
sed "s#^RUNDIR=.*#RUNDIR=$T/run/batman#" "$RD" > "$T/lib/rundir.sh"
sed -e "s#/usr/lib/batman/rundir.sh#$T/lib/rundir.sh#g" -e "s#/proc/sys/kernel/random/boot_id#$T/boot_id#g" \
	-e "s#/rom/etc/batman-build#$T/rom/etc/batman-build#g" \
	-e "s#/rom/etc/init.d/batconverge#$T/rom/etc/init.d/batconverge#g" \
	-e "s# /etc/init.d/batconverge# $T/etc/init.d/batconverge#g" \
	-e "s# /etc/config/wireless# $T/etc/config/wireless#g" \
	-e "s#/tmp/.uci/wireless#$T/tmp/.uci/wireless#g" "$G" > "$T/lib/gate.sh"
# the second sed of /etc/init.d/batconverge must not have rewritten the /rom one twice
if ! grep -q "$T/rom/etc/init.d/batconverge" "$T/lib/gate.sh" || grep -q "$T/rom$T" "$T/lib/gate.sh"; then
	echo "FAIL gate.sh has no /rom/etc/init.d/batconverge check (or the path rewrite broke)"; exit 1
fi
printf '#!/bin/sh\necho "LOG $*" >> %s/log\n' "$T" > "$T/bin/logger"; chmod +x "$T/bin/logger"
pass=0; bad=0
gate(){ PATH="$T/bin:/usr/bin:/bin" sh -c ". '$T/lib/gate.sh'; batman_wireless_gate radio1" >/dev/null 2>&1 && echo allow || echo deny; }
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); else bad=$((bad+1)); echo "BAD  $1: got $2 want $3"; fi; }
WL="config wifi-device 'radio1'
	option type 'morse'
"
sha(){ sha256sum "$1" | cut -d' ' -f1; }
state(){ # <rom|etc|none> <verified line or ->
	rm -rf "$T/run/batman" "$T/tmp/.uci/wireless" "$T/rom/etc/init.d/batconverge" "$T/etc/init.d/batconverge" "$T/etc/config/wireless"
	mkdir -m 700 "$T/run/batman"
	printf '%s' "$WL" > "$T/etc/config/wireless"
	case "$1" in rom) touch "$T/rom/etc/init.d/batconverge" ;; etc) touch "$T/etc/init.d/batconverge" ;; esac
	[ "$2" = - ] || printf '%b' "$2" > "$T/run/batman/wireless-verified"
}
OK="$BID $(printf '%s' "$WL" | sha256sum | cut -d' ' -f1)\\n"

state none -;                  ck "no batconverge anywhere (v1.6): not gated" "$(gate)" allow
state rom "$OK";               ck "verified, hash equal, no delta" "$(gate)" allow
state etc -;                   ck "batconverge only in /etc: gated (A r9 MINOR-10)" "$(gate)" deny
state rom -;                   ck "no wireless-verified" "$(gate)" deny
state rom "other-boot $(sha "$T/etc/config/wireless")\\n"
                               ck "verified other boot" "$(gate)" deny
state rom "$BID 0000\\n";       ck "hash differs" "$(gate)" deny
state rom "$OK"; printf 'x' >> "$T/etc/config/wireless"
                               ck "wireless changed after verify" "$(gate)" deny
state rom "$BID $(printf '%s' "$WL" | sha256sum | cut -d' ' -f1)"
                               ck "verified torn (no newline)" "$(gate)" deny
state rom "$BID $(printf '%s' "$WL" | sha256sum | cut -d' ' -f1) extra\\n"
                               ck "verified extra field" "$(gate)" deny
state rom "$OK$OK";            ck "verified two lines" "$(gate)" deny
state rom "$OK"; : > "$T/tmp/.uci/wireless"
                               ck "0-byte delta (uci commit leaves it)" "$(gate)" allow
state rom "$OK"; echo "wireless.radio1.channel='40'" > "$T/tmp/.uci/wireless"
                               ck "staged delta > 0 bytes" "$(gate)" deny
state rom "$OK"; ln -s /dev/null "$T/tmp/.uci/wireless"
                               ck "delta is a symlink" "$(gate)" deny
state rom "$OK"; mv "$T/run/batman/wireless-verified" "$T/vf"; ln -s "$T/vf" "$T/run/batman/wireless-verified"
                               ck "verified symlink" "$(gate)" deny
state rom "$OK"; mv "$T/etc/config/wireless" "$T/wl"; ln -s "$T/wl" "$T/etc/config/wireless"
                               ck "wireless file symlink" "$(gate)" deny
state rom "$OK"; chmod 0755 "$T/run/batman"
                               ck "RUNDIR not 0700" "$(gate)" deny
state rom "$OK"; rm -f "$T/boot_id"
                               ck "boot_id unreadable" "$(gate)" deny; echo "$BID" > "$T/boot_id"
# it never reads converged / verdict: a missing converged (stage 2 changing the verdict) does not refuse the radio
state rom "$OK"; rm -f "$T/run/batman/converged" "$T/run/batman/verdict"
                               ck "no converged / verdict (stage-2 window, r7 A m6)" "$(gate)" allow
# a refusal is logged
state rom -; : > "$T/log"; gate >/dev/null
if grep -q "radio1" "$T/log"; then pass=$((pass+1)); else bad=$((bad+1)); echo "BAD  refusal not logged"; fi

[ $((pass + bad)) -gt 0 ] || { echo "FAIL nothing checked"; exit 1; }
echo "wireless-gate-255: pass=$pass bad=$bad"
[ "$bad" = 0 ]
