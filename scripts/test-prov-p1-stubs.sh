#!/bin/bash
# scripts/test-prov-p1-stubs.sh — #254 product stubs (no hardware): each takes the product file from THIS checkout,
# so a product change that breaks one fails here, not on a node. daily-validation runs it through self_test, which
# under Git Bash delegates to the WSL distro: the claim-lock stubs run the product under busybox ash (the node's
# shell), and Git Bash has no busybox (and no `readlink -f` of a //wsl.localhost path) — found 2026-10-27, when the
# shipped-artifact run reached these stubs for the first time and all of them failed on the HOST, not the product.
# Every failing stub prints its own FAIL lines and one "FAIL prov-p1-stubs: <stub>: <last line>"; a stub that prints
# no summary line is a FAIL too. Loop-device tests only as root with losetup (CI's prov-p1 job runs them as root).
set -u
REPO=$(cd "$(dirname "$0")/.." && pwd); cd "$REPO" || exit 2
F=feed/batman-provision/files; T=tests/prov-p1; r=0; n=0
# stub <want ERE in the last line> <test> <args...>
stub(){ local want=$1 t=$2 o; shift 2; n=$((n + 1))
	o=$(bash "$T/$t.sh" "$@" 2>&1)
	if printf '%s\n' "$o" | tail -1 | grep -qE "$want"; then echo "ok   $t: $(printf '%s\n' "$o" | tail -1)"
	else printf '%s\n' "$o" | grep '^FAIL'; echo "FAIL prov-p1-stubs: $t: $(printf '%s\n' "$o" | tail -1 | cut -c1-160)"; r=1; fi; }
# the harness lands before the product (#290): a pre-P1 product fails every stub (that IS the negative control).
# One explicit FAIL line -> KNOWN (#254, P-U9) in the report.
[ -f "$F/usr/libexec/batman-addr-defer" ] || { echo "FAIL prov-p1-stubs: product in this checkout is pre-P1 (no usr/libexec/batman-addr-defer) — KNOWN until feat/254-p1 lands (#254)"; exit 1; }
stub 'fails=0$' addr-defer "$F/usr/libexec/batman-addr-defer"
stub 'fails=0$' autocommit-prov-case "$F/usr/bin/batman-autocommit"
# (99zz-mesh-expect: the test and its product file 99zz-batman-prov-state went with #255 SL-3, 17bf5389 — R is the
# state; the helper writes prov-state, cmd/batman-provhelper provstate tests)
stub 'fails=0$' batman-slot-addr-defer "$F/usr/sbin/batman-slot"
# #254 claim-lock fix (docs/design/254-claim-lock-fix.md §11.2)
# #255 (255-state-layout.md §6.1): the init batman-prov-lock was replaced by batconverge (07d0551f); prov-lock.sh, the
# library, is still shipped. So: the library's stubs and the lints always, the init's stub only where the init exists.
# A product with neither the library nor batconverge predates the claim-lock fix.
if [ -f "$F/usr/lib/batman/prov-lock.sh" ]; then
	command -v busybox >/dev/null || { echo "FAIL prov-p1-stubs: no busybox on this host — the claim-lock stubs run the product under busybox ash"; r=1; }
	stub ' 0 failed$' prov-apply-lock "$F/usr/lib/batman/prov-lock.sh"
	stub 'fails=0$' prov-root-hash "$F/usr/lib/batman/prov-lock.sh"
	if [ -f "$F/etc/init.d/batman-prov-lock" ]; then stub ' 0 failed$' prov-lock-init "$F/etc/init.d/batman-prov-lock" "$F/usr/lib/batman/prov-lock.sh"
	elif [ ! -f "$F/etc/init.d/batconverge" ]; then echo "FAIL prov-p1-stubs: neither etc/init.d/batman-prov-lock nor etc/init.d/batconverge: nothing locks the node at boot"; r=1; fi
	stub 'fails=0$' claim-lock-lints .
