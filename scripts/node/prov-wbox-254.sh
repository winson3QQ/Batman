#!/bin/sh
# scripts/node/prov-wbox-254.sh — #254 test-helper binds on the node (docs/design/254-h23-harness.md
# §3, §4.5). Staged with prov-lease-254.sh; run as  RUN_ID=<run> sh <dir>/prov-wbox-254.sh <cmd>  under the prov lease.
# Helper variants are pushed by the host into W=/tmp/run/batman-dv/wbox/<run>/ (root 0700) and checked by sha here.
#   prep                            create W (an existing W must already be root 0700, not a symlink)
#   bind <file in W> <sha> <dst>    bind-mount W/<file> over <dst> (wbox.list: "bind <dst>")
#   unbind-all                      umount EVERY harness bind (any run: /proc/self/mountinfo root under
#                                   /batman-dv/wbox/), restart the helper when one was bound, rm -rf the prov_test
#                                   seam dir; prints each step. The deadman and pr_release call it.
#   list                            the harness binds now mounted, wbox.list, the prov_test seam dir
#   upper-helper <file> <sha>       copy W/<file> to /usr/bin/batman-provhelper (lands in the overlay upper, survives a
#                                   reboot; overlay-restore / the deadman remove it). Refused while any bind is mounted.
#   push-helper <file> <sha>        bind W/<file> over the helper -> ONE restart -> assert: `--version` line 2 = the
#                                   prov_test marker, /proc/<pid>/exe sha = <sha>. (The v1.6 killpoints it could arm, and
#                                   arm-killpoint, went with #255.)
#   push-provd <bin> <bin-sha> <init> <init-sha>
#                                   (254-h4 §5.3) bind a prov_test provd over /usr/bin/batman-provd and its test init
#                                   over /etc/init.d/batman-provd -> ONE provd restart -> assert the jailed provd's
#                                   /proc/<pid>/exe sha = <bin-sha> (ujail binds $PROG from this namespace: E-H12)
#                                   (wbox.list: "provd <bin>"). unbind-all restarts provd and asserts it is /rom's again
#   set-provd-env <K=V>... | clear  (prov_test image) the provd switches (254-p2-impl §4.6): write
#                                   /tmp/run/batman-prov-test/provd.env (dir root 0700, file root 0600), restart provd and
#                                   assert the new pid carries exactly those keys and logged "provd: test env <K=V…>";
#                                   clear = remove the file, restart, assert no key (wbox.list: "provd-env <K=V…>")
# busybox ash; no bashisms.
SELF=$(readlink -f "$0"); DIR=$(dirname "$SELF")
. "$DIR/ble-lib-254.sh"
RUN_ID=${RUN_ID:-}
WB=/tmp/run/batman-dv/wbox; W=$WB/$RUN_ID; LIST=$W/wbox.list
KD=/tmp/run/batman-prov-test; HB=/usr/bin/batman-provhelper; PB=/usr/bin/batman-provd; PI=/etc/init.d/batman-provd
MARKER=BATMAN_PROV_TEST_BUILD_7f3a

