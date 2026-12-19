#!/bin/sh
# tests/405/ots-build-assert-405.sh — #405 A group: the OTS build job's floor assertion (design
# docs/design/405-card-ots-design-v8.md §4.1 "下限由構造成立" items 1-2, §0000; trace table
# docs/design/405-card-ots-trace.md rows K1-K5, the K1 positive arm marked ★).
#
# Black box: scripts/ci/ots-build/floor-assert.sh <expected sha> <floor path>... run inside a real non-cone sparse
# checkout of a scratch repo (the way actions/checkout makes one), then the workflow's own follow-up `rm -rf .git`.
# Contract fixed here (the design leaves the words to the implementation):
#   rc 0 and nothing on stdout when the checkout holds exactly the floor; rc != 0 and one line
#   "floor-assert: <word>: <detail>" on stderr otherwise. Words: head, link, disk, index, mode, empty, bytes.
#
# Written BEFORE the code (global rule): on main the script does not exist, every case FAILs; that run is the negative
# control in the trace table. Case V7 shows the trap the round-7 reviews found: the literal `git ls-files` assertion
# fails on a clean sparse checkout (it must FAIL here — that is what makes it a trap, so this case expects rc != 0).
# Zero cases run = FAIL. Needs git >= 2.25 (sparse-checkout --no-cone) and POSIX sh.
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
FA=$ROOT/scripts/ci/ots-build/floor-assert.sh
T=$(mktemp -d "${TMPDIR:-/tmp}/ots-assert.XXXXXX") || { echo "FAIL mktemp"; exit 1; }
trap 'rm -rf "$T"' EXIT
PASS=0; FAILN=0; RUN=0
ok(){ PASS=$((PASS + 1)); RUN=$((RUN + 1)); echo "PASS $1"; }
no(){ FAILN=$((FAILN + 1)); RUN=$((RUN + 1)); echo "FAIL $1${2:+ — $2}"; }
G(){ git -c user.name=t -c user.email=t@t -c init.defaultBranch=main -c core.autocrlf=false "$@"; }
FLOOR="deploy/ots/image .github/workflows/ots-images.yml scripts/ci/ots-build"

# origin <dir> [gitattributes-line]: a repo with floor files, files outside the floor, a root .gitattributes
origin(){
	o=$1; mkdir -p "$o" && cd "$o" && G init -q . || return 1
	mkdir -p deploy/ots/image scripts/ci/ots-build scripts/ci/ots-check .github/workflows feed/x deploy/ots
	printf 'FROM python:3.13\n' > deploy/ots/image/Dockerfile
	printf 'ots-1.7.13-s1\n' > deploy/ots/image/set
	printf 'name: ots-images\n' > .github/workflows/ots-images.yml
	printf '#!/bin/sh\necho build\n' > scripts/ci/ots-build/fetch-pinned.sh; chmod 755 scripts/ci/ots-build/fetch-pinned.sh
	printf 'outside\n' > feed/x/helper.sh
	printf 'IMAGE a\n' > deploy/ots/ots.manifest
	printf 'check\n' > scripts/ci/ots-check/check.sh
	printf '%s\n' "${2:-* text=auto eol=lf}" > .gitattributes
	G add -A && G commit -qm base && cd - >/dev/null
}
# sparse <origin> <work>: non-cone sparse checkout of exactly the floor
sparse(){
	G clone -q --no-checkout "file://$1" "$2" && cd "$2" && G sparse-checkout set --no-cone $FLOOR >/dev/null 2>&1 \
		&& G checkout -q main && cd - >/dev/null
}
# refused <word>: the assertion refused with exactly that reason word (a missing script does not count as a refusal)
refused(){ [ "$RC" != 0 ] && [ "$RC" != 127 ] && printf '%s\n' "$ERR" | grep -q "^floor-assert: $1: "; }
# fa <work> [sha]: run the assertion; sets RC, ERR
fa(){
	w=$1; s=${2:-$(cd "$w" && git rev-parse HEAD)}
	if [ ! -f "$FA" ]; then RC=127; ERR="floor-assert.sh missing ($FA)"; return; fi
	ERR=$(cd "$w" && sh "$FA" "$s" $FLOOR 2>&1 >/dev/null); RC=$?
}

