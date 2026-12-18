#!/bin/bash
# tests/sl7/autocommit-sl7-255.sh [batman-autocommit] — #255 SL-7 (docs/design/255-sl7-slots.md §4.1 "who triggers",
# §4.2 rule 3; trace rows A1-A4): on a boot that is ALREADY the committed default, batman-autocommit runs
# `sl7_committed_boot` before it exits: it waits (bounded by SL7_WAIT, 120 s in production) for this boot's settled
# verdict, then calls `batman-slot boot-tidy`, and only for `f5 too-new` / `f5 broken` also `batman-slot tryboot-other`.
# A dry run (DRY=1, the daily-validation mode) calls neither. The function is extracted from the real file and run with
# a recording batman-slot stub and a temp RUNDIR; the committed-slot branch of the real file must call it.
# Written before the code: on main 89466d1 there is no sl7_committed_boot = FAIL (negative control). Zero cases = FAIL.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
A=${1:-$R/feed/batman-provision/files/usr/bin/batman-autocommit}
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
pass=0; bad=0
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "ok   $1"; else bad=$((bad+1)); echo "FAIL $1: got [$2] want [$3]"; fi; }
fn=$(sed -n '/^sl7_committed_boot(){/,/^}/p' "$A")
if [ -z "$fn" ]; then echo "FAIL sl7_committed_boot not found in $A"; echo "autocommit-sl7-255 tests: 0 ok, 1 bad"; exit 1; fi
# A1: the committed-slot branch calls it before it exits (the only branch where it may run: a trial, an unknown state
# and a wrong-slot boot never reach it)
br=$(sed -n '/^case \$rc in/,/^esac/p' "$A" | grep -E '^[[:space:]]*1\)')
ck "A1 the committed-slot branch calls sl7_committed_boot before exit" "$(echo "$br" | grep -c 'sl7_committed_boot.*exit 0')" 1
mkdir -p "$T/bin" "$T/rd"; chmod 700 "$T/rd"
cat > "$T/bin/batman-slot" <<EOF
#!/bin/sh
echo "\$*" >> "$T/calls"; exit 0
EOF
chmod 755 "$T/bin/batman-slot"
BID=$(cat /proc/sys/kernel/random/boot_id)
# run <verdict line|-> <converged boot id|-> [DRY]: the calls batman-slot received, space-joined
run(){
	rm -f "$T/rd/verdict" "$T/rd/converged" "$T/calls"; : > "$T/calls"
	[ "$1" = - ] || printf '%s\n' "$1" > "$T/rd/verdict"
	[ "$2" = - ] || printf '%s\n' "$2" > "$T/rd/converged"
	PATH="$T/bin:$PATH" RUNDIR=$T/rd DRY=${3:-0} SL7_WAIT=3 bash -c "log(){ :; }; otalog(){ :; }; otalog_k(){ :; }; $fn
sl7_committed_boot" >/dev/null 2>&1
	tr '\n' ';' < "$T/calls"; }
ck "A2 valid: boot-tidy only"                    "$(run "v1 $BID valid" "$BID")" "boot-tidy;"
ck "A2 f1: boot-tidy only"                       "$(run "v1 $BID f1" "$BID")" "boot-tidy;"
ck "A2 factory-pending: boot-tidy only"          "$(run "v1 $BID factory-pending" "$BID")" "boot-tidy;"
# #405 tidy-lock (405-tidy-lock-design-v5.md §4.2, row T-L8): boot-tidy is the only call; it tries the other slot itself
ck "A3 f5 too-new: boot-tidy only (it tries the other slot itself, #405)" "$(run "v1 $BID f5 too-new" "$BID")" "boot-tidy;"
ck "A3 f5 broken: boot-tidy only (#405)"  "$(run "v1 $BID f5 broken" "$BID")" "boot-tidy;"
for r in unreadable missing identity-lost identity p6-broken internal not-converged; do
	ck "A3 f5 $r: boot-tidy only (no try)" "$(run "v1 $BID f5 $r" "$BID")" "boot-tidy;"
done
t0=$(date +%s); out=$(run "v1 $BID f5 too-new" -); t1=$(date +%s)
ck "A4 not settled (no converged): neither, after waiting the bound" "$out" ""
# the bound is what is checked (production 120 s): SL7_WAIT=3 here; it must come back within 30 s. The measured seconds
# are printed only: on this WSL host 2 s and 10+ s were read once each (its clock is adjusted while it runs) ❓
ck "A4 the wait is bounded (3 s here; returned in $((t1 - t0)) s by the wall clock, within 30 s)" "$([ $((t1 - t0)) -le 30 ] && echo yes)" yes
ck "A4 another boot's verdict: neither" "$(run "v1 00000000-0000-0000-0000-000000000000 f5 too-new" "$BID")" ""
ck "A4 no verdict at all: neither" "$(run - -)" ""
# the verdict arrives while it waits (S11 settles after autocommit started)
rm -f "$T/rd/verdict" "$T/rd/converged" "$T/calls"; : > "$T/calls"
( sleep 1; printf 'v1 %s f5 too-new\n' "$BID" > "$T/rd/verdict"; printf '%s\n' "$BID" > "$T/rd/converged" ) &
PATH="$T/bin:$PATH" RUNDIR=$T/rd DRY=0 SL7_WAIT=6 bash -c "log(){ :; }; otalog(){ :; }; otalog_k(){ :; }; $fn
sl7_committed_boot" >/dev/null 2>&1; wait
ck "A4 the verdict settles during the wait: acted on (boot-tidy only, #405)" "$(tr '\n' ';' < "$T/calls")" "boot-tidy;"
ck "A5 dry run (daily validation): neither, even for f5 too-new" "$(run "v1 $BID f5 too-new" "$BID" 1)" ""

