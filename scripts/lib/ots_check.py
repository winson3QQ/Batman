"""scripts/lib/ots_check.py — #405 A group: the OTS image set's file formats and the build-time consistency rules, in
Python for the signing tool (release_sign.py R11-OTS steps 10, 11; design docs/design/405-card-ots-design-v8.md §4.4a,
§4.5, §6). The SAME vector table drives this and scripts/ci/ots-check/ots-images-consistent.sh
(tests/405/ots-consistent-405.py, CONS_IMPL=sign; trace L5): words and rules are the sh version's.

  release_sign.py --ots-consistent <deploy/ots-like dir>
  rc 0 silent; rc 1 "ots-consistent: <word>: <detail>" (tags, format, set, names, legacy, partial); rc 2 usage.
Standard library only.
"""
import os
import re

LEGACY_OTS_IMAGES = ["batman/ots:1.7.13-arm64", "imresamu/postgis:18-3.6", "rabbitmq:4.3.6"]
SET = re.compile(r"^ots-([0-9]{1,3}(?:\.[0-9]{1,3}){1,3})-s([1-9][0-9]{0,5})$")
SOURCE = re.compile(r"^set=(ots-[0-9]{1,3}(?:\.[0-9]{1,3}){1,3}-s[1-9][0-9]{0,5}) run=([0-9]{1,20}) attempt=([0-9]{1,4}) "
                    r"commit=([0-9a-f]{40}) runner=([A-Za-z0-9._/-]{1,128}) engine=([0-9]+\.[0-9]+\.[0-9]+) "
                    r"engine_sha256=([0-9a-f]{64})$")
SHA_LINE = re.compile(r"^[0-9a-f]{64}  [a-z0-9][a-z0-9._-]*\.tar$")
TAG_LINE = re.compile(r"^[a-z0-9][a-z0-9./_-]*:[A-Za-z0-9._-]+$")
LISTS = ("sha256", "size", "source", "tags")
MAX = 65536


class Inconsistent(Exception):
    def __init__(self, word, detail):
        super().__init__("%s: %s" % (word, detail))
        self.word, self.detail = word, detail


def manifest_images(text):
    """the sorted, unique IMAGE refs of an ots.manifest (the sh version's sed + sort -u, C locale)"""
    out = set()
    for line in text.split("\n"):
        m = re.fullmatch(r"IMAGE\s+(\S+)\s*", line)
        if m:
            out.add(m.group(1))
    return sorted(out)


def tar_name(tag):
    return tag.lower().replace("/", "_").replace(":", "_") + ".tar"


def ots_tag(set_name):
    m = SET.match(set_name)
    return "batman/ots:%s-arm64-s%s" % (m.group(1), m.group(2)) if m else None


def set_k(tag_or_set):
    m = re.search(r"-s([1-9][0-9]{0,5})$", tag_or_set or "")
    return int(m.group(1)) if m else None


def parse_source(raw):
    """images.source -> dict, or raise Inconsistent(format)"""
    text = raw.decode("utf-8", errors="replace")
    if text.count("\n") != 1 or not text.endswith("\n"):
        raise Inconsistent("format", "images.source is not one line")
    m = SOURCE.match(text[:-1])
    if not m:
        raise Inconsistent("format", "images.source does not match the contract")
    return dict(zip(("set", "run", "attempt", "commit", "runner", "engine", "engine_sha256"), m.groups()))


def check(manifest, lists):
    """manifest: bytes of ots.manifest; lists: {"sha256": bytes or None, …}. Raises Inconsistent; returns the parsed
    set ({} when there is none: the legacy form)"""
    images = manifest_images(manifest.decode("utf-8", errors="replace"))
    have = [f for f in LISTS if lists.get(f) is not None]
    if not have:
        if images != LEGACY_OTS_IMAGES:
            raise Inconsistent("legacy", "no images.* but ots.manifest names [%s], not the legacy set" % " ".join(images))
        return {}
    if len(have) != 4:
        raise Inconsistent("partial", "%d of the four images.* files" % len(have))
    for f in LISTS:
        b = lists[f]
        if len(b) > MAX:
            raise Inconsistent("format", "images.%s over 64 KiB" % f)
        if b"\r" in b:
            raise Inconsistent("format", "images.%s has CR line ends" % f)
        if not b or not b.endswith(b"\n"):
            raise Inconsistent("format", "images.%s is empty or lacks a final newline" % f)
    sha = lists["sha256"].decode("utf-8", errors="replace").split("\n")[:-1]
    if any(not SHA_LINE.match(l) for l in sha):
        raise Inconsistent("format", "images.sha256 has a malformed line")
    names = [l.split("  ", 1)[1] for l in sha]
    if names != sorted(set(names)):
        raise Inconsistent("format", "images.sha256 not sorted by name / duplicate")
    size = lists["size"].decode("utf-8", errors="replace").split("\n")[:-1]
    if len(size) != 1 or not re.fullmatch(r"[0-9]{1,15}", size[0]):
        raise Inconsistent("format", "images.size is not one integer")
    tags = lists["tags"].decode("utf-8", errors="replace").split("\n")[:-1]
    if any(not TAG_LINE.match(l) for l in tags):
        raise Inconsistent("format", "images.tags has a malformed line")
    if tags != sorted(set(tags)):
        raise Inconsistent("format", "images.tags not sorted / duplicate")
    src = parse_source(lists["source"])
    if images != tags:
        raise Inconsistent("tags", "ots.manifest IMAGE [%s] != images.tags [%s]" % (" ".join(images), " ".join(tags)))
    if ots_tag(src["set"]) not in tags:
        raise Inconsistent("set", "images.source names %s, but %s is not in images.tags" % (src["set"], ots_tag(src["set"])))
    want = sorted(tar_name(t) for t in tags)
    if want != names:
        raise Inconsistent("names", "images.sha256 lists [%s], images.tags gives [%s]" % (" ".join(names), " ".join(want)))
    src["tars"] = {l.split("  ", 1)[1]: l.split("  ", 1)[0] for l in sha}
    src["tags"] = tags
    return src


def main_dir(d):
    """the CLI form over a deploy/ots-like directory (the sh version's argument)"""
    if not os.path.isdir(d):
        print("usage: release_sign.py --ots-consistent <deploy/ots dir>")
        return 2

    def read(name):
        p = os.path.join(d, name)
        if os.path.islink(p):
            raise Inconsistent("format", "%s is a symlink" % name)
        if not os.path.isfile(p):
            return None
        with open(p, "rb") as f:
            return f.read(MAX + 1)
    try:
        man = read("ots.manifest")
        if man is None:
            raise Inconsistent("format", "ots.manifest missing")
        check(man, {f: read("images." + f) for f in LISTS})
    except Inconsistent as x:
        print("ots-consistent: %s: %s" % (x.word, x.detail))
        return 1
    return 0
