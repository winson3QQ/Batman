#!/bin/sh
# scripts/ci/ots-check/ots-images-consistent.sh <deploy/ots dir> — #405 A group, owner decision 4: a mismatch between
# the image tags the firmware wants (ots.manifest) and the image set it carries (images.*) fails the BUILD. Design
# docs/design/405-card-ots-design-v8.md §4.4a, §0000; trace L1-L4 (vectors tests/405/fixtures/ots/consistent-vectors.json,
# shared with R11's Python version, row L5). Run by feed/batman-payload-host/Makefile and by the PR check.
#
#   all four images.{sha256,size,source,tags}: formats; IMAGE set == images.tags; the four name one set (the OTS tag
#     made from images.source's set= is in images.tags; images.sha256's file names are the ones derived from
#     images.tags); deploy/ots/image/set is NOT read (the repo's next set does not matter while main carries this one)
#   none of them: the IMAGE set is exactly LEGACY_OTS_IMAGES
#   some of them: refused
# rc 0 silent; rc 1 with lines "ots-consistent: <word>: <detail>" (tags, format, set, names, legacy, partial); rc 2 usage.
# Tar file name of a tag: lowercase, every "/" and ":" -> "_", plus ".tar".
set -eu
LEGACY_OTS_IMAGES="batman/ots:1.7.13-arm64
imresamu/postgis:18-3.6
rabbitmq:4.3.6"
[ "$#" = 1 ] && [ -d "$1" ] || { echo "usage: ots-images-consistent.sh <deploy/ots dir>" >&2; exit 2; }
d=$1
die(){ echo "ots-consistent: $1: $2"; exit 1; }
CR=$(printf '\r')
[ -f "$d/ots.manifest" ] || die format "ots.manifest missing"
images=$(sed -n 's/^IMAGE[[:space:]][[:space:]]*\([^[:space:]]*\)[[:space:]]*$/\1/p' "$d/ots.manifest" | LC_ALL=C sort -u)
n=0; for f in sha256 size source tags; do [ -f "$d/images.$f" ] && n=$((n + 1)); done
if [ "$n" = 0 ]; then
	[ "$images" = "$LEGACY_OTS_IMAGES" ] || die legacy "no images.* but ots.manifest names [$(echo $images)], not the legacy set"
	exit 0
fi
[ "$n" = 4 ] || die partial "$n of the four images.* files"
for f in sha256 size source tags; do
	p=$d/images.$f
	[ ! -L "$p" ] || die format "images.$f is a symlink"
	[ "$(wc -c < "$p")" -le 65536 ] || die format "images.$f over 64 KiB"
	! grep -q "$CR" "$p" || die format "images.$f has CR line ends"
	[ -s "$p" ] && [ "$(tail -c 1 "$p" | od -An -c | tr -d ' ')" = '\n' ] || die format "images.$f is empty or lacks a final newline"
done
grep -Evq '^[0-9a-f]{64}  [a-z0-9][a-z0-9._-]*\.tar$' "$d/images.sha256" && die format "images.sha256 has a malformed line"
[ "$(awk '{print $2}' "$d/images.sha256")" = "$(awk '{print $2}' "$d/images.sha256" | LC_ALL=C sort -u)" ] || die format "images.sha256 not sorted by name / duplicate"
[ "$(wc -l < "$d/images.size")" = 1 ] && grep -Eq '^[0-9]{1,15}$' "$d/images.size" || die format "images.size is not one integer"
grep -Evq '^[a-z0-9][a-z0-9./_-]*:[A-Za-z0-9._-]+$' "$d/images.tags" && die format "images.tags has a malformed line"
[ "$(cat "$d/images.tags")" = "$(LC_ALL=C sort -u "$d/images.tags")" ] || die format "images.tags not sorted / duplicate"
[ "$(wc -l < "$d/images.source")" = 1 ] || die format "images.source is not one line"
src=$(cat "$d/images.source")
printf '%s\n' "$src" | grep -Eq '^set=ots-[0-9]{1,3}(\.[0-9]{1,3}){1,3}-s[1-9][0-9]{0,5} run=[0-9]{1,20} attempt=[0-9]{1,4} commit=[0-9a-f]{40} runner=[A-Za-z0-9._/-]{1,128} engine=[0-9]+\.[0-9]+\.[0-9]+ engine_sha256=[0-9a-f]{64}$' \
	|| die format "images.source does not match the contract"
tags=$(cat "$d/images.tags")
[ "$images" = "$tags" ] || die tags "ots.manifest IMAGE [$(echo $images)] != images.tags [$(echo $tags)]"
set=$(printf '%s\n' "$src" | sed 's/^set=\([^ ]*\) .*/\1/')
ver=$(printf '%s' "$set" | sed 's/^ots-\(.*\)-s[0-9]*$/\1/'); k=$(printf '%s' "$set" | sed 's/^.*-s\([0-9]*\)$/\1/')
printf '%s\n' "$tags" | grep -qx "batman/ots:$ver-arm64-s$k" || die set "images.source names $set, but batman/ots:$ver-arm64-s$k is not in images.tags"
want=$(printf '%s\n' "$tags" | tr 'A-Z' 'a-z' | tr '/:' '__' | sed 's/$/.tar/' | LC_ALL=C sort)
have=$(awk '{print $2}' "$d/images.sha256")
[ "$want" = "$have" ] || die names "images.sha256 lists [$(echo $have)], images.tags gives [$(echo $want)]"
exit 0
