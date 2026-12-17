#!/bin/sh
# scripts/node/volatile-41.sh — T41-4 (#41 design v7; trace rows S5, C1, C3, L1, L2, L11, SEC2, SEC9), run ON a node
# as root:  ssh root@<node> 'sh -s' < scripts/node/volatile-41.sh     (WINDOW=<s> to change the 600 s write watch)
#
# Checks, in order (each FAIL is named; nothing found to check = FAIL, never PASS):
#   1 /etc/rc.d/S88batman-omd-db -> ../init.d/batman-omd-db (the feed enables it)
#   2 /proc/mounts: a tmpfs exactly at /tmp/run/openmanetd with size=16384k,nr_inodes=16,mode=700,nosuid,nodev,noexec
#   3 /tmp/run/openmanetd and its db/ are root 0700 (a non-root process can neither read nor write the database)
#   4 config.yml carries dbFile: /tmp/run/openmanetd/db/openmanetd.db
#   5 openmanetd runs and its open database file is on THAT mount: the fd's mnt_id (fdinfo) is the mount id of
#     /tmp/run/openmanetd in mountinfo — a plain directory of the same name in the shared /tmp has another mount id
#   6 boot settled (uptime > 300 s), then for WINDOW s: no file under /overlay/upper changes, and the overlay's
#     block device writes 0 sectors. A FAIL lists the file names; only database files count as a #41 regression,
#     anything else is named for attribution (another writer, or a bench operation in the window).
set -u
WINDOW=${WINDOW:-600}
M=/tmp/run/openmanetd
fails=0
ok() { echo "ok   $1"; }
no() { echo "FAIL $1"; fails=$((fails + 1)); }

# 1
l=$(readlink /etc/rc.d/S88batman-omd-db 2>/dev/null)
[ "$l" = ../init.d/batman-omd-db ] && ok "rc.d S88batman-omd-db -> $l" || no "rc.d S88batman-omd-db is '${l:-missing}'"

# 2
line=$(awk -v d="$M" '$2 == d { print $3, $4 }' /proc/mounts)
[ "$(awk -v d="$M" '$2 == d' /proc/mounts | wc -l)" = 1 ] || no "mount lines at $M: $(awk -v d="$M" '$2 == d' /proc/mounts | wc -l), want 1"
if [ "${line%% *}" = tmpfs ]; then
	miss=""
	for o in size=16384k nr_inodes=16 mode=700 nosuid nodev noexec; do
		case ",${line#* }," in *",$o,"*) ;; *) miss="$miss $o" ;; esac
	done
	[ -z "$miss" ] && ok "tmpfs at $M: ${line#* }" || no "tmpfs at $M lacks:$miss (${line#* })"
else
	no "no tmpfs at $M (got '${line:-nothing}')"
fi

# 3
for d in "$M" "$M/db"; do
	p=$(ls -ldn "$d" 2>/dev/null | awk '{ print $1, $3, $4 }')
	[ "$p" = "drwx------ 0 0" ] && ok "$d is root 0700" || no "$d is '${p:-missing}', want drwx------ 0 0"
done

# 4
grep -qx 'dbFile: /tmp/run/openmanetd/db/openmanetd.db' /etc/openmanetd/config.yml 2>/dev/null &&
	ok "config.yml dbFile" || no "config.yml has no 'dbFile: /tmp/run/openmanetd/db/openmanetd.db'"

# 5
pid=$(pidof openmanetd 2>/dev/null | awk '{ print $1 }') # busybox pgrep -x misses it (45d7, 2026-12-17)
mid=$(awk -v d="$M" '$5 == d { print $1 }' /proc/self/mountinfo | tail -1)
if [ -z "$pid" ]; then
	no "openmanetd is not running"
elif [ -z "$mid" ]; then
	no "no mountinfo entry for $M"
