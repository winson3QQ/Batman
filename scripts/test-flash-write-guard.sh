#!/bin/bash
# scripts/test-flash-write-guard.sh — T41-3 (#41 design v7 §5, trace rows C5, C10, D10, D11, S7):
# scripts/flash-write-guard.sh against a fake node.
#
# The fake `ssh` runs the guard's remote command locally with GUARD_ROOT set to a fixture tree (proc/mounts,
# proc/uptime, overlay/upper). On a real node GUARD_ROOT is unset and the same command reads /proc and /overlay.
#
# Contract under test:
#   - The guard first checks that /overlay is f2fs on a loop device. If it is not (for example a tmpfs fallback),
#     there is no /overlay/upper, ssh fails, or find fails → FAIL with exit 2, never PASS.
#   - Any state database on the overlay → FAIL with exit 1. openmanetd's database is no longer accepted.
#   - A file written this boot is reported apart from an old residue.
#   - A clean overlay → PASS with exit 0.
#
# Written before the code. On today's guard (accepted openmanetd prefix, no mount check, no GUARD_ROOT) it fails.
set -u
REPO=$(cd "$(dirname "$0")/.." && pwd)
G="$REPO/scripts/flash-write-guard.sh"
W=$(mktemp -d); trap 'chmod -R u+rwx "$W" 2>/dev/null; rm -rf "$W"' EXIT
P=0; F=0
ok(){ echo "ok   $1"; P=$((P+1)); }
bad(){ echo "FAIL $1"; F=$((F+1)); }

# fake ssh: skip the options and the host, run the last argument (the remote command) with GUARD_ROOT=$FIX
mkdir -p "$W/bin"
cat > "$W/bin/ssh" <<'EOF'
#!/bin/sh
[ -n "${FAKE_SSH_FAIL:-}" ] && exit 255
for a; do last=$a; done
GUARD_ROOT=$FIX exec sh -c "$last"
EOF
chmod +x "$W/bin/ssh"

LOOP_F2FS='/dev/loop0 /overlay f2fs rw,lazytime,noatime 0 0
overlayfs:/overlay / overlay rw,noatime,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work 0 0'
TMPFS_FALLBACK='tmpfs /overlay tmpfs rw,noatime 0 0
overlayfs:/overlay / overlay rw,noatime,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work 0 0'

# node <mounts> — a fresh fixture: uptime 1 h, an empty overlay/upper with an ordinary config file
node(){
	FIX="$W/n$RANDOM$RANDOM"; export FIX
	mkdir -p "$FIX/proc" "$FIX/overlay/upper/etc/openmanetd"
	printf '%s\n' "$1" > "$FIX/proc/mounts"
	echo "3600.00 7000.00" > "$FIX/proc/uptime"
	echo "logLevel: info" > "$FIX/overlay/upper/etc/openmanetd/config.yml"
	touch -d '2 days ago' "$FIX/overlay/upper/etc/openmanetd/config.yml"
}
run(){ PATH="$W/bin:$PATH" sh "$G" node45 >"$W/out" 2>&1; echo $?; }

# 1. clean overlay → PASS
node "$LOOP_F2FS"; r=$(run)
[ "$r" = 0 ] && grep -q '^PASS' "$W/out" && ok "clean overlay: PASS (rc 0)" || { bad "clean overlay: rc $r"; sed 's/^/     /' "$W/out"; }

# 2. openmanetd's DB written this boot → FAIL, reported as this boot (no accepted prefix any more)
node "$LOOP_F2FS"; : > "$FIX/overlay/upper/etc/openmanetd/openmanetd.db-wal"; r=$(run)
if [ "$r" = 1 ] && grep -q 'openmanetd.db-wal' "$W/out" && grep -qi 'this boot' "$W/out"; then ok "openmanetd DB written this boot: FAIL (rc 1), says this boot"
else bad "openmanetd DB written this boot: rc $r"; sed 's/^/     /' "$W/out"; fi

# 3. an old residue (written 2 days ago, boot 1 h ago) → FAIL, reported as a residue, not as this boot
node "$LOOP_F2FS"; : > "$FIX/overlay/upper/etc/openmanetd/openmanetd.db"; touch -d '2 days ago' "$FIX/overlay/upper/etc/openmanetd/openmanetd.db"; r=$(run)
if [ "$r" = 1 ] && grep -q 'openmanetd.db' "$W/out" && grep -qi 'residue' "$W/out" && ! grep -qi 'this boot.*openmanetd.db$' "$W/out"; then ok "old residue: FAIL (rc 1), says residue"
else bad "old residue: rc $r"; sed 's/^/     /' "$W/out"; fi

# 4. another daemon's DB → FAIL
node "$LOOP_F2FS"; mkdir -p "$FIX/overlay/upper/usr/lib/x"; : > "$FIX/overlay/upper/usr/lib/x/state.sqlite"; r=$(run)
[ "$r" = 1 ] && grep -q 'state.sqlite' "$W/out" && ok "other daemon DB: FAIL (rc 1)" || { bad "other daemon DB: rc $r"; sed 's/^/     /' "$W/out"; }

# 5. ssh fails → exit 2
node "$LOOP_F2FS"; r=$(FAKE_SSH_FAIL=1 run)
[ "$r" = 2 ] && ok "ssh failure: rc 2" || { bad "ssh failure: rc $r"; sed 's/^/     /' "$W/out"; }

# 6. /overlay on a tmpfs (the overlay fell back to RAM: nothing it shows says anything about flash) → exit 2
node "$TMPFS_FALLBACK"; r=$(run)
[ "$r" = 2 ] && ok "tmpfs fallback: rc 2" || { bad "tmpfs fallback: rc $r (must not PASS)"; sed 's/^/     /' "$W/out"; }

# 7. no /overlay/upper → exit 2
node "$LOOP_F2FS"; rm -rf "$FIX/overlay/upper"; r=$(run)
[ "$r" = 2 ] && ok "no overlay/upper: rc 2" || { bad "no overlay/upper: rc $r (must not PASS)"; sed 's/^/     /' "$W/out"; }

# 8. find cannot read a directory → exit 2 (skipped as root: root reads a 000 directory)
if [ "$(id -u)" != 0 ]; then
	node "$LOOP_F2FS"; mkdir -p "$FIX/overlay/upper/srv/locked"; chmod 000 "$FIX/overlay/upper/srv/locked"; r=$(run)
	[ "$r" = 2 ] && ok "find error: rc 2" || { bad "find error: rc $r (must not PASS)"; sed 's/^/     /' "$W/out"; }
	chmod 755 "$FIX/overlay/upper/srv/locked"
else
	bad "find error: cannot be induced as root — run this test as a normal user"
fi

echo "== test-flash-write-guard: $P ok, $F FAIL"
[ "$F" = 0 ]
