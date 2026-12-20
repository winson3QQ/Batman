#!/bin/sh
# scripts/ci/ots-check/check-ots-images.sh <base sha> — #405 A group, the ADVISORY PR check (design
# docs/design/405-card-ots-design-v8.md §4.2a; trace Q1; test tests/405/ots-check-405.py). Run at the repo root with HEAD
# = the PR head. Not a binding: required checks are off (ci.yml:5) and a PR runs its own copy; the bindings are the
# firmware build (ots-images-consistent.sh) and R11 at signing.
#   1 every PR: floor changed since the images.source commit -> WARN stale; and set not bumped -> WARN set-not-bumped
#   2 a PR touching deploy/ots/images.*: all four present (RED partial); images.source format (RED format); the run is a
#     successful workflow_dispatch of ots-images.yml on main at that commit (RED run; gh failure RED api); the run's
#     artifact holds the same four files (RED artifact)
#   3 every PR: ots-images-consistent.sh deploy/ots (RED consistent)
# rc 0 green (warnings allowed); rc 1 red. Lines "ots-check: WARN|RED <word>: <detail>".
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
[ "$#" = 1 ] || { echo "usage: check-ots-images.sh <base sha>" >&2; exit 2; }
base=$1
export GIT_LITERAL_PATHSPECS=1
set -- deploy/ots/image .github/workflows/ots-images.yml scripts/ci/ots-build   # the floor, as an argument array
red=0
warn(){ echo "ots-check: WARN $1: $2"; }
redl(){ echo "ots-check: RED $1: $2"; red=1; }
D=deploy/ots
SRCRE='^set=ots-[0-9]{1,3}(\.[0-9]{1,3}){1,3}-s[1-9][0-9]{0,5} run=[0-9]{1,20} attempt=[0-9]{1,4} commit=[0-9a-f]{40} runner=[A-Za-z0-9._/-]{1,128} engine=[0-9]+\.[0-9]+\.[0-9]+ engine_sha256=[0-9a-f]{64}$'
srcok=0
if [ -f "$D/images.source" ] && [ "$(wc -l < "$D/images.source")" = 1 ] && grep -Eq "$SRCRE" "$D/images.source"; then srcok=1; fi

# 1 stale / set-not-bumped
if [ "$srcok" = 1 ]; then
	sc=$(sed 's/.* commit=\([0-9a-f]*\) .*/\1/' "$D/images.source")
	if git cat-file -e "$sc^{commit}" 2>/dev/null; then
		if ! git diff --quiet --no-ext-diff --no-textconv "$sc" HEAD -- "$@"; then
			warn stale "the image inputs changed since $sc: bump deploy/ots/image/set and rebuild before the next image change"
			[ "$(git show "$sc:deploy/ots/image/set" 2>/dev/null)" = "$(cat deploy/ots/image/set 2>/dev/null)" ] \
				&& warn set-not-bumped "deploy/ots/image/set is still $(cat deploy/ots/image/set 2>/dev/null)"
		fi
	else
		warn stale "images.source commit $sc is not in this clone"
	fi
fi

# 2 a PR touching images.*
partial=0
if [ -n "$(git diff --name-only "$base" HEAD -- "$D/images.sha256" "$D/images.size" "$D/images.source" "$D/images.tags")" ]; then
	n=0; for f in sha256 size source tags; do [ -f "$D/images.$f" ] && n=$((n + 1)); done
	if [ "$n" != 4 ]; then
		redl partial "$n of the four images.* files"; partial=1
	elif [ "$srcok" != 1 ]; then
		redl format "images.source does not match the contract"
	else
		run=$(sed 's/.* run=\([0-9]*\) .*/\1/' "$D/images.source")
		sc=$(sed 's/.* commit=\([0-9a-f]*\) .*/\1/' "$D/images.source")
		t=$(mktemp -d); trap 'rm -rf "$t"' EXIT
		# gh run view has no workflow path field (gh 2.108.0 --json list); the run's workflowDatabaseId is looked up in
		# gh workflow list (fields id name path state). Found by the first real run (#598), like the publish script (#597).
		if ! gh run view "$run" --json headSha,event,headBranch,conclusion,workflowDatabaseId > "$t/run.json" 2> "$t/err"; then
			redl api "gh run view $run failed: $(head -c 200 "$t/err" | tr '\n' ' ')"
		elif ! gh workflow list --all --limit 500 --json id,path > "$t/wf.json" 2> "$t/err"; then
			redl api "gh workflow list failed: $(head -c 200 "$t/err" | tr '\n' ' ')"
		else
			v=$(python3 -I -c 'import json,sys; r=json.load(open(sys.argv[1])); p=[w.get("path","") for w in json.load(open(sys.argv[2])) if w.get("id")==r.get("workflowDatabaseId")]; r["path"]=p[0] if len(p)==1 else ""; print(" ".join(str(r.get(k,"")) for k in ("headSha","event","headBranch","path","conclusion")))' "$t/run.json" "$t/wf.json" 2>/dev/null)
			[ "$v" = "$sc workflow_dispatch main .github/workflows/ots-images.yml success" ] \
				|| redl run "run $run is [$v], not a successful main workflow_dispatch of ots-images.yml at $sc"
			if gh run download "$run" -n ots-images -D "$t/a" > /dev/null 2> "$t/err"; then
				for f in sha256 size source tags; do
					cmp -s "$t/a/images.$f" "$D/images.$f" || redl artifact "images.$f differs from run $run's artifact"
				done
			else
				redl api "gh run download $run failed (artifact expired?): $(head -c 200 "$t/err" | tr '\n' ' ')"
			fi
		fi
	fi
fi

# 3 consistency (the same script the firmware build runs)
if [ "$partial" = 0 ] && [ -d "$D" ]; then
	out=$(sh "$HERE/ots-images-consistent.sh" "$D" 2>&1) || redl consistent "$(printf '%s' "$out" | head -n 1)"
fi
exit "$red"
