#!/bin/sh
# flash-write-guard.sh <node> — placement guard for the write-placement contract (docs/storage-architecture.md):
# no app or daemon keeps STATE (a database) on the rootfs overlay, which a hard power-off can corrupt (#41/#104),
# however rarely it writes. Read-only over SSH; makes no changes.
#
#   scripts/flash-write-guard.sh <node>
#
# Exit 0 = PASS: /overlay is the flash overlay (f2fs on a loop device) and holds no state database.
# Exit 1 = FAIL: a state database is on the overlay. A file written this boot is reported apart from an old residue
#          (left from before #41, or by a settings-API change of openmanetd's dbFile until the next boot).
# Exit 2 = FAIL, not checked: ssh failed, /overlay is not f2fs on a loop device (a tmpfs fallback says nothing about
#          flash), there is no /overlay/upper, find failed, or the answer was cut short. Never a PASS.
#
# Since #41 (docs/design/41-volatile-design-v7.md) openmanetd's database is in its own tmpfs: it is no longer an
# accepted exception. Test: scripts/test-flash-write-guard.sh (T41-3). GUARD_ROOT is that test's seam only: the fake
# ssh runs the remote command with GUARD_ROOT set to a fixture tree; on a node it is unset.
set -u
NODE=${1:?usage: flash-write-guard.sh <node>}
SSHOPT="-o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=8"

# shellcheck disable=SC2016  # expanded on the node, not here
REMOTE='R="${GUARD_ROOT:-}"
m=$(awk "\$2 == \"/overlay\" { print \$1, \$3 }" "$R/proc/mounts")
case "$m" in /dev/loop*" f2fs") ;; *) echo "BADMOUNT /overlay is \"${m:-not mounted}\", not f2fs on a loop device"; exit 3 ;; esac
[ -d "$R/overlay/upper" ] || { echo "BADMOUNT no /overlay/upper"; exit 3; }
up=$(cut -d. -f1 "$R/proc/uptime"); mins=$((up / 60 + 1))
db() { find "$R/overlay/upper" -type f \( -name "*.db" -o -name "*.db-wal" -o -name "*.db-shm" -o -name "*.sqlite" -o -name "*.sqlite3" \) "$@"; }
new=$(db -mmin "-$mins") || exit 4
old=$(db ! -mmin "-$mins") || exit 4
for f in $new; do echo "NEW ${f#"$R"}"; done
for f in $old; do echo "OLD ${f#"$R"}"; done
echo END'

# shellcheck disable=SC2086  # SSHOPT is a deliberate multi-option word list
out=$(timeout 15 ssh $SSHOPT "root@$NODE" "$REMOTE"); rc=$?
case $rc in
0) ;;
3) echo "FAIL (not checked): $NODE: ${out#BADMOUNT }"; exit 2 ;;
4) echo "FAIL (not checked): find failed on $NODE"; exit 2 ;;
*) echo "FAIL (not checked): ssh to $NODE failed (rc $rc)"; exit 2 ;;
esac
printf '%s\n' "$out" | grep -qx END || { echo "FAIL (not checked): the answer from $NODE was cut short"; exit 2; }
new=$(printf '%s\n' "$out" | sed -n 's/^NEW //p')
old=$(printf '%s\n' "$out" | sed -n 's/^OLD //p')
if [ -z "$new$old" ]; then
	echo "PASS: no state database on the rootfs overlay of $NODE"
	exit 0
fi
echo "FAIL: state database on the rootfs overlay of $NODE (violates the write-placement contract):"
[ -n "$new" ] && { echo "  written this boot:"; printf '%s\n' "$new" | sed 's/^/    x /'; }
[ -n "$old" ] && { echo "  old residue (not written this boot):"; printf '%s\n' "$old" | sed 's/^/    x /'; }
echo "  → move it to the data partition (persist) or a bounded tmpfs (volatile); see storage-architecture.md"
exit 1
