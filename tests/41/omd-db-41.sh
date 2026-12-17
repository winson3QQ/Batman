#!/bin/bash
# tests/41/omd-db-41.sh <batman-omd-db init> [<feed Makefile>] — T41-9 (#41 design v7 §0-3, §5, §11; trace rows
# S3, S8, TR2, TR3, C1, C2, C3, O1, L6, L7, LD0, SEC1, SEC3).
#
# The init (root, START=88) mounts openmanetd's dedicated tmpfs and makes db/ inside it.
# - The tmpfs options are size=16m, nr_inodes=16, mode=0700, nodev, nosuid, noexec.
# - "Already mounted" means a /proc/mounts line whose field 2 is exactly the mount point (never "the filesystem
#   under it is a tmpfs": /tmp itself is one).
# - An existing tmpfs is reused only with exactly these options, compared word by word.
# - A symlink, a foreign mount, a tmpfs with other options, or a failed mount → rc 1 and no db/ anywhere.
# - There is no stop() and no umount.
# - The script uses no command that can block (there is no boot timeout).
#
# _omd_mount is extracted from the real init (from its MDIR= line to the closing brace); only MDIR points at a
# scratch tmpfs that stands in for /tmp.
#
# Root (mounts). Nothing checked = FAIL. An EXIT trap unmounts whatever is left. Written before the code: it fails
# until batman-omd-db exists.
exec </dev/null
INIT=$(readlink -f "${1:?usage: $0 <batman-omd-db init> [<feed Makefile>]}")
MK=${2:-}
[ "$(id -u)" = 0 ] || { echo "FAIL needs root (tmpfs mounts)"; exit 1; }
[ -f "$INIT" ] || { echo "FAIL $INIT does not exist: expected red until the #41 implementation lands"; exit 1; }
grep -q '^_omd_mount()' "$INIT" || { echo "FAIL $INIT has no _omd_mount(): expected red until the #41 implementation lands"; exit 1; }
T=$(mktemp -d /tmp/omd41.XXXXXX)
fail=0; n=0
mounted() { awk -v d="$1" '$2 == d' /proc/mounts | wc -l; }
umount_all() { for d in "$T/run/openmanetd" "$T/other" "$T"; do while [ "$(mounted "$d")" != 0 ]; do umount "$d" || break; done; done; }
trap 'umount_all; rm -rf "$T"' EXIT
mount -t tmpfs -o size=4m,mode=0755 tmp41 "$T" || { echo "FAIL cannot mount the scratch tmpfs"; exit 1; } # stands in for /tmp
mkdir -m 0755 "$T/run" "$T/fn"
M=$T/run/openmanetd
F=$T/fn/fn.sh
sed -n '/^MDIR=/,/^}/p' "$INIT" | sed "s#^MDIR=.*#MDIR=$M#" > "$F"
grep -q '_omd_mount()' "$F" || { echo "FAIL: function not extracted"; exit 1; }
SH=$(command -v busybox >/dev/null && echo "busybox sh" || echo dash)
echo "shell: $SH"
run() { $SH -c ". $F; _omd_mount"; }
# a mount that fails (ENOMEM, a broken image): a shell function named mount (busybox sh runs its own applets before
# PATH, so a fake binary on PATH would not be used; a function always wins)
run_mountfails() { $SH -c "mount() { return 32; }; . $F; _omd_mount"; }
ck() { n=$((n + 1)); if [ "$2" = "$3" ]; then echo "PASS $1"; else echo "FAIL $1: got $2 want $3"; fail=1; fi; }
opts() { awk -v d="$M" '$2 == d { print $3, $4 }' /proc/mounts; }
has() { case ",$(awk -v d="$M" '$2 == d { print $4 }' /proc/mounts)," in *",$1,"*) echo yes ;; *) echo no ;; esac; }
dev() { stat -c %d "$1" 2>/dev/null || echo none; }
nodb() { [ -e "$M/db" ] && echo "db present" || echo none; } # no db/ where it must not be
reset() { while [ "$(mounted "$M")" != 0 ]; do umount "$M"; done; rm -rf "$M" "$T/other"; }

# 1. fresh: mounted with exactly the options, db/ inside the mount (device of db/ = the mount's, != the parent's)
run; ck fresh-rc $? 0
echo "  mount: $(opts)"
ck fresh-fstype "$(awk -v d="$M" '$2 == d { print $3 }' /proc/mounts)" tmpfs
for o in nosuid nodev noexec size=16384k nr_inodes=16 mode=700; do ck "fresh-opt-$o" "$(has $o)" yes; done
ck fresh-db-dir "$([ -d "$M/db" ] && [ ! -L "$M/db" ] && echo dir)" dir
ck fresh-db-on-mount "$(dev "$M/db")" "$(dev "$M")"
ck fresh-mount-not-parent "$([ "$(dev "$M")" != "$(dev "$T/run")" ] && echo yes)" yes
ck fresh-db-mode "$(stat -c %a "$M/db")" 700
# 2. run again (a re-run of the init): reused, not stacked, db/ kept with its content
: > "$M/db/openmanetd.db"
run; ck again-rc $? 0
ck again-not-stacked "$(mounted "$M")" 1
ck again-db-kept "$([ -f "$M/db/openmanetd.db" ] && echo kept)" kept
reset