harness_binds() { awk 'index($4, "/batman-dv/wbox/") {print $5}' /proc/self/mountinfo; }   # field 4 = the root inside the tmpfs: /run/batman-dv/wbox/<run>/<file>
hpid() { pidof batman-provhelper | awk '{print $1}'; }
helper_restart() {	# -> new pid on stdout; the old pid must be gone and a new one up within 20 s
	_o=$(hpid); /etc/init.d/batman-provhelper restart >/dev/null 2>&1
	_n=0; while [ $_n -lt 20 ]; do _p=$(hpid); [ -n "$_p" ] && [ "$_p" != "$_o" ] && { echo "$_p"; return 0; }; sleep 1; _n=$((_n + 1)); done
	return 1
}
wdir() {	# W: root 0700, not a symlink; WB likewise (created here only if absent: mkdir without -p)
	for d in "$WB" "$W"; do
		[ -e "$d" ] || mkdir -m 700 "$d" || die "cannot create $d"
		dir_ok "$d" drwx------ || die "$d is not a root 0700 directory (pre-existing / symlink?)"
	done
}
wfile() {	# $1 file name in W, $2 sha -> the checked path
	case "$1" in ''|*/*|.*) die "bad file name [$1]" ;; esac
	f=$W/$1; file_ok "$f" || die "$f is not a root regular file with one link"
	[ "$(sha256sum < "$f" | cut -c1-64)" = "$2" ] || die "$f sha does not match"
	chmod 755 "$f"; echo "$f"
}

c=${1:-}; [ $# -gt 0 ] && shift
[ -n "$RUN_ID" ] || die "RUN_ID unset"; case "$RUN_ID" in *[!A-Za-z0-9_-]*) die "bad RUN_ID" ;; esac
case "$c" in
prep)
	wdir; echo "PREP $W"
	;;
bind)
	[ $# = 3 ] || die "usage: bind <file> <sha> <dst>"
	# the targets the §6.2 units bind over; nothing of the slot-decision code but autocommit (misc dry-run arm), never
	# batman-slot (review r2 A-m5). /etc/banner: the harness smoke test.
	# identity/node.key: prov-sec-254's key-perms negative control (a harmless dummy, never a key copy);
	# dropbear/authorized_keys: the v1.6 claim unit's empty-keys case (an empty file, for the one claim; gone with #255)
	# /rom/etc/batman-build: prov-sec-254's chip-stamp negative control on a file node (#255 H1: a copy of the stamp with
	# BATMAN_PROV_BACKEND=se, for the one judge run; nothing restarts while it is bound)
	case "$3" in /usr/bin/batman-provhelper|/usr/bin/batman-autocommit|/usr/bin/halow-setkey|/usr/bin/batman-config-save|/etc/banner|/etc/batman-prov/identity/node.key|/etc/dropbear/authorized_keys|/rom/etc/batman-build) ;;
		*) die "bind target $3 is not on the list (provhelper, autocommit, halow-setkey, batman-config-save, banner, identity/node.key, dropbear/authorized_keys, rom batman-build)" ;; esac
	wdir; f=$(wfile "$1" "$2") || { echo "$f"; exit 1; }
	[ -f "$3" ] && [ ! -L "$3" ] || die "bind target $3 is not a regular file"
	# the rom stamp: only the identity backend may differ — a copy that changed BENCH_TRUST / WBOX / VERSION would make
	# the node misjudge itself for as long as it is bound (review 2026-12-17 m5)
	if [ "$3" = /rom/etc/batman-build ]; then
		[ "$(grep -v '^BATMAN_PROV_BACKEND=' "$f")" = "$(grep -v '^BATMAN_PROV_BACKEND=' "$3")" ] \
			|| die "the stamp copy differs from /rom/etc/batman-build in more than BATMAN_PROV_BACKEND"
	fi
	mount --bind "$f" "$3" || die "mount --bind $f $3 failed"
	echo "bind $3" >> "$LIST"; echo "BOUND $3 <- $1"
	;;
unbind-all)
	r=0; restart=0
	[ -f "$LIST" ] && grep -q '^armed ' "$LIST" && restart=1
	prestart=0
	for m in $(harness_binds | sort -r); do
		umount "$m" 2>/dev/null || umount -l "$m" 2>/dev/null || { echo "FAIL umount $m"; r=1; continue; }
		echo "UNBOUND $m"; [ "$m" = "$HB" ] && restart=1
		{ [ "$m" = "$PB" ] || [ "$m" = "$PI" ]; } && prestart=1
	done
	[ -n "$(harness_binds)" ] && { echo "FAIL harness binds left: $(harness_binds | tr '\n' ' ')"; r=1; }
	rm -rf "$KD"
	if [ $restart = 1 ]; then p=$(helper_restart) && echo "HELPER-RESTARTED pid=$p" || { echo "FAIL helper did not come back after the unbind"; r=1; }; fi
	if [ $prestart = 1 ]; then
		# a pushed provd is gone only once the RUNNING one is /rom's again (the bind alone does not stop the jailed copy)
		o=$(provd_pid); provd_restart
		n=0; while [ $n -lt 15 ]; do p=$(provd_pid); [ -n "$p" ] && [ "$p" != "$o" ] && break; sleep 1; n=$((n + 1)); done
		if [ -n "$p" ] && [ "$p" != "$o" ] && cmp -s "/proc/$p/exe" /rom$PB; then echo "PROVD-RESTARTED pid=$p (= /rom$PB)"
		else echo "FAIL provd after the unbind is not /rom's (pid ${p:-none})"; r=1; fi
	fi
	rm -f "$LIST"
	[ $r = 0 ] && echo "UNBIND-ALL ok"; exit $r
	;;
list)
	echo "BINDS $(harness_binds | tr '\n' ' ')"; [ -f "$LIST" ] && sed 's/^/LIST /' "$LIST"
	[ -e "$KD" ] && echo "KILLPOINT-DIR $(ls -A "$KD" | tr '\n' ' ')"; exit 0
	;;
upper-helper)
	[ $# = 2 ] || die "usage: upper-helper <file> <sha>"
	[ -z "$(harness_binds)" ] || die "a harness bind is mounted (upper-helper must come before any bind)"
	wdir; f=$(wfile "$1" "$2") || { echo "$f"; exit 1; }
	cp "$f" "$HB.dvnew" && chmod 755 "$HB.dvnew" && mv "$HB.dvnew" "$HB" && sync || die "copy to $HB failed"
	[ "$(sha256sum < /overlay/upper/usr/bin/batman-provhelper 2>/dev/null | cut -c1-64)" = "$2" ] || die "the copy is not in the upper"
	echo "upper $1" >> "$LIST"; echo "UPPER-HELPER $1 (effective after the next helper start)"
	;;
push-helper)
	[ $# = 2 ] || die "usage: push-helper <file> <sha>"
	wdir; f=$(wfile "$1" "$2") || { echo "$f"; exit 1; }
	[ -z "$(harness_binds | grep -x "$HB")" ] || die "$HB is already bound"
	mount --bind "$f" "$HB" || die "mount --bind over $HB failed"
	echo "bind $HB" >> "$LIST"
	t0=$(date +%s); p=$(helper_restart) || die "helper did not restart"
	v=$("$HB" --version 2>/dev/null | sed -n 2p)
	[ "$v" = "$MARKER" ] || die "--version line 2 is [$v], not the prov_test marker"
	[ "$(sha256sum < "/proc/$p/exe" | cut -c1-64)" = "$2" ] || die "/proc/$p/exe is not the pushed helper"
	echo "PUSHED $1 pid=$p (restart at $t0)"
	;;
push-provd)
	[ $# = 4 ] || die "usage: push-provd <bin> <bin-sha> <init> <init-sha>"
	provd_present || die "no batman-provd on this image"
	wdir; fb=$(wfile "$1" "$2") || { echo "$fb"; exit 1; }; fi_=$(wfile "$3" "$4") || { echo "$fi_"; exit 1; }
	[ -z "$(harness_binds | grep -x -e "$PB" -e "$PI")" ] || die "provd is already bound"
	[ "$2" != "$(sha256sum < /rom$PB | cut -c1-64)" ] || die "the pushed provd is the release binary (nothing would be proven)"
	mount --bind "$fb" "$PB" || die "mount --bind over $PB failed"
	echo "bind $PB" >> "$LIST"
	mount --bind "$fi_" "$PI" || die "mount --bind over $PI failed"
	echo "bind $PI" >> "$LIST"
	o=$(provd_pid); provd_restart
	n=0; while [ $n -lt 15 ]; do p=$(provd_pid); [ -n "$p" ] && [ "$p" != "$o" ] && break; sleep 1; n=$((n + 1)); done
	[ -n "$p" ] && [ "$p" != "$o" ] || die "provd did not restart (old ${o:-none}, now ${p:-none})"
	[ "$(sha256sum < "/proc/$p/exe" | cut -c1-64)" = "$2" ] || die "/proc/$p/exe (the jailed provd) is not the pushed binary"
	echo "provd $1" >> "$LIST"; echo "PUSHED-PROVD $1 pid=$p"
	;;
set-provd-env)
	# the keys the test init passes on (batman-provd-test.init _provd_env); a value is digits only
	[ $# -ge 1 ] || die "usage: set-provd-env <K=V>... | clear"
	provd_present || die "no batman-provd on this image"
	grep -q provd.env "$PROVD_INIT" || die "$PROVD_INIT is the release init (no provd.env): not a prov_test image"
	env=""
	if [ "$1" = clear ]; then [ $# = 1 ] || die "clear takes no keys"
	else for kv in "$@"; do
		case "${kv%%=*}" in SOCK_ONLY|FAST_FAKE_DELAY_MS|NO_BRUTE_LIMIT|GATT_ENCRYPT_CTRL|ADV_LEN_TEST|ADV_ID_OFF) ;; *) die "unknown provd switch [$kv]" ;; esac
		case "${kv#*=}" in ""|*[!0-9]*) die "value of [$kv] is not digits" ;; esac
		env="$env $kv"; done; fi
	if [ -e "$KD" ] || [ -L "$KD" ]; then dir_ok "$KD" drwx------ || die "$KD exists and is not a root 0700 directory"
	else mkdir -m 700 "$KD" || die "cannot create $KD"; fi
	rm -f "$KD/provd.env" "$KD/provd.env.tmp"
	if [ -n "$env" ]; then
		( umask 077; for kv in $env; do echo "$kv"; done > "$KD/provd.env.tmp" ) && mv "$KD/provd.env.tmp" "$KD/provd.env" || die "cannot write provd.env"
		file_ok "$KD/provd.env" && [ "$(ls -ln "$KD/provd.env" | awk '{print $1}')" = "-rw-------" ] || die "provd.env is not root 0600"
	fi
	o=$(provd_pid); e0=$(logread | grep -c 'batman-provd\[[0-9]*\]: provd: test env '); provd_restart
	n=0; while [ $n -lt 15 ]; do p=$(provd_pid); [ -n "$p" ] && [ "$p" != "$o" ] && break; sleep 1; n=$((n + 1)); done
	[ -n "$p" ] && [ "$p" != "$o" ] || die "provd did not restart (old pid ${o:-none}, now ${p:-none})"
	got=$(tr '\0' '\n' < "/proc/$p/environ" | grep -E "$PROVD_KEYS" | sort | tr '\n' ' ' | sed 's/ $//')
	want=$(for kv in $env; do echo "$kv"; done | sort | tr '\n' ' ' | sed 's/ $//')
	[ "$got" = "$want" ] || die "provd pid $p environ has [$got], want [$want]"
	if [ -n "$env" ]; then
		# provd logs as batman-provd[1] (its jail's pid namespace): a NEW "test env" line, not one of this pid
		n=0; while [ $n -lt 10 ]; do [ "$(logread | grep -c 'batman-provd\[[0-9]*\]: provd: test env ')" -gt "$e0" ] && break; sleep 1; n=$((n + 1)); done
		[ $n -lt 10 ] || die "the restarted provd (pid $p) logged no new 'provd: test env' line"
		echo "provd-env$env" >> "$LIST"
	fi
	echo "PROVD-ENV pid=$p [$want]"
	;;
*) echo "usage: RUN_ID=<run> prov-wbox-254.sh bind|unbind-all|list|upper-helper|push-helper|push-provd|set-provd-env ..."; exit 2 ;;
esac
