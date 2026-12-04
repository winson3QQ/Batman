#!/bin/sh
# scripts/check-min-version.sh [base-ref] — #255 SL-7 (docs/design/255-sl7-slots.md §4.2 "who can change it"): the
# version floor feed/batman-provision/files/usr/share/batman/release-min-version exists, is one line X.Y.Z and is not
# below the one on <base-ref> (default origin/main). A PR that lowers it fails CI: the floor is raised by the publisher
# when an older image must not run again, and never lowered. No file on the base = its first introduction.
# Run from the repository root. Test: tests/sl7/min-version-build-255.sh (B2).
set -u
BASE=${1:-origin/main}
F=feed/batman-provision/files/usr/share/batman/release-min-version
RE='(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})'
die(){ echo "check-min-version: $*" >&2; exit 1; }
[ -f "$F" ] && [ ! -L "$F" ] || die "$F is missing (or not a regular file)"
[ "$(grep -c '' "$F")" = 1 ] || die "$F is not one line"
NEW=$(head -n 1 "$F" | tr -d '\n')
echo "$NEW" | grep -Eqx "$RE" || die "$F holds '$NEW', not X.Y.Z"
OLD=$(git show "$BASE:$F" 2>/dev/null | head -n 1 | tr -d '\n')
if [ -z "$OLD" ]; then echo "check-min-version: $NEW (no floor on $BASE: first introduction)"; exit 0; fi
echo "$OLD" | grep -Eqx "$RE" || die "the floor on $BASE ('$OLD') is not X.Y.Z"
# shellcheck disable=SC2046
set -- $(echo "$NEW" | tr . ' ') $(echo "$OLD" | tr . ' ')
if [ "$1" -lt "$4" ] || { [ "$1" -eq "$4" ] && { [ "$2" -lt "$5" ] || { [ "$2" -eq "$5" ] && [ "$3" -lt "$6" ]; }; }; }; then
	die "the floor goes down: $OLD on $BASE -> $NEW here (it is raised only)"
fi
echo "check-min-version: $NEW (base $BASE: $OLD)"
