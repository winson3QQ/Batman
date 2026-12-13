#!/bin/bash
# tests/405/bypass-405.sh [<go>] — #405 bypass marker on p1 (design 405-signed-boot-design-v3.md §2.8; trace
# 405-trace.md §9 rows B1–B3, B5–B7, O6, D10). Root (mount namespace, loop devices, su nobody); run in WSL or CI.
#
#   U  Go tests, -tags test405: the helper's bootBypassAt (B1 B2 B3 B5 B6) and converge with
#      Env.Bypass func() (bool, error) (error → f5 internal, R not read).
#   N  B3 with EACCES: the helper test binary run as nobody (root ignores mode bits).
#   R  B2 on real mounts, inside unshare -m: vfat → the marker counts; ext4 or an unmounted empty dir → error.
#   P  B7: a vfat mounted the way preinit mounts p1 (firmware target/linux/bcm27xx/base-files/lib/preinit/
#      79_move_config: `mount -t vfat -o rw,noatime`, no uid/umask options) refuses nobody creating the marker.
#      Existing behaviour: expected to pass on main as well (a guard, not a new property).
#   L  O6: product code reads the marker and never creates or deletes it.
#
# Written before the code: on main the Go files do not compile (bootBypassAt does not exist, Env.Bypass is
# func() bool) and L finds no reader, so U, N, R and L FAIL; P passes. Zero cases run = FAIL.
set -u
[ "$(id -u)" = 0 ] || { echo "FAIL run as root"; echo "405-BYPASS cases=0 fails=1"; exit 1; }
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
SRC=$ROOT/feed/batman-prov/src
GO=${1:-${GO:-go}}
for t in "$GO" unshare mkfs.vfat mkfs.ext4 losetup su; do
	command -v "$t" >/dev/null || { echo "FAIL $t missing"; echo "405-BYPASS cases=0 fails=1"; exit 1; }
done
W=$(mktemp -d /tmp/by405.XXXXXX); chmod 755 "$W"; trap 'rm -rf "$W"' EXIT
cases=0; fails=0
ok(){ cases=$((cases + 1)); echo "ok   $*"; }; no(){ cases=$((cases + 1)); fails=$((fails + 1)); echo "FAIL $*"; }

# ---- U: Go unit tests. Each named test must have run and passed; a build failure fails every one of them.
gotest(){ # <pkg> <test names…>
	local pkg=$1; shift; local out
	out=$(cd "$SRC" && "$GO" test -tags test405 -count=1 -v -run "^($(IFS='|'; echo "$*"))\$" "./$pkg" 2>&1)
	for n in "$@"; do
		if grep -q -- "^--- PASS: $n " <<< "$out"; then ok "U $pkg $n"
		elif grep -q -- "^--- FAIL: $n " <<< "$out"; then no "U $pkg $n: $(grep -A3 -- "--- FAIL: $n" <<< "$out" | tail -n +2 | grep -m3 . | tr '\n' ' ')"
		else no "U $pkg $n did not run: $(grep -m3 -E 'undefined|cannot use|error|FAIL' <<< "$out" | tr '\n' ' ')"; fi
	done
	# subtests: every failing one is printed (names carry the trace row)
	grep -E '^ +--- FAIL' <<< "$out" | sed 's/^ */     /'
}
gotest cmd/batman-provhelper TestBootBypass405 TestBootBypass405Note
gotest converge TestBootBypass405

# the helper test binary for N and R
TB=$W/helper.test
if (cd "$SRC" && "$GO" test -tags test405 -c -o "$TB" ./cmd/batman-provhelper) > "$W/build.log" 2>&1; then
	chmod 755 "$TB"
else
	TB=""; echo "     (helper test binary: $(grep -m2 -E 'undefined|error' "$W/build.log" | tr '\n' ' '))"
fi

# ---- N: B3 EACCES as nobody
if [ -z "$TB" ]; then no "N B3 stat EACCES (as nobody) → error: test binary did not build"
else
	mkdir -m 1777 "$W/tmpn"
	if o=$(su nobody -s /bin/sh -c "TMPDIR=$W/tmpn $TB -test.count=1 -test.v -test.run '^TestBootBypass405EACCES\$'" 2>&1) && grep -q -- '--- PASS: TestBootBypass405EACCES' <<< "$o"
	then ok "N B3 stat EACCES (as nobody) → error"
	else no "N B3 stat EACCES (as nobody) → error: $(grep -m2 -E 'FAIL|_test.go' <<< "$o" | tr '\n' ' ')"; fi
fi

