#!/bin/bash
# tests/405/ramoops-405.sh — #405 trace O4 (design 405-signed-boot-design-v3.md §6, §8): on the new format nobody but
# batman-slot and the flashing tool writes a slot's outer FAT, and the ramoops settings are final at build time inside
# boot.img. So:
#   R1  92-batman-ramoops-fix is gone from the image: no file in the feed, no install line in the Makefile, and no other
#       file under feed/ names it;
#   R2  deploy/provisioning/fix-ramoops-dtbo.sh refuses a new-format card (boot.img on the outer FAT) and changes
#       nothing there — also when a stray distroconfig.txt / overlays/ramoops.dtbo sit beside boot.img;
#   R3  it still fixes an old-format card (regression: the golden-image flow of depersonalise.sh, step 1).
# Runs as any user (no mounts): the script's boot dir comes from FIX_RAMOOPS_BOOT (a test seam; default /boot).
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
FIX=$R/deploy/provisioning/fix-ramoops-dtbo.sh
F=$R/feed/batman-provision
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
pass=0; bad=0
ok(){ pass=$((pass+1)); echo "ok   $1"; }
no(){ bad=$((bad+1)); echo "BAD  $1"; }
[ -f "$FIX" ] && [ -d "$F" ] || { echo "BAD  missing $FIX or $F"; exit 1; }

# ---- R1: the uci-default is gone from the image ----
[ ! -e "$F/files/etc/uci-defaults/92-batman-ramoops-fix" ] && ok "R1 no 92-batman-ramoops-fix file in the feed" \
	|| no "R1 feed/batman-provision/files/etc/uci-defaults/92-batman-ramoops-fix still exists"
hits=$(grep -rn -- '92-batman-ramoops-fix' "$R/feed" 2>/dev/null)
[ -z "$hits" ] && ok "R1 nothing under feed/ names 92-batman-ramoops-fix (Makefile install line gone)" \
	|| no "R1 feed/ still names it: $(echo "$hits" | head -3 | tr '\n' ' ')"

# ---- helpers: a fake outer FAT ----
newfmt(){ local b=$T/$1; mkdir -p "$b"; head -c 4096 /dev/zero > "$b/boot.img"; : > "$b/boot.sig"; printf 'boot_ramdisk=1\n' > "$b/CONFIG.TXT"; echo "$b"; }
oldfmt(){ local b=$T/$1; mkdir -p "$b/overlays"; printf '[all]\ndtoverlay=ramoops\n' > "$b/distroconfig.txt"; printf 'dtbo' > "$b/overlays/ramoops.dtbo"; echo "$b"; }
snap(){ (cd "$1" && find . -type f -exec sha256sum {} + | LC_ALL=C sort); }
run(){ out=$(FIX_RAMOOPS_BOOT=$1 sh "$FIX" "${@:2}" 2>&1); rc=$?; }

# ---- R2: a new-format card is refused, untouched ----
b=$(newfmt n1); before=$(snap "$b"); run "$b" --console-only
[ "$rc" != 0 ] && case "$out" in *new-format*) true;; *) false;; esac && ok "R2 new format (boot.img, no distroconfig) -> refused (rc $rc)" \
	|| no "R2 new format: want a 'new-format' refusal, got rc=$rc: $(echo "$out" | tr '\n' ' ' | cut -c1-160)"
[ "$(snap "$b")" = "$before" ] && ok "R2 new format: nothing changed or created" || no "R2 new format: the outer FAT changed"

b=$(newfmt n2); mkdir -p "$b/overlays"; printf '[all]\ndtoverlay=ramoops\n' > "$b/distroconfig.txt"; printf 'dtbo' > "$b/overlays/ramoops.dtbo"
before=$(snap "$b"); run "$b" --console-only
[ "$rc" != 0 ] && case "$out" in *new-format*) true;; *) false;; esac && ok "R2 new format with a stray distroconfig.txt beside boot.img -> refused (rc $rc)" \
	|| no "R2 stray distroconfig: want a 'new-format' refusal, got rc=$rc: $(echo "$out" | tr '\n' ' ' | cut -c1-160)"
[ "$(snap "$b")" = "$before" ] && ok "R2 stray distroconfig: not edited" || no "R2 stray distroconfig: the outer FAT changed (edited beside boot.img)"

# ---- R3: an old-format card is still fixed (step 1, no dtc needed) ----
b=$(oldfmt o1); run "$b" --console-only
[ "$rc" = 0 ] && grep -qx 'dtoverlay=ramoops,console-size=0x8000' "$b/distroconfig.txt" && ok "R3 old format --console-only -> console-size set (rc 0)" \
	|| no "R3 old format: rc=$rc, distroconfig: $(tr '\n' ' ' < "$b/distroconfig.txt"); $(echo "$out" | tr '\n' ' ' | cut -c1-160)"
run "$b" --console-only
[ "$rc" = 0 ] && [ "$(grep -c 'console-size' "$b/distroconfig.txt")" = 1 ] && ok "R3 old format again -> idempotent" || no "R3 second run not idempotent (rc=$rc)"

echo "RESULT ramoops-405 (O4): $pass ok, $bad bad"
[ "$bad" = 0 ] && [ "$pass" -gt 0 ]
