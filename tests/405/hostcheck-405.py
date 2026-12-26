#!/usr/bin/env python3
"""tests/405/hostcheck-405.py (HC, HX) — #405 B signing host: the host check H and the bootloader-config grammar.

Trace: the signing-host table in the private records repository, rows H-1*–H-9*, H-13a, H-14*, AC-1a–AC-1c,
HF-1a–HF-1d, H-8a–H-8k, URL-1a–URL-1e, OW-6. Written BEFORE the code (global rule); the negative control on the tree
without the module is recorded in tests/405/hostcheck-405.pre-d74f3e62.txt.

HC: white-box. A clean set of facts passes; each vector changes ONE fact and asserts the refusal code.
HX: black-box on the machine that runs the test, through hostcheck.read_facts(): a temporary account, a process of
    it, a listening socket and the machine's own sudo are real facts. HX needs passwordless sudo (the CI runner has
    it); without it every HX row FAILs (never a skip).

Contract fixed here (the design gives the rules; the names are fixed by this test):
  module    scripts/lib/hostcheck.py (pinned by R0 with every scripts/lib/*.py)
  constants ALLOWED = {"BOOT_ORDER": "0xf1", "FREEZE_VERSION": "1", "NET_INSTALL_ENABLED": "0",
            "NET_INSTALL_AT_POWER_ON": "0"} (all required; values compared as strings);
            YK_RULE, KB1_RULE: the exact text of the two udev rules (the built-in keyboard's port path is fixed after
            the bench capture; this test reads the constants, it does not hard-code them);
            HOSTFACTS_DIR = "/run/batman-host"
  bootloader_config(text) -> list of (code, message); [] = accepted. Codes:
            BL-section (any line starting with "[" except one "[all]" as the first line with content), BL-dup (a key
            a second time, same value or not), BL-line (not ^[A-Z][A-Z0-9_]*=[^\\s=]*$), BL-key (a key not in ALLOWED),
            BL-value (value not exactly equal), BL-missing (a required key absent), BL-size (> 500 lines or > 64 KiB).
            Lines split on \\n; trailing \\r and blanks removed; empty lines and lines starting with # skipped.
            Messages name the line number as "line <n>".
  judge(facts, hostjson, mode="sign"|"record") -> list of (code, message); [] = clean. Codes:
            H-model, H-hostjson, H-account, H-process, H-listen, H-established, H-udp, H-store, H-wireless, H-swap,
            H-cloudinit, H-bootfile, H-ykrule, H-kb1, H-groups, H-sudo, H-node, H-hostfacts, H-otp, H-records-url,
            H-bl-grammar, H-bl-changed, H-unreadable.
            mode "record" (host-record) skips H-hostjson, H-bl-changed and H-otp (nothing recorded yet) and checks only
            the form of the records URL; everything else, the grammar included, is the same function.
            Any fact that is None (could not be read) -> H-unreadable (fail-closed), except the two rule files and
            hostfacts, whose absence is their own code.
  facts     a dict (read_facts() builds it; read_facts(overrides=...) replaces single entries — the host= seam):
            signer (name), signer_uid, model, login_defs (text), passwd (text), procs (list of [uid, comm]),
            net {tcp, tcp6, udp, udp6: /proc/net text}, swaps (text), wireless (list), bluetooth (list),
            cloud_init_disabled (bool), boot_files (list of names on the boot partition), mountinfo (text),
            store (path of the store), groups (supplementary group names of signer), sudo_nopass (bool),
            writable_nodes (list of device nodes signer can write, by access(W_OK)), yk_rule (text|None),
            kb1_rule (text|None), kb1_ifaces (list of [interface, bInterfaceClass, authorized] on the built-in
            keyboard's port), hostfacts ({version, config, otp_sha256, owner_uid, mode}|None), records_url,
            records_pushurl (git remote get-url [--push] origin, insteadOf applied), records_local_config (list of
            "key=value" from git config --local --list)
  host.json {model, bl_version, bl_config_sha256, signer_uid, records_url, eeprom_sha256, otp_sha256}
  read_facts() never runs vcgencmd (HF-1c): the bootloader and OTP facts come from HOSTFACTS_DIR only.
Needs: python3 (standard library only). HX needs: sudo -n, useradd, userdel, nc. Zero cases run = FAIL.
"""
import hashlib
import importlib
import os
import shutil
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
BM = os.path.abspath(os.path.join(HERE, "..", ".."))
LIB = os.environ.get("HOSTCHECK_LIB_DIR") or os.path.join(BM, "scripts", "lib")   # harness switch (mutation runs)
results = []


def rec(row, name, ok, why=""):
    results.append((row, name, bool(ok), why if isinstance(why, str) else repr(why)))


def load():
    sys.path.insert(0, LIB)
    try:
        return importlib.import_module("hostcheck"), ""
    except Exception as x:  # noqa: BLE001 — a missing module is every row's FAIL, not a crash
        return None, "module missing: %r" % x
    finally:
        sys.path.pop(0)


# ---------------------------------------------------------------------------------------------- fact builders