# 3. a tmpfs with exactly our options but no db/ (interrupted after step 3) → reused, db/ made
mkdir -m 0700 "$M"; mount -t tmpfs -o size=16m,nr_inodes=16,mode=0700,nodev,nosuid,noexec x "$M"
run; ck reuse-rc $? 0
ck reuse-not-stacked "$(mounted "$M")" 1
ck reuse-db-on-mount "$(dev "$M/db")" "$(dev "$M")"
reset

# 4-6. a tmpfs with other options (root-made, or an earlier mistake) → refused, left alone, no db/
for c in "no-size:nr_inodes=16,mode=0700,nodev,nosuid,noexec" \
	"mode-1777:size=16m,nr_inodes=16,mode=1777,nodev,nosuid,noexec" \
	"nr-inodes-160:size=16m,nr_inodes=160,mode=0700,nodev,nosuid,noexec" \
	"size-160m:size=160m,nr_inodes=16,mode=0700,nodev,nosuid,noexec" \
	"no-noexec:size=16m,nr_inodes=16,mode=0700,nodev,nosuid"; do
	name=${c%%:*}; o=${c#*:}
	mkdir -m 0700 "$M"; mount -t tmpfs -o "$o" x "$M"
	run; ck "$name-refused-rc" $? 1
	ck "$name-not-stacked" "$(mounted "$M")" 1
	ck "$name-no-db" "$(nodb)" none
	reset
done

# 7. a foreign mount (ramfs) → refused, not stacked, no db/
mkdir -m 0700 "$M"; mount -t ramfs none "$M"
run; ck foreign-rc $? 1
ck foreign-not-stacked "$(mounted "$M")" 1
ck foreign-no-db "$(nodb)" none
reset

# 8. a symlink (only root can place one under /tmp/run: SEC1) → refused, nothing mounted at the target, no db/ there
mkdir -p "$T/other"; ln -s "$T/other" "$M"
run; ck symlink-rc $? 1
ck symlink-no-mount "$(mounted "$T/other")" 0
ck symlink-no-db "$([ -e "$T/other/db" ] && echo "db in target" || echo none)" none
rm -f "$M"; reset

# 9. a regular file at the mount point → refused
: > "$M"
run; ck file-rc $? 1
ck file-no-mount "$(mounted "$M")" 0
rm -f "$M"

# 10. the mount fails (step 3) on a fresh tree → rc 1, no db/ on the shared tmpfs (fail-closed: openmanetd cannot open)
run_mountfails; ck mountfail-rc $? 1
ck mountfail-no-db "$(nodb)" none
# ... and a re-run when mount works again completes the job (interrupted after step 2: an empty plain dir is left)
run; ck after-step2-rc $? 0
ck after-step2-db-on-mount "$(dev "$M/db")" "$(dev "$M")"
reset

# 11. a plain directory already holding a db/ (only root can make one) and the mount fails → rc 1, db/ untouched
mkdir -m 0700 -p "$M/db"; : > "$M/db/keep"
run_mountfails; ck plain-db-mountfail-rc $? 1
ck plain-db-untouched "$([ -f "$M/db/keep" ] && echo kept)" kept
reset

# 12. static rules of the init (O1, L7, A6); comment lines do not count
code() { grep -vE '^[[:space:]]*#' "$INIT"; }
ck start-88 "$(sed -n 's/^START=//p' "$INIT")" 88
ck no-stop "$(code | grep -cE '^[[:space:]]*(stop|stop_service)\(\)|^STOP=')" 0
ck no-umount "$(code | grep -c 'umount')" 0
ck no-blocking-cmd "$(code | grep -cE '(^|[^[:alnum:]_])(sync|ubus|sleep|wget|curl|uclient-fetch|nc|ping|ntpd)([^[:alnum:]_]|$)')" 0
ck no-stat-f "$(code | grep -c 'stat -f')" 0
if [ -n "$MK" ]; then
	# F MINOR-3: the feed's postinst enables a fixed list of inits; without batman-omd-db no S88 link exists
	ck makefile-enables "$(awk '/^define Package\/batman-provision\/postinst/{p=1} p && /^for s in /{print; exit}' "$MK" | grep -cw 'batman-omd-db')" 1
	ck makefile-installs "$(grep -cE 'INSTALL_BIN\) \./files/etc/init\.d/batman-omd-db ' "$MK")" 1
fi

umount_all
[ "$n" -ge 50 ] || { echo "FAIL only $n checks ran, want >= 50"; fail=1; }
[ $fail = 0 ] && { echo "OMD-DB-41 checks=$n ALL PASS"; exit 0; } || { echo "OMD-DB-41 checks=$n SOME FAIL"; exit 1; }
