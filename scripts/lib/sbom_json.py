"""sbom_json.py — the one reader of an image SBOM for every consumer (#108 design v9 contract C1).

sbom-record.py uses it now; release_sign's RS-R18 is to use the same function, so the two never disagree about
what a valid SBOM is. Standard library only.

load(raw) -> (bom dict, rootfs sha256, boot.img sha256, version), or raises SbomError with a short reason.
Rules: at most 16 MB; UTF-8 (no BOM, no UTF-16); no duplicate key; no NaN or Infinity; no number longer than
100 characters (checked while parsing, before Python converts it); nesting at most 64; bomFormat CycloneDX,
specVersion 1.6; metadata.component.version a version string (^[0-9][0-9A-Za-z.+_-]{0,79}$); exactly one hash on
metadata.component, a SHA-256; exactly one metadata.component.components entry named boot.img, with exactly one
SHA-256.
"""
import json
import re

MAX_BYTES = 16 << 20
MAX_DEPTH = 64
MAX_NUMBER = 100
VERSION = re.compile(r"[0-9][0-9A-Za-z.+_-]{0,79}")
SHA256 = re.compile(r"[0-9a-f]{64}")


class SbomError(Exception):
    pass


def _pairs(ps):
    d = {}
    for k, v in ps:
        if k in d:
            raise SbomError("duplicate key %r" % k[:40])
        d[k] = v
    return d


def _const(name):
    raise SbomError("%s is not JSON" % name)


def _num(conv):
    def f(s):
        if len(s) > MAX_NUMBER:
            raise SbomError("a number of %d characters" % len(s))
        return conv(s)
    return f


def _depth(x, d=1):
    if d > MAX_DEPTH:
        raise SbomError("nested deeper than %d" % MAX_DEPTH)
    if isinstance(x, dict):
        for v in x.values():
            _depth(v, d + 1)
    elif isinstance(x, list):
        for v in x:
            _depth(v, d + 1)


def _one_sha(hashes, what):
    if not isinstance(hashes, list) or len(hashes) != 1 or not isinstance(hashes[0], dict):
        raise SbomError("%s does not carry exactly one hash" % what)
    h = hashes[0]
    if h.get("alg") != "SHA-256" or not isinstance(h.get("content"), str) or not SHA256.fullmatch(h["content"]):
        raise SbomError("%s hash is not one lowercase SHA-256" % what)
    return h["content"]


def load(raw):
    if len(raw) > MAX_BYTES:
        raise SbomError("larger than %d bytes" % MAX_BYTES)
    if raw[:3] == b"\xef\xbb\xbf" or raw[:2] in (b"\xff\xfe", b"\xfe\xff"):
        raise SbomError("starts with a byte-order mark (UTF-8 without BOM only)")
    try:
        text = raw.decode("utf-8")
    except UnicodeDecodeError:
        raise SbomError("not UTF-8")
    try:
        bom = json.loads(text, object_pairs_hook=_pairs, parse_constant=_const,
                         parse_int=_num(int), parse_float=_num(float))
    except SbomError:
        raise
    except RecursionError:
        raise SbomError("nested too deep")
    except ValueError as e:
        raise SbomError("not valid JSON (%s)" % str(e)[:80])
    _depth(bom)
    if not isinstance(bom, dict) or bom.get("bomFormat") != "CycloneDX" or bom.get("specVersion") != "1.6":
        raise SbomError("not a CycloneDX 1.6 document")
    md = bom.get("metadata")
    mc = md.get("component") if isinstance(md, dict) else None
    if not isinstance(mc, dict):
        raise SbomError("no metadata.component")
    ver = mc.get("version")
    if not isinstance(ver, str) or not VERSION.fullmatch(ver):
        raise SbomError("metadata.component.version %r is not a version" % (str(ver)[:90],))
    root = _one_sha(mc.get("hashes"), "metadata.component (the rootfs)")
    kids = mc.get("components")
    boots = [c for c in kids if isinstance(c, dict) and c.get("name") == "boot.img"] if isinstance(kids, list) else []
    if len(boots) != 1:
        raise SbomError("metadata.component has %d boot.img children, want 1" % len(boots))
    boot = _one_sha(boots[0].get("hashes"), "boot.img")
    return bom, root, boot, ver
