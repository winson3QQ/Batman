#!/bin/bash
# tests/405/b-p1-build.sh — builds the prebuilt fixture for the macOS subset of the signing tool (#405 B group, trace
# B-P1; run it on Linux / WSL, where mksquashfs, mkfs.fat and mtools exist; the signing computer has none of them).
#
#   FW_SRC=<firmware checkout with the gates> PYTHON=<python with cbor2, cryptography, ecdsa> tests/405/b-p1-build.sh
#
# Writes tests/405/fixtures/b-p1.tar.gz (the rs_fixture tree built at the fixed path /tmp/bp1fx/w, so nothing in it
# needs rewriting when tests/405/b-p1.py unpacks it at the same path), tests/405/fixtures/b-p1.sha256, and
# tests/405/fixtures/b-p1-oracle.txt: the sha256 of each file the signing tool reads from root.squashfs and boot.img,
# taken with unsquashfs -cat and mtype (independent of scripts/lib/rsread.py). The fixture pins this tree's
# scripts/release-sign.sh and scripts/lib/*.py: rebuild it whenever they change (b-p1.py refuses a stale one).
set -euo pipefail
export MTOOLS_SKIP_CHECK=1
BM=$(cd "$(dirname "$0")/../.." && pwd); PY=${PYTHON:-python3}; FW=${FW_SRC:?FW_SRC: a firmware checkout with the gates}
OUT=$BM/tests/405/fixtures; W=/tmp/bp1fx
for t in mksquashfs unsquashfs mkfs.fat mcopy mtype mdir git tar sha256sum; do command -v $t >/dev/null || { echo "b-p1-build: $t missing" >&2; exit 2; }; done
[ ! -e "$W" ] || [ -O "$W" ] || { echo "b-p1-build: $W exists and is not ours" >&2; exit 2; }
rm -rf "$W"; mkdir -m 700 "$W"
# the tool copy that goes into the pin must carry checkout modes (a Windows drive shows 0777 in WSL)
"$PY" "$BM/tests/405/rs_fixture.py" "$W/w" "$FW" records=git tool_in_pin=1 > "$W/fixture.log" 2>&1 || { cat "$W/fixture.log" >&2; exit 1; }
rm -rf "$W/w/rootfs" "$W/w/bootsrc" "$W/w/bootsrc2"
mkdir -p "$OUT"
{
	echo "# sha256 of what the signing tool reads, taken with unsquashfs -cat / mtype (independent of rsread)"
	for p in etc/batman-build usr/share/batman/release-root.pub usr/share/batman/release-min-serial usr/share/batman/eeprom-verified usr/share/batman/ab-layout; do
		printf 'squash %s %s\n' "$p" "$(unsquashfs -cat "$W/w/art/root.squashfs" "$p" 2>/dev/null | sha256sum | cut -c1-64)"
	done
	for f in cmdline-a.txt cmdline-b.txt config.txt; do
		printf 'fat %s %s\n' "$f" "$(mtype -i "$W/w/art/boot.img" "::$f" 2>/dev/null | sha256sum | cut -c1-64)"
	done
	# the list exactly as mdir -/ -b prints it (what rsread.fat_list returns, one line each)
	printf 'fatlist - %s\n' "$(mdir -/ -b -i "$W/w/art/boot.img" :: | sha256sum | cut -c1-64)"
} > "$OUT/b-p1-oracle.txt"
# deterministic archive: sorted names, fixed owner and time
(cd /tmp && tar --sort=name --owner=0 --group=0 --numeric-owner --mtime='2026-12-01 00:00:00Z' -cf - bp1fx/w) | gzip -n -9 > "$OUT/b-p1.tar.gz"
(cd "$OUT" && sha256sum b-p1.tar.gz > b-p1.sha256)
echo "b-p1-build: $(du -h "$OUT/b-p1.tar.gz" | cut -f1) $(cat "$OUT/b-p1.sha256")"
rm -rf "$W"
