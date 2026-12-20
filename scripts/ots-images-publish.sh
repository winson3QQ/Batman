#!/bin/sh
# scripts/ots-images-publish.sh <run id> <out dir> — #405 A group: publish one OTS image set (design
# docs/design/405-card-ots-design-v8.md §4.2; test tests/405/ots-publish-405.py = T-P1). Runs on the owner's computer
# as a normal user, never in CI.
#   1. check the source: the run is a successful workflow_dispatch of .github/workflows/ots-images.yml on main
#      (the run's workflow id looked up in gh workflow list);
#      images.source (format first) names this run and the run's headSha; every tar matches images.sha256 exactly;
#      the three SBOMs map one to one onto (tar name, tar sha256); `gh attestation verify` passes for every tar, the
#      four list files and the three SBOMs (signer workflow, refs/heads/main, the commit, no self-hosted runner)
#   2. gzip -n -9 each tar (checked by decompressing); a .tar.gz over 1.9 GiB goes up as .tar.gz.partNN
#   3. Batman-P release named after the set: new -> create it with images.sha256, then upload the rest; existing ->
#      its images.sha256 must be byte-identical (else stop, touch nothing), delete only OUR assets whose state is not
#      "uploaded", upload only what is missing. Nothing else is ever deleted; no repository content is written.
#   4. write <out>/ots/<set>/ (three SBOMs + four list files) for the owner to commit to Batman-P as themself, and
#      <out>/pr2/ (the four list files and the new OTS tag) for PR②
# Token: $OTS_PUBLISH_TOKEN_FILE (default ~/.config/batman/ots-publish.token), mode 0600, yours; read into GH_TOKEN
# (fine-grained: Batman-P contents:write, Batman actions:read). rc 0 = published ("ots-publish: done <set>");
# rc 1 = one "ots-publish: STOP <word>: <detail>" line (printable characters only); rc 2 = usage. Any GitHub 5xx or unclear answer stops.
set -u
B=winson3QQ/Batman
P=winson3QQ/Batman-P
WF=.github/workflows/ots-images.yml
PART=${OTS_PUBLISH_PART_BYTES:-2040109465}   # 1.9 GiB; GitHub's limit for one release asset is 2 GiB
LISTS="images.sha256 images.size images.tags images.source"

# text from the artifact or from gh goes through clean: no terminal escapes reach the owner's terminal
clean(){ printf '%s\n' "$*" | tr -cd '[:print:]\n'; }
say(){ clean "ots-publish: $*"; }
stop(){ clean "ots-publish: STOP $1: $2"; exit 1; }
[ "$#" = 2 ] || { echo "usage: ots-images-publish.sh <run id> <out dir>" >&2; exit 2; }
RUN=$1 OUT=$2
case $RUN in ''|*[!0-9]*) stop format "run id [$RUN] is not a number" ;; esac
case $PART in ''|*[!0-9]*) stop format "OTS_PUBLISH_PART_BYTES [$PART] is not a number" ;; esac
command -v python3 > /dev/null || stop format "python3 is needed"
# gh >= 2.63.1: older `gh run download` could write outside -D from a crafted artifact zip (CVE-2024-54132)
GHV=$(gh --version 2>/dev/null | sed -n '1s/^gh version \([0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\).*/\1/p')
[ -n "$GHV" ] || stop gh "cannot read gh --version"
echo "$GHV" | awk -F. '{ exit !($1 > 2 || ($1 == 2 && ($2 > 63 || ($2 == 63 && $3 >= 1)))) }' \
	|| stop gh "gh $GHV is older than 2.63.1 (CVE-2024-54132 in gh run download)"
if command -v sha256sum > /dev/null; then sha(){ sha256sum < "$1" | cut -d' ' -f1; }
else sha(){ shasum -a 256 < "$1" | cut -d' ' -f1; }; fi
size(){ wc -c < "$1" | tr -d ' '; }

# ---- the token (mode 0600, ours, not a link)
TOK=${OTS_PUBLISH_TOKEN_FILE:-$HOME/.config/batman/ots-publish.token}
[ -f "$TOK" ] && [ ! -L "$TOK" ] || stop token "no token file $TOK (or it is a link)"
lsl=$(ls -ln "$TOK")
mode=$(printf '%s\n' "$lsl" | cut -c1-10)
[ "$mode" = "-rw-------" ] || stop token "$TOK must be mode 0600 (is $mode)"
[ "$(printf '%s\n' "$lsl" | awk '{print $3}')" = "$(id -u)" ] || stop token "$TOK is not owned by you"
GH_TOKEN=$(head -n 1 "$TOK")
[ -n "$GH_TOKEN" ] || stop token "$TOK is empty"
export GH_TOKEN

