#!/bin/bash
# release-sign-405.sh (RS) — scripts/release-sign.sh against design 405-signed-boot-design-v3.md §2.7, trace
# docs/design/405-trace.md §12 rows R1-R11, R17 (R12-R16 see the end). Written before the tool.
#
# Every case builds a fresh fixture (tests/405/rs_fixture.py: firmware + Batman git repos with origin/main, the five
# attested files, keys, params) with ONE thing changed, runs the tool, and wants the refusal to name the row. Then the
# NEGATIVE CONTROL: the same run with only that row's check removed (scripts/lib/release_sign.py CHECKS / ATT_PREDS,
# replaced in this process only, never in the tool) must no longer be refused for that row — it signs, or stops at a
# later row it reaches only because this one is gone (reported as "nc→Rn").
# gh is tests/405/rs-fake-gh.py over the real probe attestation, placed in $HOME/.batman-release/bin (#405 B: the tool
# takes gh from its fixed PATH): what the real service enforces and the fake does not
# is listed in that file — these cases prove release-sign checks the fields itself.
#
#   FW_SRC=<firmware checkout with scripts/check-boot-img-405.sh, check-release-key-gate.sh>  PYTHON=<python with
#   cbor2, cryptography, ecdsa>  tests/405/release-sign-405.sh
set -u
BM=$(cd "$(dirname "$0")/../.." && pwd); PY=${PYTHON:-python3}; FWSRC=${FW_SRC:-}
PY=$(command -v "$PY") || { echo "BAD  no $PY"; exit 1; }   # absolute: the tool runs under env -i with a fixed PATH
TOOL=$BM/scripts/release-sign.sh; LIB=$BM/scripts/lib
pass=0; bad=0
fin(){ echo "RS $pass passed, $bad failed"; [ $bad = 0 ] && [ $pass -gt 0 ]; exit $?; }
[ -n "$FWSRC" ] && [ -f "$FWSRC/scripts/check-boot-img-405.sh" ] && [ -f "$FWSRC/scripts/check-release-key-gate.sh" ] \
	|| { echo "BAD  FW_SRC must name a firmware checkout with the two gates"; bad=1; fin; }
for t in git mksquashfs unsquashfs mkfs.fat mcopy mdir openssl xxd sha256sum; do
	command -v $t >/dev/null || { echo "BAD  tool $t missing"; bad=$((bad+1)); }; done
$PY -c 'import cbor2, cryptography, ecdsa' 2>/dev/null || { echo "BAD  $PY lacks cbor2 / cryptography / ecdsa"; bad=$((bad+1)); }
[ $bad = 0 ] || fin
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
# #405 B: the tool runs as on the signing computer — a copy of scripts/ whose files equal the fixture's Batman pin
# (R0), HOME=$T/home with the store $HOME/.batman-release (its bin/ first on the tool's PATH: the fake gh), the
# records a git clone of a bare records.git (fixture records=git)
STORE=$T/home/.batman-release; TOOLD=$T/tool

# fx [knob=value ...] — a fresh fixture in $T/w; its fx.json as shell variables X_<name>
fx(){ $PY "$BM/tests/405/rs_fixture.py" "$T/w" "$FWSRC" records=git tool_in_pin=1 "$@" > "$T/fx.err" 2>&1 || { cat "$T/fx.err"; return 1; }
	eval "$($PY -c 'import json,shlex,sys; d=json.load(open(sys.argv[1])); print("\n".join("X_%s=%s" % (k, shlex.quote(str(v))) for k, v in d.items()))' "$T/w/fx.json")"
	rm -rf "$TOOLD" "$T/home"; mkdir -p "$TOOLD/scripts" "$STORE/bin"; chmod 700 "$STORE"
	cp "$BM/scripts/release-sign.sh" "$TOOLD/scripts/"; cp "$X_params" "$TOOLD/scripts/release-sign.params"
	cp -r "$BM/scripts/lib" "$TOOLD/scripts/lib"; rm -rf "$TOOLD/scripts/lib/__pycache__"
	printf '#!/bin/sh\nexec %s "$@"\n' "$PY" > "$STORE/python"; chmod 755 "$STORE/python"
	ln -s "$(dirname "$(dirname "$PY")")" "$STORE/venv"   # the wrapper runs $STORE/venv/bin/python (#405 B RW)
	chmod -R go-w "$TOOLD"   # a tree on a Windows drive shows 0777 in WSL; the wrapper's audit (B-E1) refuses that
	COMMIT=$X_C; FIRST=1; STDIN="sign $X_version"; EXTRA=(); export RS_ATT=$X_att RS_GH_LOG=$T/gh.log; unset RS_ATT_LIST; : > "$T/gh.log"; }
