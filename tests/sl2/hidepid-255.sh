#!/bin/bash
# tests/sl2/hidepid-255.sh — batconverge (S11, before network S20) remounts /proc so that a process sees only its own
# user's processes (SL-2 design §9; trace §8 "M"): netifd hands a radio's settings to its handler on the command line,
# and a non-root process must not read another user's argv. root (netifd, the handlers, the helper) is not affected;
# the jailed non-root services (hostapd, wpa_supplicant, dnsmasq, ntpd, provd) have no /proc in their jail. boot()
# is taken from the real init and run with mount / the helper stubbed: the remount comes first and carries
# hidepid; a failed remount is logged and the boot goes on (converge still runs). The kernel behaviour itself is a
# node check (build 44: a non-root uid reads /proc/1/cmdline). Nothing checked = FAIL.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
I=${BATCONVERGE:-$R/feed/batman-provision/files/etc/init.d/batconverge}
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
fn=$(sed -n '/^boot()/,/^}/p' "$I")
[ -n "$fn" ] || { echo "FAIL boot() not found in $I"; exit 1; }
mkdir -p "$T/bin"
pass=0; bad=0
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "ok   $1"; else bad=$((bad+1)); echo "BAD  $1: got [$2] want [$3]"; fi; }
run(){ # <mount rc>
	: > "$T/calls"
	printf '#!/bin/sh\necho "mount $*" >> %s/calls\nexit %s\n' "$T" "$1" > "$T/bin/mount"
	printf '#!/bin/sh\necho "logger $*" >> %s/calls\n' "$T" > "$T/bin/logger"
	chmod +x "$T/bin/mount" "$T/bin/logger"
	fn2=$(printf '%s\n' "$fn" | sed "s#/usr/bin/batman-provhelper --converge#echo converge >> $T/calls#")
	PATH="$T/bin:/usr/bin:/bin" sh -c "$fn2
boot"
}
run 0
ck "first call remounts /proc with hidepid" "$(head -1 "$T/calls" | grep -c -E '^mount .*remount.*hidepid=(invisible|2).* /proc$')" 1
ck "converge runs after it" "$(sed -n 2p "$T/calls")" converge
run 1
ck "a failed remount is logged" "$(grep -c '^logger' "$T/calls")" 1
ck "and converge still runs" "$(grep -c '^converge$' "$T/calls")" 1
echo "hidepid-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