def net_line(i, local, remote, st):
    return "%4d: %s %s %s 00000000:00000000 00:00000000 00000000  1000        0 %d 1 0000000000000000 100 0 0 10 0" % (
        i, local, remote, st, 10000 + i)


HDR4 = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode"
HDR6 = ("  sl  local_address                         remote_address                        st tx_queue rx_queue tr "
        "tm->when retrnsmt   uid  timeout inode")
LO4, ANY4, LAN4, GH4 = "0100007F", "00000000", "0A01A8C0", "71521C8C"   # 127.0.0.1, 0.0.0.0, a LAN and a remote
LO6, ANY6 = "00000000000000000000000001000000", "00000000000000000000000000000000"


def port(a, p):
    return "%s:%04X" % (a, p)


def table(hdr, lines):
    return "\n".join([hdr] + [net_line(i, *l) for i, l in enumerate(lines)]) + "\n"


CONFIG_OK = "[all]\nBOOT_ORDER=0xf1\nFREEZE_VERSION=1\nNET_INSTALL_ENABLED=0\nNET_INSTALL_AT_POWER_ON=0\n"
OTP = "a" * 64
STORE = "/home/signer/.batman-release"
URL = "git@github.com:owner/records.git"


def clean(hc):
    """facts of a clean signing host (they must pass)"""
    return {
        "signer": "signer", "signer_uid": 1000,
        "model": "Raspberry Pi 500 Rev 1.0",
        "login_defs": "UID_MIN 1000\nUID_MAX 60000\n",
        "passwd": "root:x:0:0:root:/root:/bin/bash\nsystemd-network:x:998:998::/:/usr/sbin/nologin\n"
                  "signer:x:1000:1000::/home/signer:/bin/bash\nnobody:x:65534:65534::/nonexistent:/usr/sbin/nologin\n",
        "procs": [[0, "systemd"], [0, "sshd-absent"], [998, "systemd-networkd"], [1000, "bash"], [1000, "python3"],
                  [61184, "dynamic-unit"], [65534, "nobody-proc"]],
        "net": {
            "tcp": table(HDR4, [(port(LO4, 631), port(ANY4, 0), "0A"), (port(LO4, 40000), port(LO4, 631), "01")]),
            "tcp6": table(HDR6, [(port(LO6, 631), port(ANY6, 0), "0A")]),
            "udp": table(HDR4, [(port(ANY4, 68), port(ANY4, 0), "07"), (port(LAN4, 41000), port(GH4, 123), "01"),
                                (port(LO4, 323), port(ANY4, 0), "07")]),
            "udp6": table(HDR6, [(port(ANY6, 546), port(ANY6, 0), "07")]),
        },
        "swaps": "Filename\t\t\t\tType\t\tSize\t\tUsed\t\tPriority\n/dev/zram0 partition\t2097148\t0\t100\n",
        "wireless": [], "bluetooth": [],
        "cloud_init_disabled": True,
        "boot_files": ["config.txt", "cmdline.txt", "kernel_2712.img", "bcm2712-rpi-500.dtb", "overlays"],
        "mountinfo": "22 1 179:2 / / rw,noatime - ext4 /dev/mmcblk0p2 rw\n"
                     "30 22 179:1 / /boot/firmware rw - vfat /dev/mmcblk0p1 rw\n"
                     "41 22 253:0 / /home/signer rw,nosuid,nodev - ext4 /dev/mapper/signer rw\n",
        "store": STORE,
        "groups": ["sudo", "users"],
        "sudo_nopass": False,
        "writable_nodes": [],
        "yk_rule": hc.YK_RULE,
        "kb1_rule": hc.KB1_RULE,
        "kb1_ifaces": [["1-1:1.0", "03", "0"], ["1-1:1.1", "03", "0"]],
        "hostfacts": {"version": "2025/11/05 10:00:00\nversion abcdef0 (release)\ntimestamp 1762336800\n",
                      "config": CONFIG_OK, "otp_sha256": OTP, "owner_uid": 0, "mode": 0o644},
        "records_url": URL, "records_pushurl": URL,
        "records_local_config": ["core.repositoryformatversion=0", "remote.origin.url=" + URL,
                                 "remote.origin.fetch=+refs/heads/*:refs/remotes/origin/*", "branch.main.remote=origin"],
    }


def hostjson(f):
    return {"model": f["model"], "bl_version": f["hostfacts"]["version"],
            "bl_config_sha256": hashlib.sha256(f["hostfacts"]["config"].encode()).hexdigest(),
            "signer_uid": f["signer_uid"], "records_url": URL, "eeprom_sha256": "b" * 64, "otp_sha256": OTP}


def codes(res):
    return [c for c, _ in res]


# --------------------------------------------------------------------------------------------- HC: H facts