# ================= #405 tidy-lock under busybox ash, the node's shell (405-tidy-lock-design-v5.md §4.2, §4.3; rows T-L6, T-L10)
# log / otalog are recording stubs here (the bash rows above use empty ones and cannot see these lines). On main a3956c42
# there is no TERM forwarding and no SL7-SKIP line: those rows FAIL (negative control).
BB=$(command -v busybox) || { echo "FAIL busybox missing (T-L6, T-L10 need the node's shell)"; bad=$((bad+1)); }
if [ -n "${BB:-}" ]; then
	mkdir -p "$T/bb"; for a in sh sleep cat head kill rm echo printf date tr; do ln -sf "$BB" "$T/bb/$a"; done
	stubs="log(){ echo \"LOG \$*\" >> $T/log; }; otalog(){ echo \"OTA \$*\" >> $T/log; }; otalog_k(){ echo \"OTA \$*\" >> $T/log; }"
	# acrun <verdict|-> <converged|-> [SL7_WAIT]: sl7_committed_boot in busybox sh, in the background; ACP = its pid
	acrun(){ rm -f "$T/rd/verdict" "$T/rd/converged" "$T/calls" "$T/log" "$T/term" "$T/started"; : > "$T/calls"; : > "$T/log"
		[ "$1" = - ] || printf '%s\n' "$1" > "$T/rd/verdict"; [ "$2" = - ] || printf '%s\n' "$2" > "$T/rd/converged"
		PATH="$T/bin:$T/bb:$PATH" RUNDIR=$T/rd DRY=0 SL7_WAIT=${3:-3} "$BB" sh -c "$stubs; $fn
sl7_committed_boot; echo rc=\$? >> $T/log" >/dev/null 2>&1 & ACP=$!; }
	waitfor(){ local i=0; while [ ! -e "$1" ] && [ $i -lt "${2:-50}" ]; do sleep 0.1; i=$((i+1)); done; [ -e "$1" ]; }
	# T-L10: the verdict never settles -> one trace line, no batman-slot call
	acrun - - 3; wait $ACP
	ck "T-L10 no settled verdict after SL7_WAIT: trace AC SL7-SKIP why=no-verdict waited=3" "$(grep -c '^OTA AC SL7-SKIP why=no-verdict waited=3' "$T/log")" 1
	ck "T-L10 no settled verdict: batman-slot not called" "$(tr '\n' ';' < "$T/calls")" ""
	# T-L6: a batman-slot that is still waiting (the lock) when autocommit is stopped gets the TERM
	{ echo '#!/bin/sh'
	  echo "echo \"\$*\" >> '$T/calls'; trap 'echo TERM > \"$T/term\"; exit 143' TERM; : > '$T/started'"
	  echo "[ -f '$T/rc14' ] && exit 14"
	  echo "[ -f '$T/slow' ] && { sleep 20 & wait; }; exit 0"; } > "$T/bin/batman-slot"
	chmod 755 "$T/bin/batman-slot"
	touch "$T/slow"; acrun "v1 $BID valid" "$BID"; waitfor "$T/started" 50; kill -TERM $ACP 2>/dev/null; wait $ACP; ACRC=$?; rm -f "$T/slow"
	waitfor "$T/term" 20
	ck "T-L6 autocommit stopped while boot-tidy waits: the TERM reaches batman-slot" "$(cat "$T/term" 2>/dev/null)" TERM
	ck "T-L6 autocommit exits 143 after its child is reaped" "$ACRC" 143
	ck "T-L6 no batman-slot left running" "$(pgrep -f "$T/bin/batman-slot" | wc -l)" 0
	pkill -f "$T/bin/batman-slot" 2>/dev/null
	touch "$T/rc14"; acrun "v1 $BID valid" "$BID"; wait $ACP; rm -f "$T/rc14"
	ck "T-L6 the logged rc is batman-slot's (14), taken from the second wait" "$(grep -c 'sl7: batman-slot boot-tidy rc 14' "$T/log")" 1
	ck "T-L6 a plain run returns 0 and calls boot-tidy once" "$(grep -c '^rc=0' "$T/log"):$(tr '\n' ';' < "$T/calls")" "1:boot-tidy;"
fi
echo "autocommit-sl7-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