W=$(mktemp -d) || stop format "mktemp -d"   # GNU and BSD both honour $TMPDIR
trap 'rm -rf "$W"' EXIT
trap 'exit 130' INT TERM HUP
# gh with its answer in $W/out; a 5xx stops at once (never read as "not found" or "no")
G(){
	gh "$@" > "$W/out" 2> "$W/err"; r=$?
	if [ "$r" != 0 ] && grep -qE 'HTTP 5[0-9][0-9]|5[0-9][0-9] (Bad Gateway|Service Unavailable|Internal Server Error|Gateway Time)' "$W/err"; then
		stop api "gh $1 $2: $(tr '\n' ' ' < "$W/err" | cut -c1-200)"
	fi
	return "$r"
}
errline(){ tr '\n' ' ' < "$W/err" | cut -c1-200; }

# ---- 1. the run
# gh run view has no workflow path (its --json fields, gh 2.108.0 help: attempt conclusion createdAt databaseId
# displayTitle event headBranch headSha jobs name number startedAt status updatedAt url workflowDatabaseId
# workflowName); the path comes from gh workflow list (fields: id name path state) by the run's workflow id
G run view "$RUN" --repo "$B" --json headSha,event,headBranch,conclusion,attempt,workflowDatabaseId || stop run "gh run view: $(errline)"
cp "$W/out" "$W/runjson"
G workflow list --repo "$B" --all --limit 500 --json id,path || stop run "gh workflow list: $(errline)"
python3 -I - "$W/runjson" "$W/out" > "$W/run" << 'EOF' || stop run "gh run view / workflow list answered something unreadable"
import json, sys
r = json.load(open(sys.argv[1]))
paths = [w.get("path", "") for w in json.load(open(sys.argv[2])) if w.get("id") == r.get("workflowDatabaseId")]
r["path"] = paths[0] if len(paths) == 1 else ""
print(" ".join(str(r.get(k, "")) or "-" for k in ("headSha", "event", "headBranch", "path", "conclusion")))
EOF
read -r HEAD EV BR PATHW CONC < "$W/run"
[ "$EV" = workflow_dispatch ] || stop run "run $RUN is a $EV, not a workflow_dispatch"
[ "$BR" = main ] || stop run "run $RUN is on $BR, not main"
[ "$PATHW" = "$WF" ] || stop run "run $RUN is of workflow [$PATHW], not $WF"
[ "$CONC" = success ] || stop run "run $RUN concluded $CONC"
printf '%s' "$HEAD" | grep -qE '^[0-9a-f]{40}$' || stop run "headSha [$HEAD] is not a commit"

G run download "$RUN" --repo "$B" -n ots-images -D "$W/images" || stop download "ots-images: $(errline)"
G run download "$RUN" --repo "$B" -n ots-sbom -D "$W/sbom" || stop download "ots-sbom: $(errline)"
I=$W/images
for f in $LISTS; do [ -f "$I/$f" ] && [ ! -L "$I/$f" ] || stop format "$f missing from the artifact"; done

# ---- the four list files: format before anything reads them into the shell
[ "$(wc -l < "$I/images.source" | tr -d ' ')" = 1 ] && grep -qE '^set=ots-[0-9]+\.[0-9]+\.[0-9]+-s[0-9]+ run=[0-9]+ attempt=[0-9]+ commit=[0-9a-f]{40} runner=[A-Za-z0-9._/-]+ engine=[0-9]+\.[0-9]+\.[0-9]+ engine_sha256=[0-9a-f]{64}$' "$I/images.source" \
	|| stop format "images.source is not one well-formed line"
SET=$(sed 's/^set=\([^ ]*\) .*/\1/' "$I/images.source")
SRUN=$(sed 's/.* run=\([0-9]*\) .*/\1/' "$I/images.source")
SCOMMIT=$(sed 's/.* commit=\([0-9a-f]*\) .*/\1/' "$I/images.source")
[ "$SRUN" = "$RUN" ] || stop run "images.source names run $SRUN, not $RUN"
[ "$SCOMMIT" = "$HEAD" ] || stop run "images.source commit $SCOMMIT is not the run's headSha $HEAD"
grep -qE '^[0-9]+$' "$I/images.size" && [ "$(wc -l < "$I/images.size" | tr -d ' ')" = 1 ] || stop format "images.size is not one number"
[ -s "$I/images.sha256" ] && ! grep -vqE '^[0-9a-f]{64}  [a-z0-9][a-z0-9._-]*\.tar$' "$I/images.sha256" \
	|| stop format "images.sha256 has a malformed line"
[ -s "$I/images.tags" ] && ! grep -vqE '^[a-z0-9][a-z0-9._/-]*:[a-z0-9][a-z0-9._-]*$' "$I/images.tags" \
	|| stop format "images.tags has a malformed line"