def vec(hc, row, name, change, want, mode="sign", hj=None, msg_has=None):
    """apply change(facts) to a clean set and expect code `want` (None: expect clean)"""
    f = clean(hc)
    h = hostjson(f) if hj is None else hj
    change(f)
    if callable(h):
        h = h(f)
    try:
        res = hc.judge(f, h, mode=mode)
    except Exception as x:  # noqa: BLE001 — judge must decide, not raise
        rec(row, name, False, "judge raised %r" % x)
        return
    cs = codes(res)
    if want is None:
        rec(row, name, cs == [], "codes %s" % cs)
        return
    ok = want in cs
    if ok and msg_has:
        text = " ".join(m for c, m in res if c == want)
        ok = all(s in text for s in msg_has)
        rec(row, name, ok, "" if ok else "message %r lacks %s" % (text, msg_has))
        return
    rec(row, name, ok, "" if ok else "codes %s, want %s" % (cs, want))


def set_(key, value):
    def ch(f):
        f[key] = value
    return ch


def hc_h(hc):
    vec(hc, "H-1c", "the clean facts (model 'Raspberry Pi 500 Rev 1.0') pass", lambda f: None, None)
    vec(hc, "H-1a", "model 'Raspberry Pi 5 Model B' -> H-model", set_("model", "Raspberry Pi 5 Model B Rev 1.0"),
        "H-model")
    vec(hc, "H-1a", "model 'Raspberry Pi 500' exactly -> passes (prefix rule)", set_("model", "Raspberry Pi 500"), None)
    vec(hc, "H-1a", "model with the prefix not at the start -> H-model", set_("model", "Not a Raspberry Pi 500"),
        "H-model")
    vec(hc, "H-1b", "no host.json -> H-hostjson, message names host-record", lambda f: None, "H-hostjson",
        hj=lambda f: None, msg_has=["host-record"])
    vec(hc, "H-1b", "no host.json in record mode -> not a refusal", lambda f: None, None, mode="record",
        hj=lambda f: None)

    def add_user(name, uid):
        def ch(f):
            f["passwd"] += "%s:x:%d:%d::/home/%s:/bin/sh\n" % (name, uid, uid, name)
        return ch
    vec(hc, "H-2a", "another account with uid 1001 -> H-account naming it", add_user("intruder", 1001), "H-account",
        msg_has=["intruder"])
    vec(hc, "H-2a", "another account with uid UID_MAX (60000) -> H-account", add_user("edge", 60000), "H-account")
    vec(hc, "H-2a", "an account with uid UID_MIN-1 (999, a system account) -> clean", add_user("sysacct", 999), None)

    def wide(f):
        f["login_defs"] = "UID_MIN 1000\nUID_MAX 65535\n"
    for uid in (65534, 61184, 65519):
        vec(hc, "H-2b", "UID_MAX 65535: an account with uid %d is not counted" % uid,
            lambda f, u=uid: (wide(f), add_user("u%d" % u, u)(f)), None)
    vec(hc, "H-2b", "UID_MAX 65535: uid 61183 (below the dynamic range) is counted",
        lambda f: (wide(f), add_user("u61183", 61183)(f)), "H-account")

    def add_proc(uid, comm):
        def ch(f):
            f["procs"].append([uid, comm])
        return ch
    vec(hc, "H-3a", "a process of uid 1001 -> H-process naming uid and comm", add_proc(1001, "evil"), "H-process",
        msg_has=["1001", "evil"])
    vec(hc, "H-3b", "processes of root, a system account, a dynamic uid, 65534 -> clean",
        lambda f: (add_proc(0, "a")(f), add_proc(500, "b")(f), add_proc(65000, "c")(f), add_proc(65534, "d")(f)), None)

    def tcp(st, local, remote, six=False):
        def ch(f):
            k = "tcp6" if six else "tcp"
            f["net"][k] += net_line(90, local, remote, st) + "\n"
        return ch
    vec(hc, "H-4a", "TCP LISTEN on 0.0.0.0:22 -> H-listen naming the port", tcp("0A", port(ANY4, 22), port(ANY4, 0)),
        "H-listen", msg_has=["22"])
    vec(hc, "H-4a", "TCP LISTEN on [::]:8080 -> H-listen", tcp("0A", port(ANY6, 8080), port(ANY6, 0), True), "H-listen")
    vec(hc, "H-4b", "TCP ESTABLISHED to a remote -> H-established", tcp("01", port(LAN4, 50000), port(GH4, 443)),
        "H-established")

    def udp(local, remote, st, six=False):
        def ch(f):
            k = "udp6" if six else "udp"
            f["net"][k] += net_line(91, local, remote, st) + "\n"
        return ch
    vec(hc, "H-4c", "unconnected UDP on 0.0.0.0:5353 -> H-udp", udp(port(ANY4, 5353), port(ANY4, 0), "07"), "H-udp",
        msg_has=["5353"])
    vec(hc, "H-4c", "unconnected UDP on [::]:5353 -> H-udp", udp(port(ANY6, 5353), port(ANY6, 0), "07", True), "H-udp")
    vec(hc, "H-4c", "unconnected UDP on 68 and 546 -> clean (the clean set has both)", lambda f: None, None)
    vec(hc, "H-4c", "connected UDP (an NTP client) -> clean", udp(port(LAN4, 41001), port(GH4, 123), "01"), None)
    vec(hc, "H-4d", "LISTEN and unconnected UDP on loopback -> clean",
        lambda f: (tcp("0A", port(LO4, 8000), port(ANY4, 0))(f), udp(port(LO4, 9999), port(ANY4, 0), "07")(f),
                   tcp("0A", port(LO6, 8001), port(ANY6, 0), True)(f)), None)

    vec(hc, "H-4e", "the store on the plain root file system -> H-store",
        set_("mountinfo", "22 1 179:2 / / rw - ext4 /dev/mmcblk0p2 rw\n"), "H-store")
    vec(hc, "H-4e", "the container mounted elsewhere, the store path not under it -> H-store",
        set_("store", "/srv/.batman-release"), "H-store")
    vec(hc, "H-5", "a wireless interface -> H-wireless", set_("wireless", ["wlan0"]), "H-wireless")
    vec(hc, "H-5", "a bluetooth device -> H-wireless", set_("bluetooth", ["hci0"]), "H-wireless")

    def swap(f):
        f["swaps"] += "/var/swap file\t102396\t0\t-2\n"
    vec(hc, "H-6", "a swap file on the card -> H-swap", swap, "H-swap")
    vec(hc, "H-6", "zram only -> clean (the clean set)", lambda f: None, None)
    vec(hc, "H-7a", "cloud-init not disabled -> H-cloudinit", set_("cloud_init_disabled", False), "H-cloudinit")
    for name in ("user-data", "pieeprom.upd", "recovery.bin", "recovery.000", "RECOVERY.000", "recovery.001"):
        vec(hc, "H-7b", "boot partition holds %s -> H-bootfile naming it" % name,
            lambda f, n=name: f["boot_files"].append(n), "H-bootfile", msg_has=[name])

    for key in ("model", "login_defs", "passwd", "procs", "swaps", "mountinfo", "groups", "sudo_nopass",
                "writable_nodes", "kb1_ifaces", "records_url", "records_pushurl", "records_local_config",
                "wireless", "bluetooth", "cloud_init_disabled", "boot_files"):
        vec(hc, "H-9a", "%s unreadable (None) -> H-unreadable" % key, set_(key, None), "H-unreadable")
    vec(hc, "H-9a", "/proc/net/tcp unreadable -> H-unreadable", lambda f: f["net"].__setitem__("tcp", None),
        "H-unreadable")
    vec(hc, "H-9a", "a malformed /proc/net/udp line -> H-unreadable",
        lambda f: f["net"].__setitem__("udp", f["net"]["udp"] + "  9: garbage\n"), "H-unreadable")
    vec(hc, "H-9a", "login.defs without UID_MIN -> H-unreadable", set_("login_defs", "UID_MAX 60000\n"),
        "H-unreadable")
    vec(hc, "H-9b", "host.json {} (keys missing) -> H-hostjson", lambda f: None, "H-hostjson", hj=lambda f: {})
    vec(hc, "H-9b", "host.json with a non-hex otp hash -> H-hostjson", lambda f: None, "H-hostjson",
        hj=lambda f: dict(hostjson(f), otp_sha256="zz"))

    vec(hc, "H-13a", "the YubiKey udev rule absent -> H-ykrule", set_("yk_rule", None), "H-ykrule")
    vec(hc, "H-13a", "the YubiKey udev rule with other text -> H-ykrule",
        lambda f: f.__setitem__("yk_rule", f["yk_rule"].replace('"0"', '"1"') + "\n# changed\n"), "H-ykrule")
    vec(hc, "H-14a", "the KB-1 rule absent -> H-kb1, message 'built-in keyboard'", set_("kb1_rule", None), "H-kb1",
        msg_has=["built-in keyboard"])
    vec(hc, "H-14a", "the KB-1 rule with other text -> H-kb1",
        lambda f: f.__setitem__("kb1_rule", f["kb1_rule"] + "# edited\n"), "H-kb1")
    vec(hc, "H-14b", "a HID interface on the keyboard's port with authorized=1 (rule text intact) -> H-kb1",
        lambda f: f["kb1_ifaces"].__setitem__(1, ["1-1:1.1", "03", "1"]), "H-kb1")
    vec(hc, "H-14b", "no interface found on the keyboard's port -> H-kb1 (fail-closed)", set_("kb1_ifaces", []),
        "H-kb1")
    vec(hc, "H-14b", "a non-HID interface (class 08, the BOOTSEL storage) authorized -> clean",
        lambda f: f["kb1_ifaces"].append(["1-1:1.2", "08", "1"]), None)

    vec(hc, "AC-1a", "groups sudo, users, spi -> H-groups naming spi", set_("groups", ["sudo", "users", "spi"]),
        "H-groups", msg_has=["spi"])
    vec(hc, "AC-1a", "groups users only (no sudo) -> H-groups", set_("groups", ["users"]), "H-groups")
    vec(hc, "AC-1a", "groups users, sudo (other order) -> clean", set_("groups", ["users", "sudo"]), None)
    vec(hc, "AC-1b", "sudo -n -l succeeds -> H-sudo", set_("sudo_nopass", True), "H-sudo")
    for node in ("/dev/spidev10.0", "/dev/vcio", "/dev/gpiochip0", "/dev/hidraw0", "/dev/input/event3"):
        vec(hc, "AC-1c", "%s writable by signer -> H-node naming it" % node, set_("writable_nodes", [node]), "H-node",
            msg_has=[node])

    vec(hc, "HF-1a", "hostfacts absent -> H-hostfacts", set_("hostfacts", None), "H-hostfacts")
    vec(hc, "HF-1a", "hostfacts without the config -> H-hostfacts",
        lambda f: f["hostfacts"].pop("config"), "H-hostfacts")
    vec(hc, "HF-1a", "hostfacts otp hash not 64 hex -> H-hostfacts",
        lambda f: f["hostfacts"].__setitem__("otp_sha256", "x" * 64), "H-hostfacts")
    vec(hc, "OW-6", "hostfacts owned by uid 1000 -> H-hostfacts",
        lambda f: f["hostfacts"].__setitem__("owner_uid", 1000), "H-hostfacts")
    vec(hc, "OW-6", "hostfacts group- or world-writable -> H-hostfacts",
        lambda f: f["hostfacts"].__setitem__("mode", 0o664), "H-hostfacts")
    vec(hc, "HF-1b", "OTP hash differs from host.json -> H-otp, message 'intrusion'",
        lambda f: f["hostfacts"].__setitem__("otp_sha256", "c" * 64), "H-otp", hj=lambda f: dict(hostjson(f)),
        msg_has=["intrusion"])
    vec(hc, "HF-1b", "OTP differs in record mode -> not H-otp",
        lambda f: f["hostfacts"].__setitem__("otp_sha256", "c" * 64), None, mode="record", hj=lambda f: None)

    def cfg(text):
        def ch(f):
            f["hostfacts"]["config"] = text
        return ch
    tail = CONFIG_OK.replace("0xf1", "0xf21") + "[none]\nBOOT_ORDER=0xf1\n"
    vec(hc, "H-8i", "a [none] tail even when host.json records the same text -> H-bl-grammar", cfg(tail),
        "H-bl-grammar", hj=lambda f: hostjson(f))
    vec(hc, "H-8i", "a [none] tail in record mode -> H-bl-grammar (host-record refuses it too)", cfg(tail),
        "H-bl-grammar", mode="record", hj=lambda f: None)
    vec(hc, "H-8i", "BOOT_ORDER=0xf14 recorded in host.json -> H-bl-grammar",
        cfg(CONFIG_OK.replace("0xf1", "0xf14")), "H-bl-grammar", hj=lambda f: hostjson(f))
    vec(hc, "H-8j", "bootloader version differs from host.json -> H-bl-changed naming host-record",
        lambda f: f["hostfacts"].__setitem__("version", "2026/01/01 newer\n"), "H-bl-changed",
        hj=lambda f: dict(hostjson(f), bl_version="2025/11/05 10:00:00\nversion abcdef0 (release)\ntimestamp 1762336800\n"),
        msg_has=["host-record"])
    vec(hc, "H-8j", "config hash differs from host.json (config still allowed) -> H-bl-changed",
        cfg("# a comment line\n" + CONFIG_OK), "H-bl-changed",
        hj=lambda f: dict(hostjson(f), bl_config_sha256=hashlib.sha256(CONFIG_OK.encode()).hexdigest()))

    def url(fetch=None, push=None, local=None):
        def ch(f):
            if fetch is not None:
                f["records_url"] = fetch
            if push is not None:
                f["records_pushurl"] = push
            if local is not None:
                f["records_local_config"] = f["records_local_config"] + [local]
        return ch
    vec(hc, "URL-1a", "fetch = push = host.json's SSH URL -> clean", lambda f: None, None)
    vec(hc, "URL-1b", "https remote -> H-records-url", url("https://github.com/owner/records.git",
                                                           "https://github.com/owner/records.git"), "H-records-url")
    vec(hc, "URL-1b", "a local path remote -> H-records-url", url("/tmp/records.git", "/tmp/records.git"),
        "H-records-url")
    vec(hc, "URL-1b", "another SSH URL than host.json's -> H-records-url",
        url("git@github.com:other/records.git", "git@github.com:other/records.git"), "H-records-url")
    for k in ("url.git@github.com:.insteadof=https://github.com/", "url.x.pushinsteadof=git@github.com:",
              "credential.helper=store", "core.sshcommand=ssh -i /tmp/k"):
        vec(hc, "URL-1c" if "insteadof" in k else "URL-1d", "local config %s -> H-records-url" % k.split("=")[0],
            url(local=k), "H-records-url")
    vec(hc, "URL-1d", "local config key in mixed case (Credential.Helper) -> H-records-url",
        url(local="Credential.Helper=store"), "H-records-url")
    vec(hc, "URL-1e", "push URL differs from fetch URL -> H-records-url",
        url(push="git@github.com:other/records.git"), "H-records-url")
    vec(hc, "URL-1a", "record mode: an SSH URL not in host.json is fine (only the form)",
        url("git@github.com:owner/new.git", "git@github.com:owner/new.git"), None, mode="record", hj=lambda f: None)
    vec(hc, "URL-1a", "record mode: an https URL -> H-records-url",
        url("https://github.com/owner/records.git", "https://github.com/owner/records.git"), "H-records-url",
        mode="record", hj=lambda f: None)


