#!/bin/sh
# scripts/ci/ots-build/fetch-pinned.sh --lock <lock file> <name> <outdir> — #405 A group, design
# docs/design/405-card-ots-design-v8.md §4.1, §6 (trace C2). The only downloader the OTS build job may use.
#
# lock line: "<name> <version> <https url> <64 hex sha256> <max bytes>" (one per tool; '#' lines and blank lines skipped)
# Follows at most 3 redirects, https only (GitHub release assets redirect to their object store). Downloads into a new private temp directory under <outdir>, refuses anything over <max bytes>, checks the sha256 and
# only then moves the file to <outdir>/<name> (mode 0644 — never executable; the caller chmods after this returns).
# Prints that path on stdout. On any failure nothing named <name> and no temp file is left, and one line
# "fetch-pinned: <word>: <detail>" goes to stderr: lock, name, scheme, hash, size, fetch.
set -eu
die(){ echo "fetch-pinned: $1: $2" >&2; exit 1; }
[ "$#" = 4 ] && [ "$1" = --lock ] || { echo "usage: fetch-pinned.sh --lock <lock> <name> <outdir>" >&2; exit 2; }
lock=$2 name=$3 out=$4
[ -f "$lock" ] && [ ! -L "$lock" ] || die lock "$lock missing"
[ "$(wc -c < "$lock")" -le 65536 ] || die lock "$lock over 64 KiB"
printf '%s' "$name" | grep -Eq '^[a-z0-9][a-z0-9-]{0,63}$' || die name "bad name $name"
[ -d "$out" ] || die fetch "outdir $out missing"
line=$(awk -v n="$name" '$1 == n && $0 !~ /^#/' "$lock")
[ -n "$line" ] || die name "$name not in $lock"
[ "$(printf '%s\n' "$line" | wc -l)" = 1 ] || die lock "$name listed twice"
# shellcheck disable=SC2086
set -- $line
[ "$#" = 5 ] || die lock "line for $name has $# fields, not 5"
ver=$2 url=$3 sha=$4 max=$5
printf '%s' "$ver" | grep -Eq '^[0-9][0-9A-Za-z.+_-]{0,63}$' || die lock "bad version $ver"
printf '%s' "$sha" | grep -Eq '^[0-9a-f]{64}$' || die lock "bad sha256 for $name"
printf '%s' "$max" | grep -Eq '^[1-9][0-9]{0,11}$' || die lock "bad max bytes for $name"
case $url in https://*) ;; *) die scheme "$url is not https" ;; esac
printf '%s' "$url" | grep -Eq '^https://[A-Za-z0-9.-]+(:[0-9]+)?/[A-Za-z0-9._~/%+=-]*$' || die lock "bad url $url"
tmp=$(mktemp -d "$out/.fetch.XXXXXX") || die fetch "cannot make a temp dir in $out"
trap 'rm -rf "$tmp"' EXIT INT TERM HUP
rc=0
curl -fsSL --max-redirs 3 --proto '=https' --proto-redir '=https' --tlsv1.2 --max-filesize "$max" --max-time 1800 \
	-o "$tmp/f" -- "$url" 2> "$tmp/err" || rc=$?
case $rc in
	0) ;;
	63) die size "$name is larger than $max bytes" ;;
	*) die fetch "$name: curl rc $rc: $(head -c 200 "$tmp/err" | tr '\n' ' ')" ;;
esac
[ "$(wc -c < "$tmp/f")" -le "$max" ] || die size "$name is larger than $max bytes"
got=$(sha256sum < "$tmp/f" | cut -d' ' -f1)
[ "$got" = "$sha" ] || die hash "$name sha256 $got, pinned $sha"
chmod 0644 "$tmp/f"
mv -f "$tmp/f" "$out/$name"
printf '%s\n' "$out/$name"
