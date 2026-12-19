#!/bin/sh
# scripts/ci/ots-build/floor-assert.sh <expected sha> <floor path>... — #405 A group, design
# docs/design/405-card-ots-design-v8.md §4.1 "下限由構造成立" item 2 (trace K1-K5).
#
# Run by the OTS build job right after its sparse checkout and BEFORE any other floor program; the workflow follows it
# with `rm -rf .git`. It checks that the working tree holds exactly the floor of the expected commit:
#   head   HEAD is the expected sha ($GITHUB_SHA)
#   empty  every floor path has at least one entry in that commit (a parent turned into a symlink lists nothing)
#   mode   every floor entry is a regular file (100644 / 100755): no symlink 120000, no gitlink 160000
#   link   no symlink anywhere in the working tree (outside .git)
#   disk   the files on disk (outside .git) are exactly the floor's files
#   index  the index entries present in the working tree (`ls-files -t` state H) are exactly the floor's files
#          (a sparse index lists every path of the commit, so `git ls-files` alone cannot be compared)
#   bytes  each floor file's bytes, hashed without filters, equal its blob (a root .gitattributes cannot rewrite them)
# Prints nothing and exits 0 when all hold; otherwise one line "floor-assert: <word>: <detail>" on stderr, exit 1.
set -eu
die(){ echo "floor-assert: $1: $2" >&2; exit 1; }
[ "$#" -ge 2 ] || { echo "usage: floor-assert.sh <sha> <floor path>..." >&2; exit 2; }
want=$1; shift
export GIT_LITERAL_PATHSPECS=1
head=$(git rev-parse HEAD) || die head "not a git checkout"
[ "$head" = "$want" ] || die head "HEAD $head is not $want"
t=$(mktemp -d); trap 'rm -rf "$t"' EXIT
for p in "$@"; do
	git ls-tree -r --name-only HEAD -- "$p" | grep -q . || die empty "no entry under $p in $head"
done
l=$(find . -path ./.git -prune -o -type l -print | head -n 1)
[ -z "$l" ] || die link "${l#./}"
git ls-tree -r HEAD -- "$@" > "$t/tree"
awk '$1 != "100644" && $1 != "100755" { print; exit 1 }' "$t/tree" > "$t/badmode" || die mode "$(cut -f2 "$t/badmode")"
cut -f2 "$t/tree" | LC_ALL=C sort > "$t/names"
find . -path ./.git -prune -o -type f -print | sed 's#^\./##' | LC_ALL=C sort > "$t/disk"
cmp -s "$t/disk" "$t/names" || die disk "$(diff "$t/names" "$t/disk" | sed -n 's/^[<>] //p' | head -n 1)"
git ls-files -t | sed -n 's/^H //p' | LC_ALL=C sort > "$t/index"
cmp -s "$t/index" "$t/names" || die index "$(diff "$t/names" "$t/index" | sed -n 's/^[<>] //p' | head -n 1)"
while IFS= read -r f; do
	[ "$(git hash-object --no-filters -- "$f")" = "$(git rev-parse "HEAD:$f")" ] || die bytes "$f"
done < "$t/names"
exit 0
