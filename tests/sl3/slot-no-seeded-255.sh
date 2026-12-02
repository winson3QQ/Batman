#!/bin/bash
# tests/sl3/slot-no-seeded-255.sh [batman-slot] — #255 SL-3 S7 N75 (pr3-plan "S7 inventory" W7): batman-slot's
# node_checks must not refuse an OTA because p5 has no v1.6 `.seeded` marker. A #255 card's p5 holds only R (/v2): the
# #202 interlock (rc 16 "p5 not seeded") and the v1 freshness gate (rc 12) refused every OTA on a new card; ota-gate
# (SL-3 §10, tests/sl3/ota-gate-255.sh) is the gate now. The real node_checks runs up to the slot selection with the
# other checks stubbed (trial, firmware, ota_gate) and a p5 that is a real block-device node (mknod: root) whose
# "mount" shows /v2/HEAD and no .seeded. Root only (mknod). Zero cases = FAIL.
# Negative control: 0469e4f's batman-slot dies rc 16 here.
set -u
BS=$(readlink -f "${1:-feed/batman-provision/files/usr/sbin/batman-slot}")
[ -f "$BS" ] || { echo "FAIL missing $BS"; exit 1; }
[ "$(id -u)" = 0 ] || { echo "FAIL root only (mknod for the p5 node)"; exit 1; }
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT; fails=0; cases=0
ok(){ echo "ok   $*"; }; no(){ echo "FAIL $*"; fails=$((fails+1)); }
# node_checks up to (not including) the slot selection
nc=$(awk '/^node_checks\(\) \{/,/^\}/' "$BS" | sed '/^[[:space:]]*A=\$(active_slot); T=\$(other_slot "\$A")/,$d')
[ -n "$nc" ] && echo "$nc" | grep -q '^node_checks() {' || { echo "FAIL node_checks not found in $BS"; exit 1; }
printf '%s\n\techo REACHED-SLOT-SELECTION >> "$LOG"\n}\n' "$nc" > "$T/nc.sh"
mkdir -p "$T/dev" "$T/bin" "$T/run" "$T/p5view/v2"
mknod "$T/dev/mmcblk0p5" b 7 250 || { echo "FAIL mknod"; exit 1; }
echo "batman-r 1" > "$T/p5view/v2/HEAD"   # R only: no .seeded, no prov.meta
# the p5 "mount": the mount point gets R's view (no .seeded); everything else in node_checks is stubbed
cat > "$T/bin/mount" <<EOF
#!/bin/sh
for a; do d=\$a; done
cp -r "$T/p5view/." "\$d/" 2>/dev/null; exit 0
EOF
printf '#!/bin/sh\nexit 0\n' > "$T/bin/umount"; chmod +x "$T/bin/mount" "$T/bin/umount"
cat > "$T/stubs.sh" <<'STUBS'
die_c(){ echo "DIE $1 $2" >> "$LOG"; exit "$1"; }
die(){ echo "DIE 1 $*" >> "$LOG"; exit 1; }
warn(){ echo "WARN $*" >> "$LOG"; }
st(){ :; }
allowed(){ return 1; }
is_trial(){ return 1; }
assert_fw_sane(){ :; }
ota_gate(){ echo OTA-GATE >> "$LOG"; }
part_fstype(){ echo ext4; }
hexdump(){ echo 00000000; }
STUBS
env -i PATH="$T/bin:/usr/bin:/bin" LOG="$T/log" G_T="$T" \
	bash -c 'RUNDIR=$G_T/run; DISK=$G_T/dev/mmcblk0; . "$G_T/stubs.sh"; . "$G_T/nc.sh"; node_checks' </dev/null >/dev/null 2>&1
rc=$?
cases=$((cases+1)); grep -q '^OTA-GATE$' "$T/log" 2>/dev/null && ok "node_checks asks ota-gate" || no "node_checks did not reach ota_gate — log [$(tr '\n' ' ' < "$T/log" 2>/dev/null)]"
cases=$((cases+1)); if [ "$rc" = 0 ] && grep -q '^REACHED-SLOT-SELECTION$' "$T/log"; then ok "a p5 with R and no .seeded: no refusal (rc 0), the slot selection is reached"
else no "a p5 with R and no .seeded: rc $rc — log [$(tr '\n' ' ' < "$T/log" 2>/dev/null)]"; fi
cases=$((cases+1)); ! grep -q '^DIE 1[26] ' "$T/log" 2>/dev/null && ok "no rc 16 (not seeded) / rc 12 (p5 stale)" || no "refused: $(grep '^DIE' "$T/log")"
echo "SLOT-NO-SEEDED-255 cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
