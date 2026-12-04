#!/bin/bash
# tests/sl7/min-version-build-255.sh [repo] — #255 SL-7 (docs/design/255-sl7-slots.md §4.2 "who can change it"; trace
# rows B1, B2): the two checks that keep a maintainer's mistake on the version floor out of an image.
#   B1  scripts/build-ab-payload.sh: a rootfs that carries a build stamp must carry usr/share/batman/release-min-version,
#       one line X.Y.Z, not above the image's own release (X.Y.Z of BATMAN_VERSION) — otherwise no payload is built.
#       A rootfs without a stamp (pre-#254 images) is unchanged: warning, payload built (installable by ssh only).
#   B2  scripts/check-min-version.sh [base]: the floor file in the tree exists, is X.Y.Z and is not below the base
#       branch's (default origin/main) — a PR that lowers it is red. No file on the base = its first introduction.
# Real squashfs images (mksquashfs / unsquashfs) and a real temp git repo. Zero cases = FAIL.
# Written before the code: on main 89466d1 B1's refusal cases build a payload and check-min-version.sh does not exist
# = FAIL (negative control).
set -u
R=$(readlink -f "${1:-$(dirname "$0")/../..}")
BAP=$R/scripts/build-ab-payload.sh; CMV=$R/scripts/check-min-version.sh
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT; pass=0; bad=0
ck(){ if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "ok   $1"; else bad=$((bad+1)); echo "FAIL $1: got [$2] want [$3]"; fi; }
command -v mksquashfs >/dev/null && command -v unsquashfs >/dev/null || { echo "FAIL needs squashfs-tools"; exit 1; }
mkdir -p "$T/boot/overlays"
for f in kernel8.img start4.elf fixup4.dat bcm2711-rpi-4-b.dtb; do echo "$f" > "$T/boot/$f"; done
# payload <stamp version|-> <floor content|-none->: "built" / "refused"
payload(){ local r=$T/rootfs; rm -rf "$r" "$T/r.sq" "$T/out.tgz"; mkdir -p "$r/etc" "$r/usr/share/batman"
	printf 'DISTRIB_TARGET=%s\n' 'bcm27xx/bcm2711' > "$r/etc/openwrt_release"
	[ "$1" = - ] || printf 'BATMAN_VERSION=%s\nBATMAN_BOARD=ekh-bcm2711\n' "$1" > "$r/etc/batman-build"
	[ "$2" = -none- ] || printf '%b' "$2" > "$r/usr/share/batman/release-min-version"
	mksquashfs "$r" "$T/r.sq" -comp xz -no-xattrs -all-root -noappend -quiet -no-progress >/dev/null 2>&1
	sh "$BAP" "$T/r.sq" "$T/boot" ekh-bcm2711 "$T/out.tgz" >/dev/null 2>"$T/err" && [ -s "$T/out.tgz" ] && echo built || echo refused; }
V=1.5.14-wsl.42+076f3e4.fw5135c92.bench
ck "B1 floor 1.5.0 below the release"                 "$(payload $V '1.5.0\n')" built
ck "B1 floor = the release's X.Y.Z (1.5.14)"         "$(payload $V '1.5.14\n')" built
ck "B1 floor without a trailing newline"              "$(payload $V '1.5.14')" built
ck "B1 floor above the release (1.5.15)"              "$(payload $V '1.5.15\n')" refused
ck "B1 no floor file"                                 "$(payload $V -none-)" refused
ck "B1 floor with a channel (1.5.0-rel.1)"            "$(payload $V '1.5.0-rel.1\n')" refused
ck "B1 floor 1.5 (not X.Y.Z)"                         "$(payload $V '1.5\n')" refused
ck "B1 floor of two lines"                            "$(payload $V '1.5.0\n1.5.1\n')" refused
ck "B1 empty floor file"                              "$(payload $V '')" refused
ck "B1 floor compared numerically (1.5.9 < 1.5.14)"   "$(payload $V '1.5.9\n')" built
ck "B1 a rootfs without a build stamp: unchanged (built, warning)" "$(payload - -none-)" built
# #255 chip backend (trace T55): the first chip image is 2.0.2-wsl.N and the floor stays 1.5.0 (owner 2026-12-04:
# not raised before the first outside release, #256); the day it is raised to 2.0.2 the same image still builds
V2=2.0.2-wsl.1+9e4b641.fwb96ed26.bench
ck "B1 chip image 2.0.2 with the floor left at 1.5.0"     "$(payload $V2 '1.5.0
')" built
ck "B1 chip image 2.0.2 with the floor at 2.0.2"           "$(payload $V2 '2.0.2
')" built
ck "B1 chip image 2.0.2 with a floor above it (2.0.3)"     "$(payload $V2 '2.0.3
')" refused

# B2: a temp repo whose main has the floor at 1.5.0
G=$T/repo; FL=feed/batman-provision/files/usr/share/batman/release-min-version
mkdir -p "$G/$(dirname "$FL")" "$G/scripts"; cp "$CMV" "$G/scripts/" 2>/dev/null
git -C "$G" init -q -b main && git -C "$G" config user.email t@t && git -C "$G" config user.name t
printf '1.5.0\n' > "$G/$FL"; git -C "$G" add -A && git -C "$G" commit -qm base
lint(){ [ -f "$CMV" ] || { echo "no-script"; return; }; ( cd "$G" && bash "$CMV" main >/dev/null 2>&1 ) && echo pass || echo red; }
ck "B2 unchanged floor"                 "$(lint)" pass
printf '1.6.0\n' > "$G/$FL"; ck "B2 raised to 1.6.0" "$(lint)" pass
printf '1.4.9\n' > "$G/$FL"; ck "B2 lowered to 1.4.9" "$(lint)" red
printf '1.5\n' > "$G/$FL";   ck "B2 malformed (1.5)" "$(lint)" red
printf '1.6.0-rel.1\n' > "$G/$FL"; ck "B2 with a channel" "$(lint)" red
rm -f "$G/$FL";              ck "B2 file removed" "$(lint)" red
git -C "$G" rm -q --cached "$FL" 2>/dev/null; git -C "$G" commit -qm "no floor on main" 2>/dev/null
printf '1.5.0\n' > "$G/$FL"; ck "B2 first introduction (base has no file)" "$(lint)" pass
echo "min-version-build-255 tests: $pass ok, $bad bad"
[ $bad = 0 ] && [ $pass -gt 0 ]
