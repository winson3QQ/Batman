#!/usr/bin/env python3
"""scripts/ci/ots-check/lint-ots-images.py — the CI entry of lint_ots_images (#405 A group). The rules live in ONE place,
scripts/lib/ots_lint.py, which the signing tool runs at signing (PR③); this wrapper only calls its main().

  lint-ots-images.py [--actions FILE] [--dockerfile FILE] [--scripts DIR] WORKFLOW
  rc 0 clean (silent); rc 1 findings "lint-ots: <word>: <detail>"; rc 2 usage / unreadable.
"""
import os
import sys

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "lib"))
from ots_lint import main  # noqa: E402

if __name__ == "__main__":
    sys.exit(main())