# --------------------------------------------------------------------------------------- HC: the grammar

def bl(hc, row, name, text, want, line=None):
    try:
        res = hc.bootloader_config(text)
    except Exception as x:  # noqa: BLE001
        rec(row, name, False, "bootloader_config raised %r" % x)
        return
    cs = codes(res)
    if want is None:
        rec(row, name, cs == [], "codes %s" % cs)
        return
    ok = want in cs and (line is None or any(("line %d" % line) in m for c, m in res if c == want))
    rec(row, name, ok, "" if ok else "got %s, want %s%s" % (res, want, " at line %d" % line if line else ""))


def hc_grammar(hc):
    body = "BOOT_ORDER=0xf1\nFREEZE_VERSION=1\nNET_INSTALL_ENABLED=0\nNET_INSTALL_AT_POWER_ON=0\n"
    bl(hc, "H-8a", "[all] + the four keys -> accepted", CONFIG_OK, None)
    bl(hc, "H-8a", "no header + the four keys -> accepted", body, None)
    bl(hc, "H-8a", "comments, blank lines, CRLF and trailing blanks -> accepted",
       "# ours\r\n\r\n[all]  \r\n" + body.replace("\n", " \r\n"), None)
    bl(hc, "H-8b", "the [none] tail (0xf21 above, 0xf1 inside) -> BL-section",
       "[all]\nBOOT_ORDER=0xf21\nFREEZE_VERSION=1\nNET_INSTALL_ENABLED=0\nNET_INSTALL_AT_POWER_ON=0\n[none]\n"
       "BOOT_ORDER=0xf1\n", "BL-section", line=6)
    for sec in ("[gpio8=0]", "[partition=1]", "[0x12345678]", "[all]"):
        bl(hc, "H-8c", "a later %s section -> BL-section" % sec, CONFIG_OK + sec + "\nBOOT_ORDER=0xf1\n", "BL-section",
           line=6)
    bl(hc, "H-8c", "[gpio8=0] as the first line -> BL-section", "[gpio8=0]\n" + body, "BL-section", line=1)
    bl(hc, "H-8d", "BOOT_ORDER twice with the same value -> BL-dup", CONFIG_OK + "BOOT_ORDER=0xf1\n", "BL-dup", line=6)
    bl(hc, "H-8d", "BOOT_ORDER twice with another value -> BL-dup", CONFIG_OK + "BOOT_ORDER=0xf14\n", "BL-dup")
    bl(hc, "H-8e", "BOOT_ORDER=0xF1 (upper case) -> BL-value", CONFIG_OK.replace("0xf1", "0xF1"), "BL-value")
    bl(hc, "H-8e", "BOOT_ORDER=0x0f1 (same number) -> BL-value", CONFIG_OK.replace("0xf1", "0x0f1"), "BL-value")
    bl(hc, "H-8e", "FREEZE_VERSION=01 -> BL-value", CONFIG_OK.replace("FREEZE_VERSION=1", "FREEZE_VERSION=01"),
       "BL-value")
    bl(hc, "H-8f", "NET_INSTALL_AT_POWER_ON=1 -> BL-value",
       CONFIG_OK.replace("NET_INSTALL_AT_POWER_ON=0", "NET_INSTALL_AT_POWER_ON=1"), "BL-value")
    for k in ("BOOT_ORDER", "FREEZE_VERSION", "NET_INSTALL_ENABLED", "NET_INSTALL_AT_POWER_ON"):
        bl(hc, "H-8f", "%s missing -> BL-missing" % k,
           "".join(l + "\n" for l in CONFIG_OK.splitlines() if not l.startswith(k + "=")), "BL-missing")
    bl(hc, "H-8f", "NET_INSTALL_ENABLED=1 -> BL-value",
       CONFIG_OK.replace("NET_INSTALL_ENABLED=0", "NET_INSTALL_ENABLED=1"), "BL-value")
    # every explicitly forbidden family, a key that may be reviewed later (BOOT_UART) and an unknown one
    for k in ("HTTP_HOST=example.com", "HTTP_PORT=80", "TFTP_IP=10.0.0.1", "IMAGER_REPO_URL=http://x",
              "USB_MSD_DISCOVER_TIMEOUT=1", "PARTITION=2", "BOOT_WATCHDOG_PARTITION=2", "SIGNED_BOOT=1",
              "NETCONSOLE=1", "DHCP_TIMEOUT=45000", "NET_INSTALL_KEYBOARD_WAIT=900", "BOOT_UART=0", "UNKNOWN_KEY=1"):
        bl(hc, "H-8g", "%s -> BL-key" % k.split("=")[0], CONFIG_OK + k + "\n", "BL-key")
    for bad in ("boot_order=0xf1", "BOOT ORDER=0xf1", "BOOT_ORDER = 0xf1", "BOOT_ORDER=0xf1 0x1", "BOOT_ORDER",
                "BOOT_ORDER=a=b", "1BOOT=1", "include other.txt"):
        bl(hc, "H-8h", "line %r -> BL-line" % bad, CONFIG_OK + bad + "\n", "BL-line", line=6)
    bl(hc, "H-8h", "501 lines -> BL-size", CONFIG_OK + "# x\n" * 496, "BL-size")
    bl(hc, "H-8h", "500 lines -> accepted", CONFIG_OK + "# x\n" * 495, None)
    bl(hc, "H-8h", "more than 64 KiB -> BL-size", CONFIG_OK + "#" + "x" * 65536 + "\n", "BL-size")
    rec("H-8l", "ALLOWED has exactly the four keys with their values",
        getattr(hc, "ALLOWED", None) == {"BOOT_ORDER": "0xf1", "FREEZE_VERSION": "1", "NET_INSTALL_ENABLED": "0",
                                         "NET_INSTALL_AT_POWER_ON": "0"}, "ALLOWED %r" % getattr(hc, "ALLOWED", None))


