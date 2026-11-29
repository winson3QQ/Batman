#!/bin/sh
# scripts/node/prov-lease-254.sh — #254 prov lease + deadman on the node (docs/design/254-h23-harness.md §3, §4.3).
# The BLE lease machinery of ble-lib-254.sh on its own lease file, $BT/lease-prov "<run> <boot> <expiry uptime>": a BLE
# run and a prov run exclude each other (each acquire FAILs while the other's lease is live) and share the one deadman
# record ($ST/dm). Staged by scripts/dv/prov-254.sh with ble-lib-254.sh and prov-wbox-254.sh in
# /tmp/run/batman-dv/bt/<run>/ (root 0700) after every boot; run as  RUN_ID=<run> sh <that dir>/prov-lease-254.sh <cmd>
#   stage-check             the staged files are root regular files with one link; prints their sha256
#   acquire <secs>          lease + deadman (<secs> + 5)
#   renew <secs>            extend the lease and re-arm the deadman, under the same lock
#   release                 cancel the deadman, drop the lease and this run's dir
#   restoring set|clear     tmpfs marker $BT/restoring.<run>: the deadman stops after its cleanup (pr_restore owns the
#                           services and the reboot)
#   normalising set|clear   p6 marker dv-prov-normalising "<run> <boot>" (pr_normalise; preflight P9 FAILs on it)
#   state                   lease, deadman, markers
#   undo-add <action> [args] register an undo action for this run (254-h4 §5.7; prov-undo-lib-254.sh picks tmpfs / p6)
#   undo                    host-mode undo executor for this run, under the lease lock (the host renews first)
#   undo-done <id>          the unit did that line's inverse inline and checked it (254-v16-ud §4.3); unknown id = FAIL
#   ssid-hex                read-only: the S0 AP ssid as "HEX=<hex>|- RT=ok|bad" (encoded on the node, round trip)
#   ssid-set <hex|->        the unit's INLINE inverse of its ssid change: the journal's own ssid-restore action, run now
#                           (validated as at undo-add); "SSID-SET ok|FAIL"
#   undo-pending            read-only: every run's actions not done yet
#   undo-replay             host mode for every OTHER run with something left (the next run's preflight, own lease)
# The deadman (dm-fire, after <secs> + 5 without a renew): the undo executor (254-h4 §5.7: segment 1 = faults,
# killpoint dir, unbind-all, helper / provd back to release, kill-pg; segment 2 = the run's journal unless restoring),
# drop a harness helper copy from the upper (sha != /rom), then — unless restoring — start joinwatch / openmanetd /
# tailscaled again. It never touches a slot or p5; the dirty flag stays (the
# next preflight prints the restore command).
SELF=$(readlink -f "$0"); DIR=$(dirname "$SELF")
# shellcheck source=scripts/node/ble-lib-254.sh
. "$DIR/ble-lib-254.sh"
# shellcheck source=scripts/node/prov-undo-lib-254.sh
. "$DIR/prov-undo-lib-254.sh"
LEASE=$BT/lease-prov
RUN_ID=${RUN_ID:-}
NORM=/opt/batdata/state/dv-prov-normalising
UPH=/overlay/upper/usr/bin/batman-provhelper   # read only (cmp); never written or removed here

