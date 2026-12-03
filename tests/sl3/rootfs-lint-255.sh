#!/bin/bash
# tests/sl3/rootfs-lint-255.sh — SL-3 §11 / N39 (docs/design/255-sl3-write-side.md §11): on a #255 image only the
# helper mounts p5 read-write and writes R. Static lint over a tree of node files — the package source
# (feed/batman-provision/files, the default) or an unpacked rootfs (argument 1) — plus the helper's Go source:
#   L1 no batman-config-save (the v1 p5 writer) is installed, and no node script calls it;
#   L2 no script mounts p5 read-write; a read-only p5 mount only in the files named in RO_OK;
#   L3 Go: syscall.Mount / unix.Mount only in the helper's R mount (sl3.go) and converge's read-only one (child.go);
#   L4 /etc/shadow writers: only the files named in SHADOW_OK; /usr/sbin/chpasswd is ours and refuses (N64);
#   L5 (an unpacked rootfs only) usr/bin/dropbearkey is there and executable (S8: the claim makes the host keys).
# Nothing scanned = FAIL. Exit 0 = every rule held.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
T=${1:-$R/feed/batman-provision/files}
G=${GOSRC:-$R/feed/batman-prov/src}
[ -d "$T" ] || { echo "FAIL no tree $T"; exit 1; }
fail=0; bad() { echo "FAIL $*"; fail=1; }
# read-only p5 mounts allowed (and why): 95 decides a one-way p6 grow from p5's .seeded (fail-open);
# 99-batman-chanfix mounts p5 only on a v1.6 image (no batconverge; tests/sl2/chanfix-255.sh)
RO_OK=" etc/uci-defaults/95-batman-storage etc/uci-defaults/99-batman-chanfix "
# /etc/shadow writers besides the helper and converge (Go, L3's files): none in our package; in the image, OpenWrt's
# base merges / migrates shadow before S11 (preinit mount_root, uci-defaults 10_migrate-shadow at S10), and converge
# writes root's field from R at S11 of every boot after them (found on the built rootfs, a6e3c8b)
SHADOW_OK=" lib/preinit/80_mount_root etc/uci-defaults/10_migrate-shadow "

# text files only (an unpacked rootfs has binaries; busybox applets are symlinks)
files=$(cd "$T" && find . -type f ! -name '*.ko' -size -2M -exec grep -Il . {} + 2>/dev/null | sed 's|^\./||' | sort)
n=$(echo "$files" | grep -c .)
[ "$n" -ge 20 ] || { echo "FAIL only $n text files under $T — wrong tree?"; exit 1; }

# L1
[ -e "$T/usr/bin/batman-config-save" ] && bad "L1 usr/bin/batman-config-save is installed"
for f in $files; do
	# a call = the name outside a comment, not as a word inside a longer name
	grep -nE '^[^#]*(^|[^-[:alnum:]_/])(/usr/bin/)?batman-config-save([[:space:];|&)]|$)' "$T/$f" 2>/dev/null \
		| grep -vE '^[0-9]+:[[:space:]]*#' | sed "s|^|L1 $f:|" | while read -r l; do echo "FAIL $l"; done | grep . && fail=1
done

# L2: p5 = /dev/mmcblk0p5, ${DISK}p5, or a variable assigned one of those in the same file
for f in $files; do
	vars=$(grep -oE '^[[:space:]]*(local[[:space:]]+)?[A-Za-z_][A-Za-z0-9_]*=["'"'"']?(/dev/mmcblk0p5|\$\{?DISK\}?p5)' "$T/$f" 2>/dev/null \
		| sed -E 's/^[[:space:]]*(local[[:space:]]+)?//; s/=.*//' | sort -u | tr '\n' '|')
	pat='/dev/mmcblk0p5|\$\{?DISK\}?p5'
	[ -n "$vars" ] && pat="$pat|\\$\{?(${vars%|})\}?([^A-Za-z0-9_]|$)"
	grep -nE '(^|[[:space:];|&(])mount[[:space:]]' "$T/$f" 2>/dev/null | grep -vE '^[0-9]+:[[:space:]]*#' | grep -E "$pat" > /tmp/l2.$$ || true
	while IFS= read -r l; do
		[ -n "$l" ] || continue
		if echo "$l" | grep -qE -- '-o[[:space:]]+"?ro([,"[:space:]]|$)'; then
			case "$RO_OK" in *" $f "*) ;; *) bad "L2 read-only p5 mount outside RO_OK: $f:$l" ;; esac
		else
			bad "L2 p5 mount not read-only: $f:$l"
		fi
	done < /tmp/l2.$$
	rm -f /tmp/l2.$$