# att k=v ... — change fields of the good attestation (RS_ATT)
att(){ $PY - "$X_att" "$@" <<'EOF'
import json, sys
p = sys.argv[1]; d = json.load(open(p))
for kv in sys.argv[2:]:
    k, v = kv.split("=", 1); d[k] = v
json.dump(d, open(p, "w"))
EOF
}
# seed <prev version> <fw commit> <feed commit> [eeprom lines ;-separated] — one earlier signing in log + records,
# its manifest signed by the harness signer (T -> K_test) with that version
seed(){ $PY - "$T/w" "$1" "$2" "$3" "${4:-1790164934 e60abc25945403e3337025582c09846647b4bbabc57d59b126dd7f389f2ff22c}" <<'EOF'
import io, json, os, pathlib, sys, tarfile
sys.path.insert(0, os.path.join(os.environ["BM"], "tests/tools/peer"))
import subprocess
import signrel
w, ver, fw, feed, ee = pathlib.Path(sys.argv[1]), *sys.argv[2:]
d = w / "prev"; d.mkdir(exist_ok=True)
p = d / "p.tar.gz"
with tarfile.open(p, "w:gz") as tf:
    for n, data in [("SHA256SUMS", b"0" * 64 + b"  root.squashfs\n"), ("metadata", ("board=ekh-bcm2711\nrelease=%s\n" % ver).encode())]:
        ti = tarfile.TarInfo(n); ti.size = len(data); tf.addfile(ti, io.BytesIO(data))
a = signrel.parse([str(p), "--board", "ekh-bcm2711"]); a.allow_no_key = True
_e, _s, m, _f = signrel.build(a)
rd = w / "records" / "releases" / ver; rd.mkdir(parents=True)
(rd / "manifest.cbor").write_bytes(m)
(rd / "eeprom-verified").write_text("".join(l + "\n" for l in ee.split(";") if l))
(rd / "release-root.pub").write_text(signrel.pub("T").hex() + "\n")
e = {"version": ver, "board": "ekh-bcm2711", "fw": fw, "feed": feed, "run": "4000", "attempt": "1", "sha256": {},
     "boot_key": "dev:x", "root": "x", "time": "2026-12-01T00:00:00Z"}
line = json.dumps(e, sort_keys=True) + "\n"
open(w / "records" / "sign-records.jsonl", "a").write(line)
open(w / "sign.log", "a").write(line)
EOF
	rpush "seed $1"; FIRST=0; }
# rpush <msg> — commit and push the records clone (what the owner does after a signing, #405 B)
rpush(){ git -C "$X_records" add -A && git -C "$X_records" -c user.name=rs -c user.email=rs@invalid commit -qm "$1" \
	&& git -C "$X_records" push -q origin HEAD >/dev/null 2>&1 || echo "rpush failed" >&2; }
export BM
# mkgh — the fake gh with this case's attestation knobs baked in (the tool runs under env -i)
mkgh(){ { printf '#!/bin/sh\n'; for v in RS_ATT RS_GH_LOG RS_ATT_LIST RS_GH_FAIL; do eval "x=\${$v:-}"; [ -n "$x" ] && printf "%s='%s' " $v "$x"; done
	  printf 'exec %s %s "$@"\n' "$PY" "$BM/tests/405/rs-fake-gh.py"; } > "$STORE/bin/gh"; chmod 755 "$STORE/bin/gh"; }