def hc_shared(hc):
    """H-8k: judge's grammar verdict is bootloader_config's (one function), in both modes"""
    texts = ["[all]\nBOOT_ORDER=0xf21\n[none]\nBOOT_ORDER=0xf1\n", CONFIG_OK + "BOOT_ORDER=0xf1\n",
             CONFIG_OK.replace("0xf1", "0xF1"), CONFIG_OK + "HTTP_HOST=x\n", CONFIG_OK + "bad line\n"]
    ok, why = True, []
    for t in texts:
        f = clean(hc)
        f["hostfacts"]["config"] = t
        g = bool(hc.bootloader_config(t))
        for mode, h in (("sign", hostjson(f)), ("record", None)):
            j = "H-bl-grammar" in codes(hc.judge(f, h, mode=mode))
            if g != j:
                ok = False
                why.append((t[:30], mode, g, j))
    rec("H-8k", "judge refuses with H-bl-grammar exactly when bootloader_config refuses, sign and record", ok, why)


# ----------------------------------------------------------------------------------- HC: read_facts on a tree

def hc_read(hc):
    """read_facts on the real machine with overrides (HF-1c, HF-1d); H-9c through a fake /proc is in HX's spirit
    but needs no privileges: read_facts(root=<dir>) reads /proc, /etc, /sys, /run, /boot/firmware under <dir>."""
    d = tempfile.mkdtemp(prefix="hc-read.")
    try:
        mark = os.path.join(d, "vcgencmd-ran")
        bind = os.path.join(d, "bin")
        os.makedirs(bind)
        with open(os.path.join(bind, "vcgencmd"), "w") as f:
            f.write("#!/bin/sh\ntouch %s\necho fake\n" % mark)
        os.chmod(os.path.join(bind, "vcgencmd"), 0o755)
        old = os.environ["PATH"]
        os.environ["PATH"] = bind + os.pathsep + old
        try:
            facts = hc.read_facts(overrides={"model": "Raspberry Pi 500 Rev 1.0"})
        finally:
            os.environ["PATH"] = old
        rec("HF-1c", "read_facts() does not run vcgencmd (a marker fake first on PATH stays unused)",
            not os.path.exists(mark))
        rec("HF-1d", "read_facts(overrides=) replaces the overridden fact", facts.get("model") == "Raspberry Pi 500 Rev 1.0",
            "model %r" % facts.get("model"))
        rec("HF-1d", "facts not overridden come from the real machine (passwd holds root)",
            isinstance(facts.get("passwd"), str) and facts["passwd"].startswith("root:"), repr(facts.get("passwd"))[:80])
        rec("HF-1d", "the real machine has no /run/batman-host -> hostfacts None -> H-hostfacts",
            (facts.get("hostfacts") is not None) or "H-hostfacts" in codes(hc.judge(facts, None, mode="record")))
        # a fake root: pid 4242 is listed but vanished before its status was read
        root = os.path.join(d, "root")
        for p in ("proc/4241", "proc/4242", "proc/net", "etc", "sys/class/net", "sys/class/bluetooth", "run",
                  "boot/firmware"):
            os.makedirs(os.path.join(root, p))
        open(os.path.join(root, "proc/4241/status"), "w").write("Name:\tbash\nUid:\t1000\t1000\t1000\t1000\n")
        open(os.path.join(root, "proc/4241/comm"), "w").write("bash\n")
        for n in ("tcp", "tcp6", "udp", "udp6"):
            open(os.path.join(root, "proc/net", n), "w").write(HDR4 + "\n")
        open(os.path.join(root, "proc/swaps"), "w").write("Filename Type Size Used Priority\n")
        open(os.path.join(root, "etc/login.defs"), "w").write("UID_MIN 1000\nUID_MAX 60000\n")
        open(os.path.join(root, "etc/passwd"), "w").write("signer:x:1000:1000::/home/signer:/bin/sh\n")
        try:
            ff = hc.read_facts(root=root)
            procs = ff.get("procs")
            rec("H-9c", "a process that vanished while read is skipped, the others are read",
                isinstance(procs, list) and [1000, "bash"] in [list(p) for p in procs], "procs %r" % procs)
        except Exception as x:  # noqa: BLE001
            rec("H-9c", "a process that vanished while read is skipped, the others are read", False, repr(x))
        os.remove(os.path.join(root, "proc/net/tcp"))
        try:
            ff = hc.read_facts(root=root)
            rec("H-9a", "/proc/net/tcp missing on a fake root -> the fact is None -> H-unreadable",
                (ff.get("net") or {}).get("tcp") is None and "H-unreadable" in codes(hc.judge(ff, None, mode="record")))
        except Exception as x:  # noqa: BLE001
            rec("H-9a", "/proc/net/tcp missing on a fake root -> the fact is None -> H-unreadable", False, repr(x))
    finally:
        shutil.rmtree(d, ignore_errors=True)


