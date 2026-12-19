#!/usr/bin/env python3
"""tests/405/ots-fetch-405.py — #405 A group: scripts/ci/ots-build/fetch-pinned.sh (the only downloader of the build job).

Design docs/design/405-card-ots-design-v8.md §4.1, §6 (row fetch-pinned.sh); trace docs/design/405-card-ots-trace.md
row C2 (T-O1). Black box against a local HTTPS server with a throw-away self-signed certificate; the script uses curl,
which honours the standard CURL_CA_BUNDLE variable — no test knob in the script.

Contract fixed here (the design leaves the words to the implementation):
  sh scripts/ci/ots-build/fetch-pinned.sh --lock <lock file> <name> <outdir>
  lock line: "<name> <version> <https url> <64 hex sha256> <max bytes>"
  rc 0: <outdir>/<name> holds exactly the pinned bytes, mode 0644 (never executable: the caller chmods after this
        returns), its path is the only line on stdout, nothing else is left in <outdir>.
  rc != 0: nothing named <name> (or any temp file) is left in <outdir>; one line "fetch-pinned: <word>: <detail>" on
        stderr. words: lock (missing / malformed lock or line), name (name not in the lock), scheme (url not https),
        hash (sha256 differs), size (more than max bytes), fetch (transport error, incl. a redirect to http).
  Redirects: at most 3, https only.

Written BEFORE the code (global rule): on main the script does not exist, every case FAILs (negative control).
Zero cases run = FAIL. Needs python3, openssl, curl.
"""
import hashlib
import http.server
import os
import shutil
import ssl
import subprocess
import sys
import tempfile
import threading

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))
FP = os.path.join(ROOT, "scripts", "ci", "ots-build", "fetch-pinned.sh")
T = tempfile.mkdtemp(prefix="ots-fetch.")
results = []
PAYLOAD = b"pinned tool bytes\n" * 64
BIG = b"x" * 70000


class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path in ("/redir", "/redir-http"):
            loc = ("https://localhost:%d/tool.tgz" if self.path == "/redir" else "http://127.0.0.1:%d/tool.tgz") % self.server.server_address[1]
            self.send_response(302); self.send_header("Location", loc); self.end_headers(); return
        body = {"/tool.tgz": PAYLOAD, "/big.tgz": BIG}.get(self.path)
        if body is None:
            self.send_response(404); self.end_headers(); return
        self.send_response(200); self.send_header("Content-Length", str(len(body))); self.end_headers()
        self.wfile.write(body)

    def log_message(self, *a):
        pass


def server():
    key, crt = os.path.join(T, "k.pem"), os.path.join(T, "c.pem")
    subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", key, "-out", crt, "-days", "1",
                    "-subj", "/CN=localhost", "-addext", "subjectAltName=DNS:localhost,IP:127.0.0.1"],
                   check=True, capture_output=True)
    class S(http.server.HTTPServer):
        def handle_error(self, request, client_address):
            pass   # the size case closes the connection early on purpose
    httpd = S(("127.0.0.1", 0), H)
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); ctx.load_cert_chain(crt, key)
    httpd.socket = ctx.wrap_socket(httpd.socket, server_side=True)
    threading.Thread(target=httpd.serve_forever, daemon=True).start()
    return httpd.server_address[1], crt


def fetch(lock_text, name, extra_env=None):
    out = tempfile.mkdtemp(dir=T)
    lock = os.path.join(T, "tools.lock")
    with open(lock, "w", encoding="utf-8", newline="\n") as f:
        f.write(lock_text)
    if not os.path.isfile(FP):
        return 127, "", "fetch-pinned.sh missing", out
    env = dict(os.environ, CURL_CA_BUNDLE=CRT)
    env.update(extra_env or {})
    p = subprocess.run(["sh", FP, "--lock", lock, name, out], capture_output=True, text=True, timeout=60, env=env)
    return p.returncode, p.stdout.strip(), p.stderr.strip(), out


def record(name, ok, detail=""):
    results.append(ok)
    print(("PASS " if ok else "FAIL ") + name + ("" if ok else " — " + detail[:300]))


def refused(name, word, rc, err, out, tool):
    left = os.listdir(out)
    ok = rc not in (0, 127) and any(l.startswith("fetch-pinned: %s: " % word) for l in err.splitlines()) and not left
    record(name + " -> " + word, ok, "rc=%s err=%s left=%s" % (rc, err, left))


try:
    PORT, CRT = server()
    base = "https://localhost:%d" % PORT
    good = hashlib.sha256(PAYLOAD).hexdigest()

    rc, so, se, out = fetch("syft 1.2.3 %s/tool.tgz %s 100000\n" % (base, good), "syft")
    p = os.path.join(out, "syft")
    ok = (rc == 0 and so == p and os.path.isfile(p) and open(p, "rb").read() == PAYLOAD
          and (os.stat(p).st_mode & 0o777) == 0o644 and os.listdir(out) == ["syft"])
    record("C2 pinned download: exact bytes, 0644, path on stdout, nothing else left", ok, "rc=%s out=%s err=%s" % (rc, so, se))

    rc, so, se, out = fetch("syft 1.2.3 http://127.0.0.1:%d/tool.tgz %s 100000\n" % (PORT, good), "syft")
    refused("C2 http url", "scheme", rc, se, out, "syft")
    rc, so, se, out = fetch("syft 1.2.3 %s/tool.tgz %s 100000\n" % (base, "0" * 64), "syft")
    refused("C2 hash differs", "hash", rc, se, out, "syft")
    rc, so, se, out = fetch("syft 1.2.3 %s/big.tgz %s 1000\n" % (base, hashlib.sha256(BIG).hexdigest()), "syft")
    refused("C2 more than max bytes", "size", rc, se, out, "syft")
    rc, so, se, out = fetch("buildx 0.1 %s/tool.tgz %s 100000\n" % (base, good), "syft")
    refused("C2 name not in the lock", "name", rc, se, out, "syft")
    rc, so, se, out = fetch("syft 1.2.3 %s/tool.tgz %s\n" % (base, good), "syft")
    refused("C2 malformed lock line (4 fields)", "lock", rc, se, out, "syft")
    rc, so, se, out = fetch("syft 1.2.3 %s/tool.tgz %s 100000\n" % (base, good[:63]), "syft")
    refused("C2 malformed sha256 in the lock", "lock", rc, se, out, "syft")
    rc, so, se, out = fetch("syft 1.2.3 %s/redir %s 100000\n" % (base, good), "syft")
    record("C2 https -> https redirect followed (GitHub release assets)", rc == 0 and os.path.isfile(os.path.join(out, "syft")), "rc=%s %s" % (rc, se))
    rc, so, se, out = fetch("syft 1.2.3 %s/redir-http %s 100000\n" % (base, good), "syft")
    refused("C2 https -> http redirect", "fetch", rc, se, out, "syft")
    rc, so, se, out = fetch("syft 1.2.3 %s/missing.tgz %s 100000\n" % (base, good), "syft")
    refused("C2 404", "fetch", rc, se, out, "syft")
    rc, so, se, out = fetch("syft 1.2.3 %s/tool.tgz %s 100000\n" % (base, good), "syft", {"CURL_CA_BUNDLE": "/nonexistent"})
    refused("C2 certificate not trusted", "fetch", rc, se, out, "syft")
finally:
    shutil.rmtree(T, ignore_errors=True)

n, bad = len(results), results.count(False)
print("ots-fetch-405: %d pass, %d fail, %d run" % (n - bad, bad, n))
sys.exit(0 if n and not bad else 1)