# K1/K2 positive (★): a clean sparse checkout passes
origin "$T/o1" && sparse "$T/o1" "$T/w1" && fa "$T/w1"
[ "$RC" = 0 ] && ok "K1+K2 clean sparse checkout passes (disk = files only, index H = ls-tree)" || no "K1+K2 clean sparse checkout passes" "rc=$RC $ERR"

# V7 trap: the literal round-7 assertion (`git ls-files` all inside the floor) fails on the same clean checkout
bad=$(cd "$T/w1" && git ls-files | grep -v -e '^deploy/ots/image/' -e '^\.github/workflows/ots-images\.yml$' -e '^scripts/ci/ots-build/' | head -1)
[ -n "$bad" ] && ok "V7 the literal git ls-files assertion would FAIL on a clean checkout (lists $bad)" || no "V7 trap not reproduced" "git ls-files listed only floor paths"

# K1: a symlink inside the floor (to a file outside it) is refused
origin "$T/o2" && ( cd "$T/o2" && ln -s ../../../feed/x/helper.sh deploy/ots/image/helper && G add -A && G commit -qm link ) \
	&& sparse "$T/o2" "$T/w2" && fa "$T/w2"
refused link && ok "K1 symlink in the floor refused ($ERR)" || no "K1 symlink in the floor refused (word link)" "rc=$RC $ERR"

# K1: an extra file on disk outside the floor is refused
origin "$T/o3" && sparse "$T/o3" "$T/w3" && mkdir -p "$T/w3/feed/x" && printf 'planted\n' > "$T/w3/feed/x/planted" && fa "$T/w3"
refused disk && ok "K1 a file on disk outside the floor refused ($ERR)" || no "K1 a file on disk outside the floor refused (word disk)" "rc=$RC $ERR"

# K3: a root .gitattributes that rewrites floor bytes (eol=crlf) is refused; the real one (text=auto eol=lf) passes (above)
origin "$T/o4" '* text=auto eol=crlf' && sparse "$T/o4" "$T/w4" && fa "$T/w4"
refused bytes && ok "K3 root .gitattributes eol=crlf changes floor bytes -> refused ($ERR)" || no "K3 eol=crlf refused (word bytes)" "rc=$RC $ERR"

# K5: HEAD must be the expected sha (GITHUB_SHA)
fa "$T/w1" 0000000000000000000000000000000000000000
refused head && ok "K5 HEAD != GITHUB_SHA refused ($ERR)" || no "K5 HEAD != GITHUB_SHA refused (word head)" "rc=$RC $ERR"

# K2: an empty floor path (nothing listed under it) is refused
origin "$T/o5" && ( cd "$T/o5" && G rm -rq scripts/ci/ots-build && G commit -qm drop ) && sparse "$T/o5" "$T/w5" && fa "$T/w5"
refused empty && ok "K2 a floor path with no entry refused ($ERR)" || no "K2 a floor path with no entry refused (word empty)" "rc=$RC $ERR"

# K4: the workflow follow-up removes .git; afterwards a floor program cannot read outside the floor through git
if [ -f "$FA" ] && ( cd "$T/w1" && sh "$FA" "$(git rev-parse HEAD)" $FLOOR && rm -rf .git ) && \
	! ( cd "$T/w1" && git show HEAD:feed/x/helper.sh >/dev/null 2>&1 ); then
	ok "K4 after the assertion and rm -rf .git, git show HEAD:<outside> fails"
else no "K4 .git removed and outside content unreadable" "assertion failed or git show still works"; fi

echo "ots-build-assert-405: $PASS pass, $FAILN fail, $RUN run"
[ "$RUN" -gt 0 ] && [ "$FAILN" = 0 ]
