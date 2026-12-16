#!/bin/bash
# #108 sbom-record tests (docs/design/108-trace.md section 6; rows REC-*, C1, C6).
# Usage: bash tests/108/sbom-record-108.sh [path/to/sbom-record.py]   (Linux)
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
exec python3 -I "$HERE/test_sbom_record.py" "$@"
