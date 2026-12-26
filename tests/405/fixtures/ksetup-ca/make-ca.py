#!/usr/bin/env python3
"""tests/405/fixtures/ksetup-ca/make-ca.py — a TEST attestation CA hierarchy for the k-setup tests (KS rows of the
#405 B signing-host trace). Nothing here is Yubico material: every name starts with "Batman Test", every private key
is derived from a public name (sha256 of "batman-test-ksetup-ca/<name>"), so anyone can sign with it — trusted by
nothing but the tests. The real Yubico CA certificates are public and are pinned by SHA-256 in scripts/lib/yubico_ca.py
(product), never copied here.

Shapes (the same shapes the design fixes for the real chain, with test names):
  firmware >= 5.7.4:     9C attestation <- F9 <- PIV Attestation {A,B} 1 <- Attestation Intermediate {A,B} 1 <- Root 1
  firmware 5.7.0-5.7.3:  9C attestation <- F9 <- PIV Root CA Serial 263751
Certificates the product must NOT use to build a chain sit in the bundle under "other" (the real
yubico-intermediate.pem also carries OpenPGP / FIDO intermediates): OpenPGP Attestation A 1 (under Intermediate A 1)
and an extra layer under PIV Attestation B 1. "PIV Attestation B2 1" has no CA flag; it is in no bundle by default
(a test builds a bundle variant with it). A foreign root and its PIV intermediate are in no bundle.

F9 variants (per-device attestation certificates; the simulated card signs the 9C attestation with the F9 key):
  f9-good (under PIV B 1), f9-piv-a (under PIV A 1), f9-legacy (under the legacy root), f9-openpgp, f9-skip (directly
  under Intermediate A 1), f9-extra (under the extra layer), f9-noca (under PIV B 1, no CA flag), f9-b2 (under the
  no-CA PIV B2 1), f9-foreign (under the foreign PIV intermediate).

Output (this directory): <name>.pem for every certificate, bundle.json (role -> list of file names), f9.json
(variant -> {"cert": file, "key": scalar hex}). Run: python3 make-ca.py [outdir]. Key material and certificate
contents are deterministic; the signatures are deterministic too where the installed cryptography supports RFC 6979
(ecdsa_deterministic), else they differ between runs (the tests do not depend on the bytes).
"""
import datetime
import hashlib
import json
import os
import sys

from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.x509.oid import NameOID

N = 0xFFFFFFFF00000000FFFFFFFFFFFFFFFFBCE6FAADA7179E84F3B9CAC2FC632551
NB = datetime.datetime(2020, 1, 1, tzinfo=datetime.timezone.utc)
NA = datetime.datetime(2099, 12, 31, 23, 59, 59, tzinfo=datetime.timezone.utc)


def scalar(name):
    return int.from_bytes(hashlib.sha256(("batman-test-ksetup-ca/" + name).encode()).digest(), "big") % (N - 1) + 1


def key(name):
    return ec.derive_private_key(scalar(name), ec.SECP256R1())


def sign(builder, k):
    try:
        return builder.sign(k, hashes.SHA256(), ecdsa_deterministic=True)
    except TypeError:  # older cryptography: no RFC 6979 switch
        return builder.sign(k, hashes.SHA256())


def cert(name, cn, issuer_name, issuer_cn, ca, serial):
    k = key(name)
    ik = key(issuer_name)
    b = (x509.CertificateBuilder()
         .subject_name(x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, cn)]))
         .issuer_name(x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, issuer_cn)]))
         .public_key(k.public_key())
         .serial_number(serial)
         .not_valid_before(NB)
         .not_valid_after(NA)
         .add_extension(x509.BasicConstraints(ca=ca, path_length=None), critical=True))
    return sign(b, ik)


# name -> (common name, issuer name, CA flag)
TREE = [
    ("root", "Batman Test Attestation Root 1", "root", True),
    ("int-a", "Batman Test Attestation Intermediate A 1", "root", True),
    ("int-b", "Batman Test Attestation Intermediate B 1", "root", True),
    ("piv-a", "Batman Test PIV Attestation A 1", "int-a", True),
    ("piv-b", "Batman Test PIV Attestation B 1", "int-b", True),
    ("piv-b2-noca", "Batman Test PIV Attestation B2 1", "int-b", False),
    ("openpgp", "Batman Test OpenPGP Attestation A 1", "int-a", True),
    ("extra", "Batman Test Extra Layer 1", "piv-b", True),
    ("legacy-root", "Batman Test PIV Root CA Serial 263751", "legacy-root", True),
    ("foreign-root", "Batman Test Foreign Root", "foreign-root", True),
    ("foreign-piv", "Batman Test Foreign PIV Attestation 1", "foreign-root", True),
    ("f9-good", "Batman Test F9 good", "piv-b", True),
    ("f9-piv-a", "Batman Test F9 piv-a", "piv-a", True),
    ("f9-legacy", "Batman Test F9 legacy", "legacy-root", True),
    ("f9-openpgp", "Batman Test F9 openpgp", "openpgp", True),
    ("f9-skip", "Batman Test F9 skip", "int-a", True),
    ("f9-extra", "Batman Test F9 extra", "extra", True),
    ("f9-noca", "Batman Test F9 noca", "piv-b", False),
    ("f9-b2", "Batman Test F9 b2", "piv-b2-noca", True),
    ("f9-foreign", "Batman Test F9 foreign", "foreign-piv", True),
]

BUNDLE = {
    "roots": ["root.pem"],
    "attestation_intermediates": ["int-a.pem", "int-b.pem"],
    "piv_intermediates": ["piv-a.pem", "piv-b.pem"],
    "legacy_roots": ["legacy-root.pem"],
    "other": ["openpgp.pem", "extra.pem"],
}


def main():
    out = sys.argv[1] if len(sys.argv) > 1 else os.path.dirname(os.path.abspath(__file__))
    os.makedirs(out, exist_ok=True)
    cn = {n: c for n, c, _i, _ca in TREE}
    for serial, (n, c, issuer, ca) in enumerate(TREE, start=0x405B01):
        der = cert(n, c, issuer, cn[issuer], ca, serial)
        with open(os.path.join(out, n + ".pem"), "wb") as f:
            f.write(der.public_bytes(serialization.Encoding.PEM))
    with open(os.path.join(out, "bundle.json"), "w") as f:
        json.dump(BUNDLE, f, indent=1, sort_keys=True)
        f.write("\n")
    f9 = {n: {"cert": n + ".pem", "key": "%064x" % scalar(n)} for n, _c, _i, _ca in TREE if n.startswith("f9-")}
    with open(os.path.join(out, "f9.json"), "w") as f:
        json.dump(f9, f, indent=1, sort_keys=True)
        f.write("\n")
    print("make-ca: %d certificates in %s" % (len(TREE), out))


if __name__ == "__main__":
    main()
