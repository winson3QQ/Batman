#!/usr/bin/env python3
"""tests/405/rs-inproc.py — run release_sign.main() in a process of its own, for RB's in-process rows (#405 B
signing host: PV-15*, HP-1*, H-1d, H-12a, H-12c, H-15, PV-13b, PV-13c).

Usage: rs-inproc.py <spec.json>. The spec:
  tool     the tool copy's root (its scripts/lib is put first on sys.path; release_sign is imported from there)
  argv     release_sign.main's argv
  kwargs   which keyword arguments to pass: any of "card", "host", "pin" (only those named are passed)
  card     {"state": …, "knobs": …, "save": <path>} for pivsim.from_descriptor (only when "card" is in kwargs)
  pivsim   the path of tests/405/pivsim.py (loaded by file path, as the seam does)
  host     the host= value: a dict of fact overrides, or a list of such dicts (one per H run, in order)
  pin      the pin= value
The child's last stdout line is "RS-INPROC <json>": rc (main's return value or null), raised (repr of an exception
main let out, or null), pcsc (libpcsclite mapped in this process), pivsim (the name "pivsim" in sys.modules at the
end, other than the copy this runner loaded for card=), dumpable (prctl PR_GET_DUMPABLE after main).
"""
import ctypes
import importlib.util
import json
import sys


def main():
    spec = json.load(open(sys.argv[1]))
    sys.path.insert(0, spec["tool"] + "/scripts/lib")
    out = {"rc": None, "raised": None, "pcsc": None, "pivsim": None, "dumpable": None}
    kw = {}
    try:
        import release_sign  # noqa: E402 — from the tool copy
        if "card" in spec["kwargs"]:
            s = importlib.util.spec_from_file_location("rs_inproc_pivsim", spec["pivsim"])
            ps = importlib.util.module_from_spec(s)
            s.loader.exec_module(ps)
            kw["card"] = ps.from_descriptor(spec["card"])
        if "host" in spec["kwargs"]:
            kw["host"] = spec["host"]
        if "pin" in spec["kwargs"]:
            kw["pin"] = spec["pin"]
        out["rc"] = release_sign.main(spec["argv"], **kw)
    except BaseException as x:  # noqa: BLE001 — what main lets out is the observation (HP-1a)
        out["raised"] = repr(x)[:300]
    try:
        out["pcsc"] = "libpcsclite" in open("/proc/self/maps").read()
    except OSError:
        pass
    out["pivsim"] = "pivsim" in sys.modules
    try:
        libc = ctypes.CDLL(None)
        out["dumpable"] = libc.prctl(3, 0, 0, 0, 0)   # PR_GET_DUMPABLE
    except Exception:  # noqa: BLE001
        pass
    sys.stdout.flush()
    print("RS-INPROC " + json.dumps(out))


if __name__ == "__main__":
    main()
