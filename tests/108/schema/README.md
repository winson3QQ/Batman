# CycloneDX 1.6 JSON schema (T-G5)

Copied unchanged from https://github.com/CycloneDX/specification, tag `1.6.2`
(commit `e833d732337dd33aceb45ff1991f896796f1e5e7`), directory `schema/`, on 2026-12-16.
Licence: Apache-2.0 (the CycloneDX specification repository).

| file | bytes | SHA-256 |
|---|---|---|
| bom-1.6.schema.json | 262666 | 18f57f7482593bad9f21b4feed09084640cbeff419d62ad5090c5ceccca5b37d |
| spdx.schema.json | 14830 | c41917196639055e9f9670811bac23ef777732144f3ff5a2f39686f61580dbe6 |
| jsf-0.82.schema.json | 8058 | 8bae002c25e723db7ee1f26afde680ae1a2b1a8f6b4b4b0fd65dc3becb090aae |

Used by `tests/108/test_image_sbom.py` (G-schema) with python3-jsonschema (Draft 7). The files are read
locally; the test never fetches a `$ref` from the network.