cut -c67- "$I/images.sha256" > "$W/names"
LC_ALL=C sort -u "$W/names" | cmp -s - "$W/names" || stop format "images.sha256 is not sorted by name or repeats one"
tr '/:' '__' < "$I/images.tags" | sed 's/$/.tar/' | LC_ALL=C sort > "$W/tagnames"
cmp -s "$W/tagnames" "$W/names" || stop format "images.tags does not name the tars of images.sha256"
OTS_TAG=$(grep '^batman/ots:' "$I/images.tags")
[ "$(printf '%s\n' "$OTS_TAG" | grep -c .)" = 1 ] || stop format "images.tags does not have exactly one batman/ots tag"

# ---- every tar, and nothing else, matches images.sha256
( cd "$I" && ls ) | LC_ALL=C sort > "$W/have"
for f in $LISTS; do echo "$f"; done | LC_ALL=C sort > "$W/lists"
LC_ALL=C comm -23 "$W/have" "$W/lists" > "$W/tars"
cmp -s "$W/tars" "$W/names" || stop sha "the artifact's tars [$(tr '\n' ' ' < "$W/tars")] are not those of images.sha256"
while read -r h n; do
	[ -f "$I/$n" ] && [ ! -L "$I/$n" ] || stop sha "$n is not a plain file"
	[ "$(sha "$I/$n")" = "$h" ] || stop sha "$n does not match images.sha256"
done < "$I/images.sha256"

# ---- the SBOMs: one per tar, (name, batman:tar-sha256) = images.sha256, version = the set
python3 -I - "$W/sbom" "$I/images.sha256" "$SET" << 'EOF' || stop sbom "$(cat "$W/sbomerr" 2>/dev/null)"
import json, os, re, sys
d, lst, set_ = sys.argv[1:]
want = {}
for line in open(lst):
    h, n = line.rstrip("\n").split("  ")
    want[n] = h
got = {}
def bad(m):
    open(os.path.join(os.path.dirname(d), "sbomerr"), "w").write(m); sys.exit(1)
files = sorted(os.listdir(d))
for f in files:
    p = os.path.join(d, f)
    if not re.fullmatch(r"sbom-[a-z0-9][a-z0-9._-]*\.cdx\.json", f) or os.path.islink(p) or not os.path.isfile(p):
        bad("unexpected file %r in the SBOM artifact" % f)
    try:
        j = json.load(open(p, encoding="utf-8"))
        c = j["metadata"]["component"]
        h = [x["value"] for x in j["metadata"].get("properties", []) if x.get("name") == "batman:tar-sha256"]
    except (ValueError, KeyError, TypeError) as e:
        bad("%s is not a readable CycloneDX SBOM (%s)" % (f, e))
    if j.get("specVersion") != "1.6" or len(h) != 1 or c.get("version") != set_ or f != "sbom-" + str(c.get("name"))[:-4] + ".cdx.json":
        bad("%s: specVersion, name, version or batman:tar-sha256 wrong" % f)
    got[c["name"]] = h[0]
if got != want:
    bad("SBOMs name %s, images.sha256 names %s" % (sorted(got.items()), sorted(want.items())))