else echo "FAIL prov-p1-stubs: product in this checkout predates the claim-lock fix (no usr/lib/batman/prov-lock.sh) — KNOWN until fix/254-claim-lock lands (#254)"; r=1; fi
stub 'fails=0$' prov-base-names scripts/node/prov-base-254.sh   # no root needed (review A-m10)
# #320: every `< file 2>/dev/null` read in feed/*/files is braced (busybox prints "can't open" before 2> applies); harness-first,
# so on a pre-#320 product this prints 3 FAIL lines (2 from the test: lint count + first hit, A3 stderr; plus the stub
# summary) — KNOWN #320 until fix/320-cfgsave-stderr lands; the full hit list is in CI's direct run
stub 'fails=0$' cfgsave-stderr-quiet .
# #254 wireless transactions (docs/design/254-wireless-txn.md §6, §7, §11): the harness lands first (#290), so a product
# without --forget-mesh fails with one KNOWN line (that IS the negative control)
if grep -q -- '--forget-mesh' "$F/usr/bin/halow-setkey"; then
	stub 'fails=0$' setkey-forget-lock "$F/usr/bin/halow-setkey" "$F/usr/lib/batman/rundir.sh"
	stub 'fails=0$' chanfix-lock "$F/etc/uci-defaults/99-batman-chanfix" "$F/usr/lib/batman/rundir.sh"
	stub 'fails=0$' halow-status-txn "$F/usr/bin/halow-status"
	# (slot-p5gate-txn went with #255 SL-3, 17bf5389: batman-slot's p5 gate is the helper's ota-gate now)
	# v8 (§15.1 / §15.6): --check-only, the operator refusal while .txn exists, the hand-disabled forget
	if grep -q -- '--check-only' "$F/usr/bin/halow-setkey"; then stub 'fails=0$' setkey-checkonly-txn "$F/usr/bin/halow-setkey" "$F/usr/lib/batman/rundir.sh"
	else echo "FAIL prov-p1-stubs: halow-setkey in this checkout predates wireless-txn v8 (no --check-only) — KNOWN until feat/254-p1b-seams lands (#254)"; r=1; fi
else echo "FAIL prov-p1-stubs: product in this checkout predates the wireless transactions (no halow-setkey --forget-mesh) — KNOWN until feat/254-p1b-seams lands (#254)"; r=1; fi
# #254 P3 (docs/design/254-p3-impl.md §3.3 / §3.4; tests/prov-p3, harness-first #290): a product before P3's settings / status
# fails with one KNOWN line per missing piece (that IS the negative control)
P3T=tests/prov-p3
if [ ! -d "$P3T" ]; then echo "FAIL prov-p1-stubs: no $P3T in this checkout — the harness lost the P3 stub tests"; r=1
else
	if grep -q '^verdict_code()' "$F/usr/bin/joinwatch"; then T=$P3T stub ' 0 failed \(' joinwatch-code "$F/usr/bin/joinwatch"
	else echo "FAIL prov-p1-stubs: joinwatch in this checkout predates P3 status (no verdict_code) — KNOWN until feat/254-p3 lands (#254)"; r=1; fi
	# (setkey-settings went with #255 SL-3, 17bf5389: settings/set commits to R and the helper applies it —
	# node/sl3_s4_test.go TestS4SettingsSet, cmd/batman-provhelper radiostep_test.go)
fi
if [ "$(id -u)" = 0 ] && command -v losetup >/dev/null 2>&1; then
	if [ -d "$P3T" ] && grep -q '^wireless\.default_radio0\.ssid$' "$F/usr/bin/batman-config-save"; then PROV_SRC=$REPO/$F T=$P3T stub 'FAIL=0$' cfgsave-ssid "$F/usr/bin/batman-config-save"
	else echo "FAIL prov-p1-stubs: batman-config-save in this checkout does not persist the AP ssid (P3 §3.3) or $P3T is missing — KNOWN until feat/254-p3 lands (#254)"; r=1; fi
	if grep -q -- '--save \[--promote-lkg\] \[--txn' "$F/usr/bin/batman-config-save"; then PROV_SRC=$REPO/$F stub 'FAIL=0$' cfgsave-txn-save "$F/usr/bin/batman-config-save"
	else echo "FAIL prov-p1-stubs: batman-config-save in this checkout has no --save --txn — KNOWN until feat/254-p1b-seams lands (#254)"; r=1; fi
	for t in cfgsave-identity-freeze cfgsave-frozen-nomount cfgsave-provget-rc10; do PROV_SRC=$REPO/$F stub 'FAIL=0|PASS$' $t "$F/usr/bin/batman-config-save"; done
	# docs/design/cfgsave-stage-enospc.md: a full / read-only / failing p5 is never reported "saved" (loop + device-mapper;
	# CFGSAVE_REQUIRE_DM=1: a host without dm / dm-flakey FAILs instead of skipping the I/O-error cases)
	CFGSAVE_REQUIRE_DM=1 PROV_SRC=$REPO/$F stub 'PASS=[1-9][0-9]* FAIL=0$' cfgsave-stage-enospc "$F/usr/bin/batman-config-save"
	stub 'fails=0$' prov-base-statecmp scripts/node/prov-base-254.sh
	stub 'fails=0$' prov-base-mask scripts/node/prov-base-254.sh
	stub 'fails=0$' prov-base-stateset scripts/node/prov-base-254.sh
	stub 'fails=0$' batman-slot-stage-root "$F/usr/sbin/batman-slot" "$F/usr/lib/batman/prov-lock.sh"
else echo "note: loop-device tests (config-save incl. stage-enospc, prov-base compare, stage-root, P3 cfgsave-ssid) skipped here — need root + losetup (CI prov-p1 / ab-card run them)"; fi
echo "PROV-P1-STUBS stubs=$n fails=$([ $r = 0 ] && echo 0 || echo some)"; [ "$n" -gt 0 ] && [ $r = 0 ]
