# shellcheck shell=bash
# rs-r18-108.inc.sh — sourced by release-sign-405.sh: #108 RS-R18 and the sixth file (trace docs/design/108-trace.md
# section 5, rows RS-*). Uses fx, go, refused, ok, no, $PY, $LIB, $T, $X_* from the caller. Written before the code.

# sbomx '<python: b = the bytes, d = the parsed dict, dump(d) = canonical bytes; set b>' — rewrite art/sbom.cdx.json
# (the fake gh attests whatever bytes are there, so R2-R6 still pass and only R18 can refuse)
sbomx(){ $PY -c '
import json, sys
p = sys.argv[1]; b = open(p, "rb").read(); d = json.loads(b)
def dump(x): return (json.dumps(x, sort_keys=True, separators=(",", ":")) + "\n").encode()
exec(sys.argv[2])
open(p, "wb").write(b)' "$X_art/sbom.cdx.json" "$1"; }

# RS-REC1 / RS-REC2: what record() keeps
if fx; then go
	if [ $RC = 0 ]; then
		R=$X_records/releases/$X_version
		cmp -s "$X_art/sbom.cdx.json" "$R/sbom.cdx.json" && ok "RS-REC1 records/releases/<v>/sbom.cdx.json is the signed SBOM, byte for byte" \
			|| no "RS-REC1 the recorded SBOM is missing or differs"
		s=$(sha256sum < "$X_art/sbom.cdx.json" | cut -c1-64); n=0
		for f in "$R/record.json" "$X_records/sign-records.jsonl" "$X_log"; do
			$PY -c 'import json,sys; l=open(sys.argv[1]).read().splitlines()[-1]; sys.exit(0 if json.loads(l)["sha256"].get("sbom.cdx.json")==sys.argv[2] else 1)' "$f" "$s" && n=$((n+1)); done
		[ $n = 3 ] && ok "RS-REC2 record.json, sign-records.jsonl and the log carry sha256[sbom.cdx.json]" || no "RS-REC2 the sbom key is in $n of 3 records"
	else no "RS-REC1/2 the good release did not sign: rc $RC $(tail -1 <<< "$OUT")"; fi
fi
# RS-R18-missing: a build from before #108 has five files
fx sbom=none && { go; [ $RC = 2 ] && ! [ -e "$T/w/out/$X_version/manifest.cbor" ] && grep -q "sbom.cdx.json" <<< "$OUT" \
	&& ok "RS-R18-missing no sbom.cdx.json: rc 2, the file named, nothing signed" || no "RS-R18-missing rc $RC $(tail -1 <<< "$OUT")"; }
# RS-R18-rootfs / -boot / -ver / -tool
fx && { sbomx 'd["metadata"]["component"]["hashes"][0]["content"] = "0" * 64; b = dump(d)'; refused "RS-R18-rootfs the SBOM names another rootfs" R18 r18; }
fx && { sbomx 'd["metadata"]["component"]["components"][0]["hashes"][0]["content"] = "0" * 64; b = dump(d)'; refused "RS-R18-boot the SBOM names another boot.img" R18 r18; }
fx && { sbomx 'c = d["metadata"]["component"]["components"]; c.append(dict(c[0])); b = dump(d)'; refused "RS-R18-boot two boot.img children" R18 r18; }
fx && { sbomx 'd["metadata"]["component"]["components"] = []; b = dump(d)'; refused "RS-R18-boot no boot.img child" R18 r18; }
fx && { sbomx 'd["metadata"]["component"]["version"] = "2.0.3-rel.9+0000000.fw0000000"; b = dump(d)'; refused "RS-R18-ver the SBOM's version is not the stamp's" R18 r18; }
fx && { sbomx 'd["metadata"]["tools"]["components"][0]["version"] = "f" * 40; b = dump(d)'; refused "RS-R18-tool the generator commit is not the R8 pin" R18 r18; }
fx && { sbomx 't = d["metadata"]["tools"]["components"]; t.append(dict(t[0])); b = dump(d)'; refused "RS-R18-tool two image_sbom.py tools" R18 r18; }
# RS-R18-json: the strict reading
fx && { sbomx 'd["metadata"]["component"]["hashes"].append({"alg": "SHA-256", "content": "0" * 64}); b = dump(d)'; refused "RS-R18-json two SHA-256 on the rootfs" R18 r18; }
fx && { sbomx 'b = b.replace(b"\"bomFormat\":\"CycloneDX\"", b"\"bomFormat\":\"CycloneDX\",\"bomFormat\":\"CycloneDX\"", 1)'; refused "RS-R18-json a duplicate key" R18 r18; }
fx && { sbomx 'b = b.replace(b"\"specVersion\":\"1.6\"", b"\"specVersion\":\"1.6\",\"x\":NaN", 1)'; refused "RS-R18-json NaN" R18 r18; }
fx && { sbomx 'b = b.replace(b"\"specVersion\":\"1.6\"", b"\"specVersion\":\"1.6\",\"x\":-Infinity", 1)'; refused "RS-R18-json Infinity" R18 r18; }
fx && { sbomx 'b = b.decode().encode("utf-16")'; refused "RS-R18-json UTF-16" R18 r18; }
fx && { sbomx 'b = b.replace(b"dropbear", b"drop\xffbear", 1)'; refused "RS-R18-json invalid UTF-8" R18 r18; }
fx && { sbomx 'b = b[:-2] + b",\"deep\":" + b"[" * 65 + b"]" * 65 + b"}\n"'; refused "RS-R18-json nesting deeper than 64" R18 r18; }
# over 16 MB the bytes are never kept, so record() refuses too: removing r18 alone must still sign nothing and write
# no record (the second guard); the main baseline, which signed it, is this case's negative control
fx && { sbomx 'b = b[:-2] + b",\"pad\":\"" + b"x" * (16 << 20) + b"\"}\n"'; refused "RS-R18-json larger than 16 MB" R18 -
	rm -rf "$T/w/out"; go r18
	[ $RC = 1 ] && grep -q "REFUSE R18:" <<< "$OUT" && ! [ -e "$T/w/out/$X_version/manifest.cbor" ] && ! [ -e "$X_records/releases/$X_version" ] \
		&& ok "RS-R18-json over 16 MB without r18: record() refuses before writing anything" || no "RS-R18-json over 16 MB without r18: rc $RC $(tail -1 <<< "$OUT")"; }
fx && { sbomx 'b = b[:-2] + b",\"n\":" + b"9" * 5000 + b"}\n"'; refused "RS-R18-json a 5000-digit number" R18 r18; }
fx && { sbomx 'd["specVersion"] = "1.5"; b = dump(d)'; refused "RS-R18-json specVersion is not 1.6" R18 r18; }
fx && { sbomx 'd["bomFormat"] = "SPDX"; b = dump(d)'; refused "RS-R18-json not CycloneDX" R18 r18; }
# RS-order: R18 runs before the owner's confirmation (a bad SBOM is named; the owner is never asked)
fx && { sbomx 'd["metadata"]["component"]["version"] = "x"; b = dump(d)'; STDIN="no"; go
	[ $RC = 1 ] && grep -q "REFUSE R18:" <<< "$OUT" && ok "RS-order a bad SBOM is refused before the owner's confirmation" || no "RS-order rc $RC $(tail -1 <<< "$OUT")"; }
# RS-R18-bytes: the file is replaced after the checks; record() must keep the bytes that were checked
fx && { orig=$(sha256sum < "$X_art/sbom.cdx.json" | cut -c1-64)
	args=(--run 4242 --attempt 1 --commit "$COMMIT" --fw "$X_fw" --batman "$X_bm" --artifacts "$X_art" --records "$X_records"
		--log "$X_log" --params "$X_params" --endorsement "$X_keys/E.cbor" --boot-pubkey "$X_keys/dev.pub" --signer test
		--out "$T/w/out" --first-start "$X_c0")
	mkgh; OUT=$(printf '%s\n' "$STDIN" | HOME=$T/home PATH="$STORE/bin:$PATH" $PY -c '
import sys; sys.path.insert(0, sys.argv[1]); import release_sign as r
orig = r.CHECKS["r1_confirm"]
def swap(c, orig=orig):
    orig(c)
    open(sys.argv[2], "wb").write(b"{\"swapped\": true}\n")
r.CHECKS["r1_confirm"] = swap
sys.exit(r.main(sys.argv[3:]))' "$TOOLD/scripts/lib" "$X_art/sbom.cdx.json" "${args[@]}" 2>&1); RC=$?
	got=$(sha256sum < "$X_records/releases/$X_version/sbom.cdx.json" 2>/dev/null | cut -c1-64)
	[ $RC = 0 ] && [ "$got" = "$orig" ] && ok "RS-R18-bytes the SBOM swapped after the checks: the record holds the checked bytes" \
		|| no "RS-R18-bytes rc $RC, recorded ${got:-nothing}, want $orig"; }
# T-RS-old2 is G8 in the caller: it signs after a record written before #108 (seed: sha256 = {}, no sbom key)
# SEC1: the signing computer gains only a bounded JSON read — R18 runs no image tool and no tool ever gets the SBOM.
# unsquashfs and the mtools are wrapped by a logger in front of PATH; a good signing with R18 is compared with the
# same signing with R18 replaced by nothing (the #405 calls stay: R9 / R11 / R16 read the rootfs, the format gate
# reads boot.img; since #405 B they read through scripts/lib/rsread.py, so the count is 0 in both). Negative
# control: an R18 that also lists the SBOM with unsquashfs and boot.img with mdir.
mkdir -p "$T/spy"
for t in unsquashfs mdir mcopy mtype minfo mattrib; do r=$(command -v $t) || continue
	printf '#!/bin/sh\nprintf "%%s\\n" "%s $*" >> "$RS_SPY_LOG"\nexec %s "$@"\n' "$t" "$r" > "$T/spy/$t"; chmod +x "$T/spy/$t"; done
# spyrun MODE LOG — MODE real | nor18 | mutant
spyrun(){ : > "$2"; rm -rf "$T/w/out"
	local args=(--run 4242 --attempt 1 --commit "$COMMIT" --fw "$X_fw" --batman "$X_bm" --artifacts "$X_art" --records "$X_records"
		--log "$X_log" --params "$X_params" --endorsement "$X_keys/E.cbor" --boot-pubkey "$X_keys/dev.pub" --signer test
		--out "$T/w/out" --first-start "$X_c0")
	mkgh; OUT=$(printf '%s\n' "$STDIN" | HOME=$T/home PATH="$STORE/bin:$T/spy:$PATH" RS_SPY_LOG="$2" $PY -c '
import sys; sys.path.insert(0, sys.argv[1]); import release_sign as r
mode = sys.argv[2]
if mode == "nor18":
    r.CHECKS["r18"] = lambda c: None
elif mode == "mutant":
    orig = r.CHECKS["r18"]
    def r18(c, orig=orig):
        r.run("unsquashfs", "-l", str(c.art / "sbom.cdx.json"), check=False)
        r.run("mdir", "-i", str(c.art / "boot.img"), "::", check=False)
        orig(c)
    r.CHECKS["r18"] = r18
sys.exit(r.main(sys.argv[3:]))' "$TOOLD/scripts/lib" "$1" "${args[@]}" 2>&1); RC=$?
	sed -i -E 's#/tmp/release-sign-[^/ ]*#TMP#g; s#/tmp/tmp\.[A-Za-z0-9]+#T#g' "$2"; }
# each mode signs its own fresh fixture (a version signs once); the logs hold paths only, the same in every fixture
for m in real nor18 mutant; do fx && spyrun $m "$T/spy.$m" && eval "rc_$m=\$RC"; done
if [ "${rc_real:-x}" = 0 ] && [ "${rc_nor18:-x}" = 0 ] && [ -e "$T/spy.real" ]; then
	if grep -q "sbom" "$T/spy.real"; then no "SEC1 a tool was given the SBOM: $(grep sbom "$T/spy.real" | head -1)"
	elif ! cmp -s "$T/spy.real" "$T/spy.nor18"; then no "SEC1 R18 adds image-tool calls: $(diff "$T/spy.nor18" "$T/spy.real" | head -3 | tr '\n' '|')"
	else ok "SEC1 R18 runs no unsquashfs / mtools and no tool gets the SBOM ($(wc -l < "$T/spy.real") #405 calls, the same without R18)"; fi
	# the negative control: the same comparison on an R18 that reads the SBOM and boot.img with the image tools
	if [ "${rc_mutant:-x}" = 0 ] && ! cmp -s "$T/spy.mutant" "$T/spy.nor18" && grep -q sbom "$T/spy.mutant"; then
		ok "SEC1 negative control: an R18 that runs unsquashfs / mdir is seen ($(diff "$T/spy.nor18" "$T/spy.mutant" | grep -c '^>') extra calls)"
	else no "SEC1 negative control not seen: rc ${rc_mutant:-x}"; fi
else no "SEC1 a good signing under the logger failed: real rc ${rc_real:-x}, nor18 rc ${rc_nor18:-x}, log $(wc -l < "$T/spy.real" 2>/dev/null) lines — $(tail -1 <<< "$OUT")"; fi
