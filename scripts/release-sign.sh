#!/bin/sh
# release-sign.sh — the owner's pre-signing checks and the release signature (#405 design §2.7, trace §12).
# The checks and their order live in scripts/lib/release_sign.py (its docstring is the usage). Needs python3 with
# cbor2 and cryptography (RELEASE_SIGN_PYTHON names another interpreter, e.g. a venv), git, unsquashfs, openssl,
# mtools and gh on PATH (RELEASE_SIGN_GH names another gh). rc 0 signed, 1 refused, 2 nothing to check.
here=$(cd "$(dirname "$0")" && pwd) || exit 2
exec "${RELEASE_SIGN_PYTHON:-python3}" "$here/lib/release_sign.py" "$@"