# go [ROW] — run the tool (ROW: with that check removed, in this process only); sets RC, OUT
go(){ local args=(--run 4242 --attempt 1 --commit "$COMMIT" --fw "$X_fw" --batman "$X_bm" --artifacts "$X_art"
		--records "$X_records" --log "$X_log" --params "$X_params" --endorsement "$X_keys/E.cbor"
		--boot-pubkey "$X_keys/dev.pub" --signer test --out "$T/w/out")
	[ "$FIRST" = 1 ] && args+=(--first-start "$X_c0")
	args+=("${EXTRA[@]}")
	mkgh
	if [ -n "${1:-}" ]; then   # ROW: one or more checks (space-separated) whose refusal is dropped
		OUT=$(printf '%s\n' "$STDIN" | HOME=$T/home PATH="$STORE/bin:$PATH" $PY -c '
import sys; sys.path.insert(0, sys.argv[1]); import release_sign as r
for row in sys.argv[2].split():
    if row in r.ATT_PREDS: r.ATT_PREDS[row] = lambda c, a, f: True
    else:
        orig = r.CHECKS[row]
        def swallowed(c, orig=orig):
            try:
                orig(c)
            except r.Refuse as x:  # this check still runs and keeps its state; only its refusal is dropped
                print("nc: dropped refusal %s" % x, file=sys.stderr)
        r.CHECKS[row] = swallowed
sys.exit(r.main(sys.argv[3:]))' "$TOOLD/scripts/lib" "$1" "${args[@]}" 2>&1); RC=$?
	else
		OUT=$(printf '%s\n' "$STDIN" | HOME=$T/home PATH="$STORE/bin:$PATH" sh "$TOOLD/scripts/release-sign.sh" "${args[@]}" 2>&1); RC=$?
	fi; }
ok(){ pass=$((pass+1)); echo "ok   $*"; }
no(){ bad=$((bad+1)); echo "BAD  $*"; }
# refused <name> <row word e.g. R3> <check to remove for the NC, or -> — after the fixture is set up
refused(){ local name=$1 row=$2 chk=$3
	go; if [ $RC = 1 ] && grep -q "REFUSE $row:" <<< "$OUT"; then :; else no "$name — want REFUSE $row, got rc $RC: $(tail -2 <<< "$OUT" | tr '\n' '|')"; return; fi
	[ -e "$T/w/out/$X_version/manifest.cbor" ] && { no "$name — refused but wrote a manifest"; return; }
	[ "$chk" = - ] && { ok "$name"; return; }
	rm -rf "$T/w/out"; go "$chk"
	local other; other=$(grep -o 'REFUSE R[0-9]*' <<< "$OUT" | head -1 | cut -c8-)
	if [ $RC = 0 ]; then ok "$name (nc: signs without $chk)"
	elif [ $RC = 1 ] && [ -n "$other" ] && [ "$other" != "$row" ]; then ok "$name (nc: without $chk, reaches $other)"
	else no "$name — negative control without $chk: rc $RC: $(tail -1 <<< "$OUT")"; fi; }

# ================= the good release =================
if fx; then
	go
	if [ $RC = 0 ] && [ -s "$T/w/out/$X_version/manifest.cbor" ]; then ok "G0 a good first release signs (rc 0)"
	else no "G0 a good first release signs — rc $RC: $(tail -3 <<< "$OUT" | tr '\n' '|')"; fi
	if [ -s "$T/w/out/$X_version/manifest.cbor" ]; then
		v=$(cd "$BM/tests/tools/peer" && $PY signrel.py --verify "$T/w/out/$X_version/manifest.cbor" --board ekh-bcm2711 2>&1)
		grep -q "VERIFY ok version=$X_version" <<< "$v" && ok "G1 the manifest verifies under T (signrel's own parse)" || no "G1 signrel --verify: $v"
		f=$($PY -c 'import cbor2,sys; m=cbor2.loads(open(sys.argv[1],"rb").read()); e,s=cbor2.loads(m[5]); p=cbor2.loads(cbor2.loads(s).value[2]); print(p[8][0].hex(), p[9], p[3])' "$T/w/out/$X_version/manifest.cbor")
		k8=$(printf 'boot_ramdisk=1\n' | sha256sum | cut -d' ' -f1); k9=$(( $(stat -c %s "$X_art/boot.img") + $(stat -c %s "$X_art/boot.sig") ))
		[ "$f" = "$k8 $k9 $(stat -c %s "$X_art/payload.tar.gz")" ] && ok "G2 S key 8 = [K8], key 9 = boot.img + boot.sig, key 3 = payload size" || no "G2 S fields: $f (want $k8 $k9 …)"
		[ "$(tail -1 "$X_log")" = "$(tail -1 "$X_records/sign-records.jsonl")" ] && grep -q "\"version\": \"$X_version\"" "$X_log" \
			&& ok "G3 the log and the private records got the same new line" || no "G3 log / records lines differ or missing"
		for f in manifest.cbor eeprom-verified release-root.pub record.json attestation-payload.tar.gz.json attestation-kernel.config.json \
				sbom.cdx.json attestation-sbom.cdx.json.json; do
			[ -s "$X_records/releases/$X_version/$f" ] || { no "G4 records/releases/<v>/$f missing"; f=x; break; }; done
		[ "$f" != x ] && ok "G4 the release's record dir holds manifest, eeprom list, root, record, attestations, the SBOM (#108)"
		grep -q '"boot_key": "dev:' "$X_log" && ok "G5 the record names the boot key as dev (R17)" || no "G5 boot_key not dev in the record"
		n=$(grep -c -- "--source-digest $X_C --source-ref refs/heads/main --signer-workflow winson3QQ/firmware/.github/workflows/release-build.yml --deny-self-hosted-runners --format json" "$T/gh.log")
		[ "$n" = 6 ] && ok "G6 gh is asked once per file (six with the SBOM, #108), with --repo, --source-digest, --source-ref, --signer-workflow, --deny-self-hosted-runners" || no "G6 gh flags on $n of 6 calls: $(head -1 "$T/gh.log")"
		rpush "G0 signed"; rm -rf "$T/w/out"; go; [ $RC = 1 ] && grep -q "REFUSE R1:" <<< "$OUT" && ok "G7 signing the same run again: refused (the log now exists, --first-start given)" || no "G7 second run: rc $RC $(tail -1 <<< "$OUT")"
	fi
	# a second release after the first: seed it, sign the next build
fi
if fx n=2; then seed "2.0.3-rel.1+${X_feed:0:7}.fw${X_c0:0:7}" "$X_c0" "$X_feed"; go
	[ $RC = 0 ] && ok "G8 a release after a recorded one signs (start = the log's last firmware commit)" || no "G8 second release: rc $RC $(tail -2 <<< "$OUT" | tr '\n' '|')"
fi
# ================= R1 =================
fx && { COMMIT=$X_c1; refused "R1a the commit is not origin/main" R1 r1_main; }
fx && { FIRST=0; refused "R1b no signing log and no --first-start" R1 r1_start; }
fx && { EXTRA=(--first-start "$X_s1"); FIRST=0; refused "R1c the start is not an ancestor (history rewritten)" R1 r1_start; }
fx n=2 && { seed "2.0.3-rel.1+${X_feed:0:7}.fw${X_c0:0:7}" "$X_c0" "$X_feed"; sed -i 's/"run": "4000"/"run": "4001"/' "$X_log"
	refused "R1d the log's last entry is not the private records' last" R1 "records r1_start"; }
fx n=2 && { seed "2.0.3-rel.1+${X_feed:0:7}.fw${X_c1:0:7}" "$X_c0" "$X_feed"; refused "R1e the previous S's fw7 is not the log's start" R1 "r1_start r1_prev"; }
# #405 B F-b: the local log is a cache of the records' jsonl — a lost log is rebuilt, not a refusal (was: REFUSE R1)
fx n=2 && { seed "2.0.3-rel.1+${X_feed:0:7}.fw${X_c0:0:7}" "$X_c0" "$X_feed"; rm "$X_log"; FIRST=0; go
	[ $RC = 0 ] && grep -q "rebuilt from the records" <<< "$OUT" && [ "$(head -1 "$X_log")" = "$(head -1 "$X_records/sign-records.jsonl")" ] \
		&& ok "R1f the log is gone while the records list signings: rebuilt from the records, signs" || no "R1f rc $RC $(tail -2 <<< "$OUT" | tr '\n' '|')"; }
fx n=2 && { seed "2.0.3-rel.1+${X_feed:0:7}.fw${X_c0:0:7}" "$X_c0" "$X_feed"; sed -i "s/\"fw\": \"$X_c0\"/\"fw\": \"$X_c1\"/" "$X_log" "$X_records/sign-records.jsonl"; rpush "R1g"
	refused "R1g the start moved forward in both log and records (prev S still says c0)" R1 "r1_start r1_prev"; }
fx && { STDIN="sign 2.0.3-rel.9"; refused "R1h the owner does not type the confirmation" R1 r1_confirm; }
# ================= R2-R6 (fake gh: the fields, never the signatures) =================
fx && { att sourceRepositoryDigest=$X_c1; refused "R2 the attestation is for another commit" R2 R2; }
fx && { att sourceRepositoryRef=refs/heads/probe/405-attestation; refused "R3a built from a branch, not main" R3 R3; }
fx && { att buildTrigger=push; refused "R3b triggered by push (the probe sample), not workflow_dispatch" R3 R3; }
fx && { att buildConfigURI=https://github.com/winson3QQ/firmware/.github/workflows/build-release.yml@refs/heads/main; refused "R3c another workflow as the build config" R3 R3; }
fx && { att buildSignerURI=https://github.com/winson3QQ/firmware/.github/workflows/attest-probe.yml@refs/heads/main; refused "R3d another workflow as the signer" R3 R3; }
fx && { att runnerEnvironment=self-hosted; refused "R4 a self-hosted runner" R4 R4; }
fx && { att runInvocationURI=https://github.com/winson3QQ/firmware/actions/runs/4243/attempts/1; refused "R5a another run" R5 R5; }
fx && { att runInvocationURI=https://github.com/winson3QQ/firmware/actions/runs/4242/attempts/2; refused "R5b another attempt" R5 R5; }
fx && { att subject_sha256=$(printf x | sha256sum | cut -d' ' -f1); refused "R6 the file is not the attested subject (one byte)" R6 R6; }
fx && { $PY - "$X_att" "$X_c1" "$T/list.json" <<'EOF'
import json, sys
a = json.load(open(sys.argv[1])); b = dict(a, sourceRepositoryRef="refs/heads/side"); c = dict(a, sourceRepositoryDigest=sys.argv[2])
json.dump([b, c], open(sys.argv[3], "w"))
EOF
	export RS_ATT_LIST=$T/list.json; refused "R2-6 two attestations: one has the commit, the other main — no single one has both" R2 R2; }
fx && { export RS_GH_FAIL=kernel.config; refused "R2 gh finds no attestation for one file" R2 -; unset RS_GH_FAIL; }
# ================= R7 =================
fx payload_extra=pieeprom.upd && refused "R7a a sixth member in payload.tar.gz" R7 r7
fx sums_bad=1 && refused "R7b SHA256SUMS does not match a member" R7 r7
fx payload_bootimg=other && refused "R7c the payload's boot.img is not the attested boot.img" R7 r7
# ================= R8 =================
fx feed_on=side && refused "R8a the Batman pin is a commit not on Batman main" R8 r8
fx feed_on=short && refused "R8b the Batman pin is not 40 hex" R8 -
# ================= R9 =================
fx channel=wsl && refused "R9a channel wsl" R9 r9
fx dirty=1 && refused "R9b a dirty build" R9 r9
fx bench=T && refused "R9c a bench build (trusts T)" R9 r9
fx wbox=x1 && refused "R9d a wbox variant" R9 r9
fx feed7=0000000 && refused "R9e the stamp's feed commit is not the pin" R9 r9
fx fw7=0000000 && refused "R9f the stamp's firmware commit is not the signed commit" R9 r9
# ================= R10 =================
fx n=1 && { seed "2.0.3-rel.1+${X_feed:0:7}.fw${X_c0:0:7}" "$X_c0" "$X_feed"; refused "R10a the same version as the last signed" R10 r10; }
fx n=1 && { seed "2.0.3-rel.2+${X_feed:0:7}.fw${X_c0:0:7}" "$X_c0" "$X_feed"; refused "R10b an older version than the last signed" R10 r10; }
# ================= R11 =================
fx boot_extra=cmdline.txt && refused "R11a boot.img carries cmdline.txt (gate G3)" R11 r11_boot_gate
fx boot_sign_other=1 && refused "R11b boot.sig made by another key (gate G1)" R11 r11_boot_gate
fx kconfig_panic=0 && refused "R11c the kernel's PANIC_TIMEOUT is not 1 (gate G7)" R11 r11_boot_gate
fx feed_root=other && refused "R11d the image root is not the root the feed pins (key gate)" R11 r11_key_gate
fx n=2 && { seed "2.0.3-rel.1+${X_feed:0:7}.fw${X_c0:0:7}" "$X_c0" "$X_feed" "1790164934 e60abc25945403e3337025582c09846647b4bbabc57d59b126dd7f389f2ff22c;1700000000 $(printf 'old' | sha256sum | cut -d' ' -f1)"
	refused "R11e eeprom-verified drops a bootloader the last release accepted" R11 r11_eeprom; }
fx n=2 && { seed "2.0.3-rel.1+${X_feed:0:7}.fw${X_c0:0:7}" "$X_c0" "$X_feed" "1790164934 e60abc25945403e3337025582c09846647b4bbabc57d59b126dd7f389f2ff22c;1700000000 $(printf 'old' | sha256sum | cut -d' ' -f1)"
	EXTRA=(--allow-eeprom-drop); go; [ $RC = 0 ] && grep -q "1700000000" <<< "$OUT" && ok "R11f --allow-eeprom-drop signs and prints the dropped timestamp" || no "R11f rc $RC $(tail -1 <<< "$OUT")"; }
fx wf_uses=tag && refused "R11g a uses: on a tag, not a 40-hex commit" R11 r11_workflows
fx wf_cache=1 && refused "R11h actions/cache on the release path" R11 r11_workflows
fx wf_coe=1 && refused "R11i continue-on-error on the release path" R11 r11_workflows
fx wf_curl=1 && refused "R11j a tool fetched by curl on the release path" R11 r11_workflows
fx wf_on=push && refused "R11k release-build.yml triggered by push" R11 r11_workflows
fx wf_cache=guarded && { go; [ $RC = 0 ] && ok "R11l a cache step guarded by !inputs.release (build-firmware.yml's form) is allowed" || no "R11l guarded cache refused: $(tail -1 <<< "$OUT")"; }
fx wf_refcheck=0 && refused "R13a release-build.yml does not check refs/heads/main" R11 r11_workflows
fx wf_release=0 && refused "R13b release-build.yml does not call the build with release: true" R11 r11_workflows
fx wf_input=1 && refused "R14 release-build.yml takes a workflow input (the version must come from git)" R11 r11_workflows
# the same lint as a CLI (the firmware CI runs it on its tree)
fx && { L=$($PY "$LIB/release_sign.py" --lint-workflows "$X_fw" 2>&1); [ $? = 0 ] && grep -q "release-lint: ok" <<< "$L" && ok "L1 --lint-workflows on a clean tree: ok" || no "L1 $L"; }
fx wf_curl=1 && { L=$($PY "$LIB/release_sign.py" --lint-workflows "$X_fw" 2>&1); [ $? = 1 ] && grep -q "fetches by URL" <<< "$L" && ok "L2 --lint-workflows on a tree with curl: rc 1, named" || no "L2 $L"; }
fx && { L=$($PY "$LIB/release_sign.py" --lint-workflows "$T/nowhere" 2>&1); [ $? = 1 ] && ok "L3 --lint-workflows on a tree without the workflows: rc 1 (never clean)" || no "L3 $L"; }
# ================= R17 =================
fx && { printf '# empty\n' > "$X_params"; refused "R17a the boot key is not in the params (the default params: none)" R17 r17; }
fx root=other && refused "R17b dev boot key under a root the params do not allow it with" R17 r17
fx && { printf 'boot-key prod %064d\n' 0 >> "$X_params"; refused "R17c dev boot key once a production key exists" R17 r17; }
# ================= R18 (#108): the SBOM, JSON only =================
. "$BM/tests/405/rs-r18-108.inc.sh"
# ================= nothing to check =================
fx && { rm "$X_art/kernel.config"; go; [ $RC = 2 ] && ! [ -e "$T/w/out/$X_version/manifest.cbor" ] && ok "N1 a missing artifact: rc 2, nothing signed" || no "N1 rc $RC"; }
fx && { go_params=$X_params; X_params=$T/none; go; [ $RC = 2 ] && ok "N2 a missing params file: rc 2" || no "N2 rc $RC"; X_params=$go_params; }
fx && { $PY -c 'import sys; sys.path.insert(0, sys.argv[1]); import release_sign as r; sys.exit(0 if r.read_params(__import__("pathlib").Path(sys.argv[2]))["boot-key"] == {} else 1)' "$LIB" "$BM/scripts/release-sign.params" \
	&& ok "N3 the committed params file lists no boot key (the default is refusal)" || no "N3 scripts/release-sign.params lists a boot key or does not parse"; }
fx && { $PY -c 'import sys; sys.path.insert(0, sys.argv[1]); import release_sign as r; sys.exit(0 if r.TestSigner().pub65().hex() == open(sys.argv[2]).read().strip() else 1)' "$LIB" "$BM/tests/keys/K_test.pub" \
	&& ok "N4 --signer test is K_test (tests/keys/K_test.pub)" || no "N4 the test signer is not K_test"; }
# not here: R12 (YubiKey touch, the owner in person), R13-R15 (the firmware workflow PR), R16 (the rehearsal K retired
# with its root), the real gh against a release run's attestation (A12: the first release-build.yml run)
fin