# ---- R and P: real mounts in a private mount namespace (nothing leaks to the host's mount table)
D=$W/m; mkdir -p "$D/vfat" "$D/ext4" "$D/empty"; chmod 755 "$D"
echo "console=serial0 root=PARTUUID=3276af79-0000-4000-8000-000000000002 rootwait batman_slot=A" > "$D/cmdline"
dd if=/dev/zero of="$W/p1.img" bs=1M count=8 status=none && mkfs.vfat -n BOOT "$W/p1.img" >/dev/null
dd if=/dev/zero of="$W/x.img" bs=1M count=8 status=none && mkfs.ext4 -q -F "$W/x.img"
cat > "$W/ns.sh" <<EOF
set -u
mount --make-rprivate / 2>/dev/null
umask 022
mount -t vfat -o loop,rw,noatime "$W/p1.img" "$D/vfat" || { echo "NS-ERR vfat mount"; exit 1; }
mount -t ext4 -o loop "$W/x.img" "$D/ext4" || { echo "NS-ERR ext4 mount"; exit 1; }
chmod 755 "$D/ext4"
grep -q " $D/vfat .* - vfat " /proc/self/mountinfo && echo "NS-MI vfat" || echo "NS-ERR vfat not in mountinfo"
# P: B7 — nobody cannot create or replace the marker; root can (positive control)
if su nobody -s /bin/sh -c "touch $D/vfat/BATMAN-BYPASS" 2>/dev/null || [ -e "$D/vfat/BATMAN-BYPASS" ]; then echo "P-TOUCH created"; else echo "P-TOUCH refused"; fi
if su nobody -s /bin/sh -c "mkdir $D/vfat/BATMAN-BYPASS" 2>/dev/null || [ -e "$D/vfat/BATMAN-BYPASS" ]; then echo "P-MKDIR created"; else echo "P-MKDIR refused"; fi
if touch "$D/vfat/BATMAN-BYPASS" && rm "$D/vfat/BATMAN-BYPASS"; then echo "P-ROOT ok"; else echo "P-ROOT failed"; fi
echo "lab repair" > "$D/vfat/BATMAN-BYPASS"
if su nobody -s /bin/sh -c "rm -f $D/vfat/BATMAN-BYPASS; : > $D/vfat/BATMAN-BYPASS" 2>/dev/null; [ "\$(cat $D/vfat/BATMAN-BYPASS 2>/dev/null)" = "lab repair" ]; then echo "P-RM refused"; else echo "P-RM removed-or-changed"; fi
# R: markers in all three places, the real /proc/self/mountinfo decides
echo x > "$D/ext4/BATMAN-BYPASS"; echo x > "$D/empty/BATMAN-BYPASS"
if [ -n "$TB" ]; then
	BY_DIR="$D" "$TB" -test.count=1 -test.v -test.run '^TestBootBypass405Real\$' 2>&1 | sed 's/^/R-OUT /'
fi
EOF
TB=$TB unshare -m bash "$W/ns.sh" > "$W/ns.out" 2>&1
grep -q '^NS-ERR' "$W/ns.out" && no "R/P setup: $(grep '^NS-ERR' "$W/ns.out" | tr '\n' ' ')"
if grep -q '^NS-MI vfat' "$W/ns.out"; then
	grep -q '^P-ROOT ok' "$W/ns.out" || no "P B7 positive control: root could not create the marker ($(grep '^P-ROOT' "$W/ns.out"))"
	if grep -q '^P-ROOT ok' "$W/ns.out"; then
		grep -q '^P-TOUCH refused' "$W/ns.out" && ok "P B7 nobody cannot create /boot/BATMAN-BYPASS (file)" || no "P B7 nobody created the marker (file)"
		grep -q '^P-MKDIR refused' "$W/ns.out" && ok "P B7 nobody cannot create /boot/BATMAN-BYPASS (directory)" || no "P B7 nobody created the marker (directory)"
		grep -q '^P-RM refused' "$W/ns.out" && ok "P B7 nobody cannot remove or empty the marker" || no "P B7 nobody removed or changed the marker"
	fi
fi
if [ -z "$TB" ]; then no "R B2 real mounts (vfat counts; ext4 and an unmounted dir → error): test binary did not build"
elif grep -q -- '^R-OUT --- PASS: TestBootBypass405Real' "$W/ns.out"; then ok "R B2 real mounts (vfat counts; ext4 and an unmounted dir → error)"
else no "R B2 real mounts: $(grep -E '^R-OUT .*(_test.go|FAIL)' "$W/ns.out" | sed 's/^R-OUT //' | head -4 | tr '\n' ' ')"; fi
# the namespace's mounts must not be visible here
grep -q " $D/" /proc/self/mountinfo && no "R/P mounts leaked into the host namespace"

# ---- L: O6 — the product reads the marker and never writes it
PROD="$ROOT/feed $ROOT/deploy $ROOT/scripts"
refs=$(grep -rIn --exclude='*_test.go' --exclude-dir=vendor --exclude-dir=tests --exclude-dir=dv -- 'BATMAN-BYPASS' $PROD 2>/dev/null)
if grep -q 'batman-provhelper/[^:]*\.go:' <<< "$refs"; then ok "L O6 the helper reads /boot/BATMAN-BYPASS"
else no "L O6 the helper reads /boot/BATMAN-BYPASS: no reference in cmd/batman-provhelper"; fi
w=$(grep -E '(\brm\b|\btouch\b|>|\bmv\b|\bcp\b|\binstall\b|\bmkdir\b|os\.(Create|WriteFile|Remove|RemoveAll|Rename|Mkdir|OpenFile))[^#]*BATMAN-BYPASS' <<< "$refs")
if [ -n "$refs" ] && [ -z "$w" ]; then ok "L O6 no product code creates, moves or deletes the marker ($(wc -l <<< "$refs") references, all reads)"
elif [ -z "$refs" ]; then no "L O6 no product code writes the marker: no reference at all (nothing checked)"
else no "L O6 product code writes the marker: $(head -3 <<< "$w" | tr '\n' ' ')"; fi

echo "405-BYPASS cases=$cases fails=$fails"
[ "$cases" -gt 0 ] && [ "$fails" = 0 ]