else
	n=0
	for fd in /proc/"$pid"/fd/*; do
		t=$(readlink "$fd" 2>/dev/null) || continue
		case "$t" in *openmanetd.db | *openmanetd.db-wal | *openmanetd.db-shm) ;; *) continue ;; esac
		n=$((n + 1))
		fm=$(sed -n 's/^mnt_id:[[:space:]]*//p' /proc/"$pid"/fdinfo/"${fd##*/}" 2>/dev/null)
		if [ "$t" = "${t#"$M"/db/}" ]; then no "openmanetd has $t open (not under $M/db)"
		elif [ "$fm" = "$mid" ]; then ok "openmanetd fd ${fd##*/} $t on the dedicated mount (mnt_id $fm)"
		else no "openmanetd fd ${fd##*/} $t has mnt_id '${fm:-?}', the dedicated mount is $mid"; fi
	done
	[ "$n" -gt 0 ] || no "openmanetd (pid $pid) has no database file open"
fi

# 6
up=$(cut -d. -f1 /proc/uptime)
[ "$up" -ge 300 ] || { echo "info boot not settled (uptime $up s): waiting $((300 - up)) s"; sleep $((300 - up)); }
odev=$(awk '$2 == "/overlay" { print $1 }' /proc/mounts)
case "$odev" in /dev/loop*) ;; *) no "/overlay is '${odev:-not mounted}', not a loop device"; odev="" ;; esac
[ -d /overlay/upper ] || no "no /overlay/upper"
# the overlay's loop sits on a partition directly (45d7: backing_file = /mmcblk0p2) or on a file in a filesystem
part=""
if [ -n "$odev" ]; then
	b=$(cat /sys/block/"${odev#/dev/}"/loop/backing_file 2>/dev/null)
	if [ -e /sys/class/block/"${b##*/}"/stat ]; then part=${b##*/}
	else part=$(df "$b" 2>/dev/null | awk 'NR == 2 { print $1 }'); part=${part#/dev/}; fi
fi
sectors() { awk '{ print $7 }' /sys/class/block/"$part"/stat 2>/dev/null; } # sectors written
if [ -n "$odev" ] && [ -d /overlay/upper ]; then
	# #280: the marker lives in the root-only run dir, made by mktemp (never a predictable name in /tmp)
	. /usr/lib/batman/rundir.sh 2>/dev/null
	mark=$( [ -n "${RUNDIR:-}" ] && [ -d "$RUNDIR" ] && mktemp "$RUNDIR/volatile-41.XXXXXX") || { no "no run dir for the write-watch marker"; mark=""; }
	s0=$(sectors)
	[ -n "$mark" ] && echo "info watching /overlay/upper and ${part:-?} for $WINDOW s"
	[ -n "$mark" ] && sleep "$WINDOW"
	s1=$(sectors)
	ch=""; [ -n "$mark" ] && ch=$(find /overlay/upper -newer "$mark" \( -type f -o -type l \) 2>/dev/null)
	[ -n "$mark" ] && rm -f "$mark"
	if [ -z "$mark" ]; then
		: # no marker: already a FAIL above; the write watch did not run
	elif [ -z "$s0" ] || [ -z "$s1" ]; then
		no "cannot read the write counter of the overlay's partition"
	elif [ -z "$ch" ] && [ "$s1" = "$s0" ]; then
		ok "no overlay write in $WINDOW s (0 files, 0 sectors on ${part:-?})"
	else
		no "overlay written in $WINDOW s: $((s1 - s0)) sectors on ${part:-?}, files:"
		printf '%s\n' "${ch:-  (none listed: sectors without a changed file — attribute by a flip test)}" | sed 's/^/     /'
		echo "$ch" | grep -qE '\.(db|db-wal|db-shm|sqlite3?)$' && echo "     -> a database file: #41 regression" ||
			echo "     -> no database file: another writer or a bench operation — attribute it"
	fi
fi

[ "$fails" = 0 ] && echo "== volatile-41: PASS" || echo "== volatile-41: FAIL ($fails)"
[ "$fails" = 0 ]