# ----------------------------------------------------------------------------------------------- HX: real

def sh(*a, inp=None):
    return subprocess.run(a, capture_output=True, text=True, input=inp)


def hx(hc):
    if sh("sudo", "-n", "true").returncode != 0:
        for row in ("H-2a", "H-3a", "H-4a", "AC-1b"):
            rec(row, "HX black-box (needs passwordless sudo, as on the CI runner)", False, "sudo -n is not available")
        return
    me = os.environ.get("USER") or sh("id", "-un").stdout.strip()
    base = {"signer": me}

    def real(**more):
        o = dict(base)
        o.update(more)
        return hc.judge(hc.read_facts(overrides=o), None, mode="record")

    def names(res, code):
        return " ".join(m for c, m in res if c == code)

    user = "hx405tmp"
    sh("sudo", "-n", "userdel", "-r", user)
    before = real()
    r = sh("sudo", "-n", "useradd", "-M", "-K", "UID_MIN=1000", "-s", "/bin/sh", user)
    try:
        after = real()
        rec("H-2a", "useradd of a normal account -> H-account names it (it did not before)",
            r.returncode == 0 and user not in names(before, "H-account") and user in names(after, "H-account"),
            "useradd rc %d: %s" % (r.returncode, r.stderr.strip()[-100:]))
        uid = sh("id", "-u", user).stdout.strip()
        p = subprocess.Popen(["sudo", "-n", "-u", user, "sleep", "30"])
        try:
            for _ in range(50):
                if sh("pgrep", "-u", user, "sleep").returncode == 0:
                    break
                sh("sleep", "0.1")
            res = real()
            rec("H-3a", "a process of that account -> H-process names its uid", uid and uid in names(res, "H-process"),
                names(res, "H-process")[:200])
        finally:
            sh("sudo", "-n", "pkill", "-u", user, "sleep")
            p.wait()
    finally:
        sh("sudo", "-n", "userdel", "-r", user)
    lport = 47405
    before = real()
    p = subprocess.Popen(["python3", "-c", "import socket,time;s=socket.socket();s.setsockopt(1,2,1);"
                          "s.bind(('0.0.0.0',%d));s.listen();time.sleep(20)" % lport])
    try:
        for _ in range(50):
            if (":%04X" % lport) in open("/proc/net/tcp").read():
                break
            sh("sleep", "0.1")
        res = real()
        rec("H-4a", "a socket listening on 0.0.0.0:%d -> H-listen names the port" % lport,
            str(lport) in names(res, "H-listen") and str(lport) not in names(before, "H-listen"),
            names(res, "H-listen")[:200])
    finally:
        p.kill()
        p.wait()
    res = real()
    rec("AC-1b", "this machine's passwordless sudo is a real fact -> H-sudo", "H-sudo" in codes(res), codes(res))


