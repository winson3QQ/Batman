# shellcheck shell=bash disable=SC2034  # a library: its globals are read by the unit scripts
# scripts/dv/chip-255.sh — host side of the #255 chip-node DV units (255-chip-backend.md §3.7, trace T36 / T37):
# chip-i2c-perms-255, chip-s89-fail-255. From Git Bash (key auth, LAN). The caller sets CH_UNIT and
# NODE and sources this file. Every judgement line is "PASS …" / "FAIL …" / "INVALID …"; ch_result prints the verdict
# "UNIT <CH_UNIT> PASS|FAIL|INVALID". A unit that finds nothing to judge is INVALID, never PASS.
set -u
CH_UNIT=${CH_UNIT:?CH_UNIT = the unit name}
NODE=${NODE:?NODE = the chip node under test}
SSHO="-o BatchMode=yes -o ConnectTimeout=8 -o ServerAliveInterval=5 -o ServerAliveCountMax=3 -o LogLevel=ERROR -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null"
fails=0; invalid=0; cases=0
say(){ echo "[$(date +%H:%M:%S) $CH_UNIT] $*"; }
ok(){ cases=$((cases + 1)); echo "PASS $CH_UNIT: $*"; }
no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $CH_UNIT: $*"; }
inv(){ invalid=$((invalid + 1)); echo "INVALID $CH_UNIT: $*"; }
# q: one try; qr: retried while the node is unreachable (a reboot in progress)
q(){ timeout "${QT:-120}" ssh $SSHO "root@$NODE" "$@" 2>/dev/null | tr -d '\r'; }
qr(){ local o rc i; for i in 1 2 3 4 5 6; do o=$(timeout 90 ssh $SSHO "root@$NODE" "$@" 2>/dev/null); rc=$?
	case $rc in 255|124) sleep 10 ;; *) printf '%s' "$o" | tr -d '\r'; [ -n "$o" ] && echo; return $rc ;; esac; done; return 255; }
stamp(){ q "sed -n 's/^$1=//p' /rom/etc/batman-build"; }
bootid(){ q 'cut -c1-8 /proc/sys/kernel/random/boot_id'; }
# the run dir as the node defines it (rundir.sh), a regular file: the same read as slot-floor-255 / key-guard-13
verdict(){ q '. /usr/lib/batman/rundir.sh; v=$RUNDIR/verdict; [ -f "$v" ] && [ ! -L "$v" ] && head -n 1 "$v" | cut -d" " -f3-'; }
serving(){ [ "$(q '[ -S /tmp/run/batman-prov/helper.sock ] && pidof batman-provhelper >/dev/null && echo up')" = up ]; }
# ch_pre <need-wbox 0|1>: the node answers, carries a chip image (and the white-box test variant when asked)
ch_pre(){
	local v b w
	v=$(stamp BATMAN_VERSION); [ -n "$v" ] || { inv "$NODE unreachable (no BATMAN_VERSION)"; return 1; }
	b=$(stamp BATMAN_PROV_BACKEND); w=$(stamp BATMAN_WBOX)
	say "node $NODE: $v backend=[$b] wbox=[$w] verdict=[$(verdict)]"
	[ "$b" = se ] || { inv "not a chip image (BATMAN_PROV_BACKEND=[$b]): nothing to judge"; return 1; }
	[ "$1" = 0 ] || [ "$w" = test ] || { inv "needs the white-box chip image (BATMAN_WBOX=test; this is [$w])"; return 1; }
	return 0
}
ch_result(){ say "RESULT cases=$cases fails=$fails invalid=$invalid"
	[ "$fails" = 0 ] && [ "$invalid" = 0 ] && [ "$cases" -gt 0 ] && { echo "UNIT $CH_UNIT PASS"; return 0; }
	[ "$fails" = 0 ] && { echo "UNIT $CH_UNIT INVALID"; return 2; }; echo "UNIT $CH_UNIT FAIL"; return 1; }
