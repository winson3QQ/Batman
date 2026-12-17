#!/bin/bash
# tests/343/halow-status-voice-343.sh <halow-status> — #343 (design review: Batman-P#38) what the owner is told about
# voice: halow-status's `voice` check, read from openmanetd's status file (trace IC-3, IC-6, SC-6, SC-8, ID-2, T16 part).
#
# The interface fixed here (openmanetd P4 writes it, halow-status reads it):
#   /tmp/run/openmanetd-comms/comms-status (its own directory, not #41's DB tmpfs), root, 0644, one key=value per line, rewritten (temp file + rename) every 5 s:
#     state=up|waiting|disabled|unsupported|invalid|backoff_panic
#     reason=none|no_iface|no_ipv4|listen|no_openvlm|hid|panic|config
#     since= tx_since= rx_from= rx_last= tot_trips= floor_drops= collisions= panics=     (times in uptime seconds)
# The check it gives (one check, id "voice", level OK only for state=up and nothing else to say, INFO otherwise — never
# WARN or CRIT, so the verdict line never moves):
#   up                     -> [OK] voice: up
#   waiting + reason       -> waiting (<reason>); a reason outside the list -> waiting (other)
#   disabled / unsupported / invalid -> that word;  backoff_panic -> recovering after errors
#   tx_since > 0           -> "transmitting <uptime - tx_since> s"
#   `batctl bbt -H` prints any line -> "another node shares this wired network: voice on this node is unreliable —
#                             keep one voice node per wired network"; batctl failing or printing nothing -> no hint
#   rx_from                -> "last talker: <name or IP> (may be spoofed, a hint only)"
#   order: state, then the shared-wire hint, then the last talker, joined by "; ", cut to 200 bytes from the back
#   file missing, a symlink, not owned by root, or older than 15 s while openmanetd runs -> "status unknown"
# A name for the last talker is taken from /tmp/bat-hosts only when that file is root's and the name is printable
# (SC-8); the positive name case needs a real mesh and is checked on the node (T16).
#
# Runs a copy of the product under dash (no applets, so the stubs in $T/bin win) as root: the owner checks need a
# root-owned file and a file owned by someone else. Test-only edits of the copy: the status file, /tmp/bat-hosts and
# /proc/uptime point into the test dir.
# Written before the code: on main 2eab44dd halow-status has no voice check; every case FAILS except "the verdict line
# is the same", an invariant that holds there too (it guards against the new check moving the verdict).
# Zero cases run = FAIL.
set -u
HS=$(readlink -f "${1:?usage: $0 <halow-status>}")
fin0(){ echo "FAIL $1"; echo "HS-VOICE-343 cases=0 fails=1"; exit 1; }
[ "$(id -u)" = 0 ] || fin0 "needs root (root-owned and other-owned status files)"
command -v dash >/dev/null || fin0 "dash missing"
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
mkdir -p "$T/run" "$T/bin"
SF=$T/run/comms-status
sed -e "s#/tmp/run/openmanetd-comms/comms-status#$SF#g" -e "s#/tmp/bat-hosts#$T/bat-hosts#g" -e "s#/proc/uptime#$T/uptime#g" \
	"$HS" > "$T/hs"
echo "1000.00 3000.00" > "$T/uptime"
# stubs: openmanetd running or not; batctl n (no neighbours) and bbt -H (the shared-wire probe)
cat > "$T/bin/pidof" <<EOF
#!/bin/sh
[ "\$1" = openmanetd ] && [ -f "$T/omd-up" ] && { echo 4242; exit 0; }
exit 1
EOF
cat > "$T/bin/pgrep" <<EOF
#!/bin/sh
# OMD_PGREP_MATCH: another process's command line names openmanetd (pgrep -f matches it, pidof does not)
for a in "\$@"; do case "\$a" in *openmanetd*) { [ -f "$T/omd-up" ] || [ -n "\${OMD_PGREP_MATCH:-}" ]; } && { echo 4242; exit 0; }; exit 1 ;; esac; done
exit 1
EOF
cat > "$T/bin/batctl" <<EOF
#!/bin/sh
case "\$1" in
	bbt) [ -f "$T/bbt-fail" ] && exit 1; [ -f "$T/bbt" ] && cat "$T/bbt"; exit 0 ;;
	*) exit 0 ;;