def main():
    hc, why = load()
    if hc is None:
        for row in ("H-1a", "H-1b", "H-1c", "H-2a", "H-2b", "H-3a", "H-3b", "H-4a", "H-4b", "H-4c", "H-4d", "H-4e",
                    "H-5", "H-6", "H-7a", "H-7b", "H-8a", "H-8b", "H-8c", "H-8d", "H-8e", "H-8f", "H-8g", "H-8h",
                    "H-8i", "H-8j", "H-8k", "H-8l", "H-9a", "H-9b", "H-9c", "H-13a", "H-14a", "H-14b", "AC-1a",
                    "AC-1b", "AC-1c", "HF-1a", "HF-1b", "HF-1c", "HF-1d", "OW-6", "URL-1a", "URL-1b", "URL-1c",
                    "URL-1d", "URL-1e"):
            rec(row, "scripts/lib/hostcheck.py", False, why)
    else:
        for part in (hc_h, hc_grammar, hc_shared, hc_read, hx):
            try:
                part(hc)
            except Exception as x:  # noqa: BLE001 — a harness error in one part is a FAIL of that part
                rec("HARNESS", "%s ran to the end" % part.__name__, False, repr(x)[:300])
    bad = [r for r in results if not r[2]]
    for row, name, ok, why in results:
        print("%s %s %s%s" % ("PASS" if ok else "FAIL", row, name, (" -> " + why) if why else ""))
    print("hostcheck-405: %d pass, %d fail, %d run" % (len(results) - len(bad), len(bad), len(results)))
    sys.exit(0 if results and not bad else 1)


if __name__ == "__main__":
    main()