EOF
# ---- the attestations: every tar, the four list files, the three SBOMs
for f in $(cat "$W/names") $LISTS; do echo "$I/$f"; done > "$W/subjects"
for f in "$W"/sbom/*; do echo "$f"; done >> "$W/subjects"
while read -r f; do
	gh attestation verify "$f" --repo "$B" --signer-workflow "$B/$WF" --source-ref refs/heads/main \
		--source-digest "$HEAD" --deny-self-hosted-runners > /dev/null 2> "$W/err" \
		|| stop attest "$(basename "$f"): $(errline)"
done < "$W/subjects"
say "verified: run $RUN, commit $HEAD, $(grep -c . "$W/names") tars, 4 lists, $(find "$W/sbom" -type f | grep -c .) SBOMs attested"

# ---- 2. gzip (checked by decompressing), split what is over the part size
U=$W/up; mkdir "$U"
for f in $LISTS; do cp "$I/$f" "$U/$f"; done
while read -r h n; do
	gzip -n -9 -c "$I/$n" > "$U/$n.gz" || stop format "gzip $n"
	[ "$(gzip -dc "$U/$n.gz" | { if command -v sha256sum > /dev/null; then sha256sum; else shasum -a 256; fi; } | cut -d' ' -f1)" = "$h" ] \
		|| stop sha "$n.gz does not decompress to the tar"
	rm -f "$I/$n"
	if [ "$(size "$U/$n.gz")" -gt "$PART" ]; then
		( cd "$U" && split -b "$PART" "$n.gz" "$n.gz.split." ) || stop format "split $n.gz"
		k=0
		for p in $(cd "$U" && ls "$n.gz.split."* | LC_ALL=C sort); do
			[ "$k" -lt 100 ] || stop format "$n.gz needs more than 100 parts"
			mv "$U/$p" "$U/$n.gz.part$(printf '%02d' "$k")"; k=$((k + 1))
		done
		rm -f "$U/$n.gz"
	fi
done < "$I/images.sha256"
( cd "$U" && ls ) | LC_ALL=C sort > "$W/want"

# ---- 3. the Batman-P release named after the set
if G release view "$SET" --repo "$P" --json assets; then
	python3 -I - "$W/out" > "$W/assets" << 'EOF' || stop api "gh release view answered something unreadable"
import json, sys
for a in json.load(open(sys.argv[1]))["assets"]:
    print(a["name"], a["state"])
EOF
	grep -qx 'images.sha256 uploaded' "$W/assets" || stop release-differs "release $SET exists without an uploaded images.sha256; cannot tell it is this set"
	G release download "$SET" --repo "$P" -p images.sha256 -D "$W/rel" || stop api "gh release download: $(errline)"
	cmp -s "$W/rel/images.sha256" "$I/images.sha256" || stop release-differs "release $SET carries another images.sha256; nothing touched"
	while read -r n s; do
		[ "$s" = uploaded ] && continue
		grep -qxF "$n" "$W/want" || { say "left alone: $n ($s) is not one of this set's assets"; continue; }
		G release delete-asset "$SET" "$n" --repo "$P" -y || stop api "delete unfinished $n: $(errline)"
		say "deleted the unfinished asset $n ($s)"
	done < "$W/assets"
	awk '$2 == "uploaded" {print $1}' "$W/assets" | LC_ALL=C sort > "$W/done"
	LC_ALL=C comm -23 "$W/want" "$W/done" > "$W/todo"
else
	grep -q 'release not found' "$W/err" || stop api "gh release view: $(errline)"
	G release create "$SET" --repo "$P" --title "$SET" --latest=false \
		--notes "OTS image set $SET (Batman run $RUN, commit $HEAD). Published by scripts/ots-images-publish.sh." \
		"$U/images.sha256" || stop api "gh release create: $(errline)"
	say "created release $SET"
	grep -vx images.sha256 "$W/want" > "$W/todo"
fi
if [ -s "$W/todo" ]; then
	set --; while read -r n; do set -- "$@" "$U/$n"; done < "$W/todo"
	G release upload "$SET" --repo "$P" "$@" || stop api "gh release upload: $(errline)"
	say "uploaded $(grep -c . "$W/todo") asset(s): $(tr '\n' ' ' < "$W/todo")"
else
	say "nothing to upload"
fi
# read back: every asset of this set is there and uploaded; what went up now has our size
G release view "$SET" --repo "$P" --json assets || stop api "gh release view (read back): $(errline)"
python3 -I - "$W/out" "$W/want" "$W/todo" "$U" << 'EOF' || stop api "read back: $(cat "$W/rb" 2>/dev/null)"
import json, os, sys
out, want, todo, u = sys.argv[1:]
have = {a["name"]: a for a in json.load(open(out))["assets"]}
msg = []
for n in open(want).read().split():
    a = have.get(n)
    if not a or a["state"] != "uploaded":
        msg.append("%s not uploaded" % n)
for n in open(todo).read().split():
    a = have.get(n)
    if a and a.get("size") != os.path.getsize(os.path.join(u, n)):
        msg.append("%s size %s, ours %d" % (n, a.get("size"), os.path.getsize(os.path.join(u, n))))
if msg:
    open(os.path.join(os.path.dirname(u), "rb"), "w").write("; ".join(msg)); sys.exit(1)
EOF

# ---- 4. what the owner commits to Batman-P, and what PR② carries
D=$OUT/ots/$SET
[ ! -e "$D" ] || [ -z "$(ls -A "$D" 2>/dev/null)" ] || stop format "$D is not empty"
mkdir -p "$D" "$OUT/pr2" || stop format "cannot write $OUT"
for f in $LISTS; do cp "$I/$f" "$D/$f"; cp "$I/$f" "$OUT/pr2/$f"; done
cp "$W"/sbom/* "$D/"
printf 'IMAGE %s\n# PR②: deploy/ots/images.* = the four files here; the batman/ots tag in deploy/ots/ots.manifest and deploy/ots/profile.yaml becomes the one above\n' "$OTS_TAG" > "$OUT/pr2/tag.txt"
say "for Batman-P (commit as yourself): $D"
say "for PR②: $OUT/pr2 (new OTS tag $OTS_TAG)"
say "done $SET"