esac
EOF
chmod 755 "$T/bin/"*
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "PASS $*"; }
no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }
run(){ PATH="$T/bin:$PATH" dash "$T/hs" "$@" 2>/dev/null; }
vline(){ run | grep -E '^    \[[A-Z]+\] voice: '; }
health(){ run | sed -n 's/^HEALTH *//p'; }
st(){ rm -f "$SF"; printf '%s\n' "$@" > "$SF"; chown 0:0 "$SF"; chmod 644 "$SF"; touch "$SF"; }
base(){ st "state=$1" "reason=${2:-none}" "since=900" "tx_since=0" "rx_from=" "rx_last=0" "tot_trips=0" \
	"floor_drops=0" "collisions=0" "panics=0"; }
# want <desc> <ERE the voice line must match> [<ERE it must not match>]
want(){ local d=$1 w=$2 x=${3:-} got n; got=$(vline); n=$(printf '%s\n' "$got" | grep -c 'voice: ')
	[ "$n" = 1 ] || { no "$d: want exactly one voice line, got $n [$got]"; return; }
	grep -Eq -- "$w" <<< "$got" || { no "$d: want /$w/, got [$got]"; return; }
	if [ -n "$x" ] && grep -Eq -- "$x" <<< "$got"; then no "$d: must not match /$x/, got [$got]"; return; fi
	ok "$d"; }

rm -f "$SF" "$T/omd-up" "$T/bbt" "$T/bbt-fail"
H0=$(health)
[ -n "$H0" ] || fin0 "harness: the copy printed no HEALTH line"
touch "$T/omd-up"

base up;                       want "up, nothing else -> OK up"                      '^    \[OK\] voice: up$'
base waiting no_openvlm;       want "waiting(no_openvlm) -> INFO with the reason"    '^    \[INFO\] voice: waiting \(no_openvlm\)'
base waiting listen;           want "waiting(listen) -> INFO with the reason"        '^    \[INFO\] voice: waiting \(listen\)'
base waiting 'x$(id)';         want "a reason outside the list -> other"             'waiting \(other\)' 'id\)|\$'
base disabled;                 want "disabled -> INFO"                               '^    \[INFO\] voice: disabled'
base unsupported;              want "unsupported -> INFO"                            '^    \[INFO\] voice: unsupported'
base invalid;                  want "invalid (config refused) -> INFO"               '^    \[INFO\] voice: invalid'
base backoff_panic panic;      want "backoff_panic -> INFO recovering"               '^    \[INFO\] voice: recovering after errors'
st state=up reason=none since=900 tx_since=988 rx_from= rx_last=0
                               want "transmitting -> seconds from uptime"            'transmitting 12 s'
st state=up reason=none since=900 tx_since=0 rx_from=10.41.7.9 rx_last=990
                               want "last talker by IP, marked as a hint"            'last talker: 10\.41\.7\.9 \(may be spoofed, a hint only\)'
base up; echo "* 02:11:22:33:44:55 on -1 6.960s (0x0000)" > "$T/bbt"
                               want "bbt prints a line -> the shared-wire hint"      'another node shares this wired network: voice on this node is unreliable'
: > "$T/bbt";                  want "bbt prints nothing -> no hint"                  '^    \[OK\] voice: up$'
rm -f "$T/bbt"; touch "$T/bbt-fail"
                               want "batctl fails -> no hint (never a guess)"        '^    \[OK\] voice: up$' 'another node'
rm -f "$T/bbt-fail"
# ID-2: one combined check, order state -> hint -> last talker, at most 200 bytes
echo "* 02:11:22:33:44:55 on -1 6.960s (0x0000)" > "$T/bbt"
st state=waiting reason=no_openvlm since=900 tx_since=0 rx_from=10.41.7.9 rx_last=990
got=$(vline)
case "$got" in
	*"waiting (no_openvlm)"*"another node shares"*"last talker"*) ok "combined: state, then the hint, then the last talker" ;;
	*) no "combined order: got [$got]" ;;
