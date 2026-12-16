#!/bin/bash
# #108 generator tests (docs/design/108-trace.md section 2; rows G-*, C11, I1, I2).
# Usage: bash tests/108/image-sbom-108.sh [path/to/image_sbom.py]   (Linux with squashfs-tools >= 4.6, dosfstools, mtools)
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
exec python3 -I "$HERE/test_image_sbom.py" "$@"