cmd_stage_check() {
	for t in "$DIR/ble-lib-254.sh" "$DIR/prov-wbox-254.sh" "$DIR/prov-undo-lib-254.sh" "$DIR/prov-ethsim-254.sh" "$DIR/ud9-watch-254.sh" "$SELF"; do file_ok "$t" || die "$t is not a root regular file with one link"; done
	dir_ok "$DIR" drwx------ || die "$DIR is not a root 0700 directory"
	sha256sum "$DIR/ble-lib-254.sh" "$DIR/prov-wbox-254.sh" "$DIR/prov-undo-lib-254.sh" "$DIR/prov-ethsim-254.sh" "$DIR/ud9-watch-254.sh" "$SELF" | sed "s#$DIR/##"
}
role_fire_restore() {	# $1 run (or "recover")
	# a cut-off judge first: it could kill provd / stop bluetoothd / set bondable after anything below (round-2 B m1)
	stop_judges | while IFS= read -r l; do dm_log "$1" "prov deadman: $l"; done
	# the undo executor in this process (254-h4 §5.7): segment 1 (faults, killpoint dir, unbind-all, helper / provd back to
	# release, kill-pg), then the run's journal — or, for recover, every run's (its log: dv-undo-<run>.log)
	if [ "$1" = recover ]; then
		_s1=0; useg1 recover >/dev/null
		for _ur_ in $(undo_runs); do undo_run "$_ur_" recover >/dev/null || dm_log recover "prov deadman: undo of run $_ur_ left something (dv-undo-$_ur_.log)"; done
	else
		dm_log "$1" "prov deadman: undo executor (segment 1, journal)"
		undo_run "$1" deadman >/dev/null || dm_log "$1" "prov deadman: undo left something (dv-undo-$1.log)"
	fi
	# a harness helper copy in the upper: the release helper is written back THROUGH the overlay (never an rm under the
	# mounted upper — undefined in overlayfs, 2026-10-28 04 needed a reboot after one), then what runs is verified
	if [ -f "$UPH" ] && ! cmp -s "$UPH" /rom/usr/bin/batman-provhelper; then
		dm_log "$1" "prov deadman: the upper carries a harness helper — writing the release helper back"
		cp /rom/usr/bin/batman-provhelper /usr/bin/batman-provhelper.dvrel && mv /usr/bin/batman-provhelper.dvrel /usr/bin/batman-provhelper && sync
		lim 60 /etc/init.d/batman-provhelper restart >/dev/null 2>&1; sleep 3
		p=$(pidof batman-provhelper | awk '{print $1}')
		[ -n "$p" ] && cmp -s "/proc/$p/exe" /rom/usr/bin/batman-provhelper \
			|| dm_log "$1" "prov deadman: NEEDS-PERSON — the running helper (pid ${p:-none}) is not the release helper; dirty flag kept"
	fi
	# prov-sec-254's sockdir negative control left a foreign socket dir (symlink / not root-owned) and a stopped helper:
	# remove it (rm of a symlink never follows it) and start the helper, which recreates its dir itself
	sd=/tmp/run/batman-prov
	if [ -L "$sd" ] || { [ -e "$sd" ] && [ "$(ls -ldn "$sd" | awk '{print $3}')" != 0 ]; }; then
		dm_log "$1" "prov deadman: foreign helper socket dir — removing it, starting the helper"
		rm -rf "$sd"; lim 60 /etc/init.d/batman-provhelper restart >/dev/null 2>&1
	fi
	pidof batman-provhelper >/dev/null || lim 60 /etc/init.d/batman-provhelper start >/dev/null 2>&1
	# a restore in progress owns the node (pr_restore reboots it): no second writer on the radio / provd (review B-M3)
	[ -e "$BT/restoring.$1" ] && { dm_log "$1" "prov deadman: restoring in progress — services left to pr_restore"; return 0; }
	# provd first: the killpoint dir (with provd.env) is gone, a provd started with test switches must not stay (L83) —
	# before the radio restore, whose bluetoothctl calls could hang on a wedged bluetoothd (review B-M2; each is lim'd)
	provd_restart
	# the H3 judge arms (prov-p2-254.sh): SIGSTOPped helper, dbus / bluetoothd stopped, bondable / pairable on, hci0 off
	radio_restore | while IFS= read -r l; do dm_log "$1" "prov deadman: $l"; done
	for s in joinwatch openmanetd tailscaled; do [ -x "/etc/init.d/$s" ] && lim 60 "/etc/init.d/$s" start >/dev/null 2>&1; done
	# after radio_restore (it stops a harness btmon): this run's scratch dirs, which no restore path removes when the
	# host is gone (prov-gatt-254 design §7, review B-m2): btmon snoops carry addresses and ciphertext
	[ "$1" = recover ] || dm_rm_scratch "$1" | while IFS= read -r l; do dm_log "$1" "prov deadman: $l"; done
	return 0
}
# dm_rm_scratch <run>: the run's provclient dir (/tmp/run/batman-dvpc.<run>: btmon, dbus-send, snoops, the liveness
# watch) and its wbox W dir (/tmp/run/batman-dv/wbox/<run>); the background jobs named by their *.pid files get SIGINT
# first. Only these two exact paths of a well-formed run id; a symlink is removed as a link, never followed.
dm_rm_scratch() {
	case "$1" in ''|*[!A-Za-z0-9_-]*) return 0 ;; esac
	for _d in "/tmp/run/batman-dvpc.$1" "/tmp/run/batman-dv/wbox/$1"; do
		[ -e "$_d" ] || [ -L "$_d" ] || continue
		if [ -d "$_d" ] && [ ! -L "$_d" ]; then
			for _pf in "$_d"/*.pid; do [ -f "$_pf" ] && kill -INT "$(cat "$_pf")" 2>/dev/null; done
		fi
		rm -rf "$_d" && echo "removed $_d"
	done
}
cmd_state() {
	echo "STATE lease-prov=[$(cat "$LEASE" 2>/dev/null)] lease=[$(cat "$BT/lease" 2>/dev/null)] boot=$(bootid) up=$(up_s)"
	for rec in "$ST/dm" "$ST/dm.new"; do [ -f "$rec" ] && echo "STATE ${rec##*/}=[$(cat "$rec")] alive=$(dm_rec_alive "$rec" && echo 1 || echo 0)"; done
	ls "$BT"/restoring.* 2>/dev/null | sed 's/^/STATE restoring /'
	[ -f "$NORM" ] && echo "STATE normalising=[$(cat "$NORM")]"
	return 0
}

