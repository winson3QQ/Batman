#!/usr/bin/env python3
"""scripts/ci/ots-build/ots_sbom.py <sbom.cdx.json> <tar name> <set> <tar sha256> — #405 A group (design
docs/design/405-card-ots-design-v8.md §4.1 build job step 7, §6): fix the fields cve-collect's check_sbom reads.
specVersion must already be 1.6 (else fail); metadata.component.name = the tar name, metadata.component.version = the
set; metadata.properties gets batman:tar-sha256. Rewrites the file in place. Standard library only."""
import json
import re
import sys


def main():
    if len(sys.argv) != 5:
        print("usage: ots_sbom.py <sbom> <tar name> <set> <tar sha256>", file=sys.stderr)
        return 2
    path, name, set_, sha = sys.argv[1:]
    if not re.fullmatch(r"[a-z0-9][a-z0-9._-]*\.tar", name) or not re.fullmatch(r"[0-9a-f]{64}", sha) \
            or not re.fullmatch(r"ots-[0-9]{1,3}(\.[0-9]{1,3}){1,3}-s[1-9][0-9]{0,5}", set_):
        print("ots_sbom: bad arguments", file=sys.stderr)
        return 2
    with open(path, encoding="utf-8") as f:
        b = json.load(f)
    if b.get("bomFormat") != "CycloneDX" or b.get("specVersion") != "1.6":
        print("ots_sbom: %s is not CycloneDX 1.6 (specVersion %r)" % (path, b.get("specVersion")), file=sys.stderr)
        return 1
    md = b.setdefault("metadata", {})
    comp = md.setdefault("component", {})
    comp["name"] = name
    comp["version"] = set_
    props = [p for p in md.get("properties", []) if p.get("name") != "batman:tar-sha256"]
    props.append({"name": "batman:tar-sha256", "value": sha})
    md["properties"] = props
    with open(path, "w", encoding="utf-8", newline="\n") as f:
        json.dump(b, f, indent=1, sort_keys=True)
        f.write("\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
