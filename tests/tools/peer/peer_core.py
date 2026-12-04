"""peer_core — the session layer of peer.py (docs/design/254-h23-harness.md §4.8): one connection to the node's
batman-provd as the provisioning app would make it (Noise initiator, GATT framing, request envelopes).

Implemented independently of provd: Noise = noiseprotocol (provd uses flynn/noise), CBOR = cbor2 + verify.det_dumps.
"""
import cbor2
from noise.connection import Keypair, NoiseConnection

import transport_sock as ts
import verify

NX = b"Noise_NX_25519_ChaChaPoly_SHA256"
NXPSK = b"Noise_NXpsk0_25519_ChaChaPoly_SHA256"


def prologue(hint=""):
    """219 §3.2: "batman-prov/1" 0 "ble" 0 device_hint."""
    return b"batman-prov/1\x00ble\x00" + hint.encode()


class ProtocolError(Exception):
    pass


class Peer:
    def __init__(self, t, frame=20):
        self.t, self.frame = t, frame
        self.r = ts.Reassembler()
        self.id, self.h, self.cert, self.noise, self.msg2 = 0, None, None, None, None

    def read_ctl(self, which):
        """CTRL / STATUS over the frame socket (before the handshake)."""
        self.t.send(bytes([which]))
        b = self.t.recv(5)
        if b[0] == ts.CTL_ERROR:
            return {"att_error": b[1]}
        if b[0] != which:
            raise ProtocolError("control reply 0x%02x" % b[0])
        return cbor2.loads(b[1:])

    def send_msg(self, m):
        for f in ts.split(m, self.frame):
            self.t.send(f)

    def recv_msg(self, timeout=10.0):
        while True:
            m = self.r.push(self.t.recv(timeout))
            if m is not None:
                return m

    def handshake(self, psk=None, hint="", e_priv=None):
        """True = the session opened; False = msg2 did not decrypt (the node's same-length decoy for a wrong key)."""
        c = NoiseConnection.from_name(NXPSK if psk else NX)
        c.set_as_initiator()
        c.set_prologue(prologue(hint))
        if psk:
            c.set_psks(psk)
        if e_priv:
            c.set_keypair_from_private_bytes(Keypair.EPHEMERAL, e_priv)
        c.start_handshake()
        self.send_msg(c.write_message(b""))
        self.msg2 = self.recv_msg()
        # noiseprotocol 0.3.1 deletes handshake_state once the handshake completes: keep a reference to it so the
        # remote static of THIS handshake (s_node) can be read afterwards (254-h4 §4.1; checked by nodecert.identify)
        hs = c.noise_protocol.handshake_state
        try:
            payload = c.read_message(self.msg2)
        except Exception:  # noqa: BLE001 — an unopened msg2 is a result, not a crash
            return False
        self.noise, self.h, self.cert, self.cert_raw = c, c.get_handshake_hash(), cbor2.loads(payload), bytes(payload)
        self.rs = bytes(hs.rs.public_bytes)
        return True

    def identify(self, pinned_cert_der, root=None):
        """Raise nodecert.NotTarget unless this handshake reached the node whose certificate is pinned AND the node
        proved its key for this connection (id/prove, #255 impl §2.6). Call it after handshake() returned True and
        BEFORE any other request; nothing is sent when the node_cert is not the target's."""
        import nodecert
        self.info = nodecert.check(self.cert_raw, self.rs, root)
        if self.info["cert"] != pinned_cert_der:
            raise nodecert.NotTarget("the certificate is not the pinned target (device %s)" % self.info["device_id"])
        self.prove()
        return self.info["device_id"]

    def first_contact(self, expected_device_id, root=None):
        """The unclaimed path: the node id read over ssh instead of a pinned certificate. -> certificate DER to pin."""
        import nodecert
        self.info = nodecert.check(self.cert_raw, self.rs, root)
        if self.info["device_id"] != expected_device_id:
            raise nodecert.NotTarget("device_id %s is not the node read over ssh (%s)"
                                     % (self.info["device_id"], expected_device_id))
        self.prove()
        return self.info["cert"]

    def prove(self):
        """id/prove: the first request of a connection, once. ProveRefused = the node gave an error code (busy,
        rate) and said nothing about itself; NotTarget = it answered and the proof is wrong."""
        import nodecert
        st, body = self.request("id/prove")
        if st != 0:
            raise nodecert.ProveRefused(st)
        nodecert.verify_proof(self.info, self.h, body)

    def envelope(self, typ, body=None, extra=None):
        self.id += 1
        env = {0: [1, 0], 1: self.id, 2: typ, 3: body if body is not None else {}}
        env.update(extra or {})
        return verify.det_dumps(env)

    def send_env(self, raw):
        self.send_msg(self.noise.encrypt(raw))

    def recv_env(self, timeout=10.0):
        return cbor2.loads(self.noise.decrypt(self.recv_msg(timeout)))

    def request(self, typ, body=None, extra=None, timeout=10.0):
        """(status, body-or-error) of one request."""
        raw = self.envelope(typ, body, extra)
        self.last_env = raw
        self.send_env(raw)
        resp = self.recv_env(timeout)
        if resp.get(1) != self.id:
            raise ProtocolError("response id %r, request %d" % (resp.get(1), self.id))
        return resp.get(4), resp.get(3, resp.get(5))

    @property
    def device_id(self):
        return self.cert[7].hex()