done

# L3
if [ -d "$G" ]; then
	gm=$(cd "$G" && grep -rnE '(syscall|unix)\.Mount\(' --include=*.go . | grep -v '_test\.go' | grep -v '^\./vendor/')
	[ -n "$gm" ] || bad "L3 found no Mount call at all in $G — wrong tree?"
	echo "$gm" | grep . | while IFS= read -r l; do
		case "$l" in
			./cmd/batman-provhelper/sl3.go:*) ;;
			./converge/child.go:*) echo "$l" | grep -q 'MS_RDONLY' || echo "FAIL L3 converge mount not read-only: $l" ;;
			*) echo "FAIL L3 Mount outside the helper's R mount: $l" ;;
		esac
	done | grep . && fail=1
	ge=$(cd "$G" && grep -rnE 'exec\.Command(Context)?\([^)]*"(/bin/)?mount"' --include=*.go . | grep -v '_test\.go' | grep -v '^\./vendor/')
	[ -z "$ge" ] || bad "L3 Go execs mount: $ge"
else
	echo "note: no Go source at $G (rootfs-only run: L3 skipped, L1/L2/L4 still checked)"
fi

# L4
for f in $files; do
	case "$f" in usr/sbin/chpasswd) continue ;; esac
	grep -nE '^[^#]*((>|>>)[[:space:]]*/etc/shadow|sed[[:space:]]+-i[^|;]*/etc/shadow|(^|[[:space:];|&(])chpasswd([[:space:]]|$))' "$T/$f" 2>/dev/null \
		| grep -vE '^[0-9]+:[[:space:]]*#' > /tmp/l4.$$ || true
	if [ -s /tmp/l4.$$ ]; then case "$SHADOW_OK" in *" $f "*) ;; *) bad "L4 /etc/shadow writer outside SHADOW_OK: $f:$(head -1 /tmp/l4.$$)" ;; esac; fi
	rm -f /tmp/l4.$$
done
c="$T/usr/sbin/chpasswd"
if [ -f "$c" ]; then
	out=$(echo 'root:x' | sh "$c" 2>&1); rc=$?
	[ "$rc" != 0 ] || bad "L4 usr/sbin/chpasswd accepted a password (rc 0)"
	echo "$out" | grep -qi 'app' || bad "L4 usr/sbin/chpasswd does not say the app manages passwords: $out"
else
	bad "L4 no usr/sbin/chpasswd (openmanetd would fall back to passwd and change root's password, N64)"
fi

# L5 (S8 section 3, a rootfs only): the claim makes the node's SSH host keys with the image's own dropbearkey, run as
# /rom/usr/bin/dropbearkey — so it must be there, executable, and a relative link (an absolute one leaves /rom)
if [ -e "$T/etc/openwrt_release" ]; then
	k="$T/usr/bin/dropbearkey"
	if [ -L "$k" ]; then
		case "$(readlink "$k")" in /*) bad "L5 usr/bin/dropbearkey is an absolute link: on the node it would not stay inside /rom" ;; esac
	fi
	{ [ -f "$k" ] && [ -x "$k" ]; } || bad "L5 no executable usr/bin/dropbearkey in the image: no node of this image could be claimed"
fi

[ "$fail" = 0 ] && echo "PASS rootfs-lint-255 ($n files under $T)" || echo "FAIL rootfs-lint-255"
exit "$fail"