c=${1:-}; [ $# -gt 0 ] && shift
case "$c" in
	dm-fire) cmd_dm_fire "$@" ;;
	state) cmd_state; exit 0 ;;
	*) [ -n "$RUN_ID" ] || die "RUN_ID unset"; case "$RUN_ID" in *[!A-Za-z0-9_-]*) die "bad RUN_ID" ;; esac ;;
esac
case "$c" in
	stage-check) cmd_stage_check ;;
	provd-reset) held; provd_restart; unlock; provd_check ;;	# under our lease only (review A-M1)
	provd-check) provd_check ;;
	undo-add) held; undo_add "$RUN_ID" "$@"; _x=$?; unlock; exit $_x ;;
	undo) held; undo_run "$RUN_ID" host; _x=$?; unlock; exit $_x ;;
	undo-done) held; undo_done "$RUN_ID" "${1:-}"; _x=$?; unlock; exit $_x ;;
	ssid-hex) ssid_hex ;;
	ssid-set) held; if [ $# = 1 ] && uvalid "$RUN_ID" ssid-restore "$1" && ( uact "$RUN_ID" host ssid-restore "$1" ) 9>&- </dev/null >/dev/null 2>&1; then echo "SSID-SET ok"; _x=0; else echo "SSID-SET FAIL"; _x=1; fi; unlock; exit $_x ;;
	undo-pending) undo_pending ;;
	undo-replay) held; _x=0; for _ur_ in $(undo_runs); do [ "$_ur_" = "$RUN_ID" ] && continue; echo "REPLAY $_ur_"; undo_run "$_ur_" host || _x=1; done; unlock; exit $_x ;;	# no restart: provd came back on its own (review A-M4)
	radio-restore) held; radio_restore; radio_clean && echo "RADIO clean"; unlock ;;	# pr_release; under our lease only
	acquire) cmd_acquire "$@" ;;
	renew) cmd_arm "$@" ;;
	release) cmd_release ;;
	restoring)
		case "${1:-}" in set) held; echo "$RUN_ID $(bootid)" > "$BT/restoring.$RUN_ID"; unlock; echo "RESTORING set" ;;
			clear) rm -f "$BT/restoring.$RUN_ID"; echo "RESTORING clear" ;; *) die "usage: restoring set|clear" ;; esac ;;
	normalising)
		case "${1:-}" in set) held; echo "$RUN_ID $(bootid)" > "$NORM.tmp" && mv "$NORM.tmp" "$NORM" && sync; unlock; echo "NORMALISING set" ;;
			clear) [ ! -f "$NORM" ] || [ "$(cut -d' ' -f1 "$NORM")" = "$RUN_ID" ] || die "normalising marker is another run's: $(cat "$NORM")"
				rm -f "$NORM"; sync; echo "NORMALISING clear" ;;
			*) die "usage: normalising set|clear" ;; esac ;;
	*) echo "usage: RUN_ID=<run> prov-lease-254.sh stage-check|acquire <s>|renew <s>|release|restoring set|clear|normalising set|clear|state|undo-add <a> [args]|undo|undo-pending|undo-replay"; exit 2 ;;
esac