esac
msg=${got#*voice: }
[ -n "$got" ] && [ "$(printf '%s' "$msg" | wc -c)" -le 200 ] && ok "combined line is at most 200 bytes ($(printf '%s' "$msg" | wc -c))" ||
	no "combined line is $(printf '%s' "$msg" | wc -c) bytes, limit 200"
rm -f "$T/bbt"
# SC-8: an untrusted bat-hosts never gives a name
mac=02:aa:bb:cc:dd:01
cat > "$T/bin/ip" <<EOF
#!/bin/sh
case "\$*" in *neigh*) echo "10.41.7.9 dev br-ahwlan lladdr $mac REACHABLE" ;; esac
exit 0
EOF
chmod 755 "$T/bin/ip"
printf '%s evil\033]0;x\n' "$mac" > "$T/bat-hosts"; chown 0:0 "$T/bat-hosts"
st state=up reason=none since=900 tx_since=0 rx_from=10.41.7.9 rx_last=990
want "a name with a control character is not used" 'last talker: 10\.41\.7\.9' $'\033'
printf '%s mallory\n' "$mac" > "$T/bat-hosts"; chown 65534 "$T/bat-hosts"
want "a bat-hosts not owned by root is not used" 'last talker: 10\.41\.7\.9' 'mallory'
rm -f "$T/bat-hosts" "$T/bin/ip"
# IC-3 / SC-6: a status file that cannot be trusted or is stale -> unknown
rm -f "$SF";                   want "file missing, openmanetd runs -> unknown"      '^    \[INFO\] voice: .*status unknown'
base up; touch -d '-30 seconds' "$SF"
                               want "older than 15 s, openmanetd runs -> unknown"   'status unknown'
base up; touch -d '+10 minutes' "$SF"
                               want "mtime in the future (clock stepped back) -> unknown" 'status unknown' 'voice: up$'
base up; mv "$SF" "$SF.real"; ln -s "$SF.real" "$SF"
                               want "a symlink is refused -> unknown"               'status unknown' 'voice: up$'
rm -f "$SF" "$SF.real"
base up; chown 65534 "$SF";    want "not owned by root -> unknown"                  'status unknown' 'voice: up$'
# openmanetd not running, though a command line names it (pgrep -f would match): no voice line at all
rm -f "$SF" "$T/omd-up"; n=$(PATH="$T/bin:$PATH" OMD_PGREP_MATCH=1 dash "$T/hs" 2>/dev/null | grep -c ' voice: ')
[ "$n" = 0 ] && ok "openmanetd not running -> no voice line" || no "openmanetd not running, yet $n voice line(s)"
touch "$T/omd-up"
# the verdict never moves: every state against the run with no voice at all
same=yes
for s in up waiting disabled unsupported invalid backoff_panic; do
	base $s no_iface; echo "* 02:11:22:33:44:55 on -1 6.960s (0x0000)" > "$T/bbt"
	h=$(health); [ "$h" = "$H0" ] || { same=no; no "verdict moved for state=$s: [$h] vs [$H0]"; }
done
rm -f "$T/bbt"
[ $same = yes ] && ok "the verdict line is the same for every voice state"
# JSON: the check is in health.checks with id "voice" (node/status.go reads it there)
base waiting hid
run json | grep -q '"level":"INFO","id":"voice","msg":"waiting (hid)' && ok "json: checks carry id voice" ||
	no "json: no {\"level\":\"INFO\",\"id\":\"voice\",\"msg\":\"waiting (hid)...} in [$(run json | head -c 300)]"
# #343 / #41 (owner 2026-12-17): the status file is not inside #41's DB tmpfs. A DB flood fills that mount until a
# reboot; a status file there could no longer be written and the owner would see "status unknown" with no cause.
# Read from the two files themselves (halow-status's VS=, batman-omd-db's MDIR=), so either side moving is caught.
OMD=$(dirname "$HS")/../../etc/init.d/batman-omd-db
[ -f "$OMD" ] || OMD=$(dirname "$0")/../../feed/batman-provision/files/etc/init.d/batman-omd-db
vs=$(sed -n 's/^VS=\([^;]*\);.*/\1/p' "$HS" | head -n 1); md=$(sed -n 's/^MDIR=//p' "$OMD" 2>/dev/null | head -n 1)
md=${md%/}; plain='^/[A-Za-z0-9/_.-]*$'
if [ -z "$vs" ] || [ -z "$md" ]; then no "harness: VS=[$vs] in $HS or MDIR=[$md] in $OMD not found"
elif ! printf '%s\n%s\n' "$vs" "$md" | grep -Eqx "$plain" || printf '%s\n%s\n' "$vs" "$md" | grep -q '\.\.' ||
	[ "$(printf '%s\n%s\n' "$vs" "$md" | grep -Ecx "$plain")" != 2 ]; then
	no "harness: VS=[$vs] or MDIR=[$md] is not a plain absolute path (quoted, a comment, a variable or ..): compare by hand"
else case "$vs" in "$md"/*) no "the status file $vs is inside #41's DB tmpfs $md" ;; *) ok "the status file $vs is outside #41's DB tmpfs $md" ;; esac; fi
echo "HS-VOICE-343 cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
