package node

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"os"
	"testing"

	"golang.org/x/crypto/chacha20poly1305"

	"batman-prov/cbor"
	"batman-prov/cose"
	"batman-prov/proto"
)

// Test helpers kept from the v1 wireless-transaction tests (removed in SL-3 S7 with the v1 path): real signed /
// encrypted network objects (219 §7) and small file helpers, used by the R tests.

func sign1(t testing.TB, key *ecdsa.PrivateKey, ct, label string, payload cbor.Map) any {
	t.Helper()
	prot, _ := cbor.Encode(cbor.M(1, int64(-7), 3, ct))
	pl, _ := cbor.Encode(payload)
	ss, _ := cbor.Encode([]any{"Signature1", prot, []byte(label), pl})
	sig, err := proto.SignES256(key, ss)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := cbor.Encode(cbor.Tag{Num: 18, V: []any{prot, cbor.Map{}, pl, sig}})
	x, err := cbor.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func objHash(t testing.TB, item any) []byte {
	s, err := cose.Sign1Payload(item, cose.CTNetcfg, proto.LabelNetcfg)
	if err != nil {
		t.Fatal(err)
	}
	return s.ObjectHash
}

type netv struct {
	nid     []byte
	ver     uint64
	meshID  string
	ch      uint64
	sae     string
	admins  []*ecdsa.PrivateKey // this version's admin set (key 8)
	signer  *ecdsa.PrivateKey   // signs the config and the secrets (the previous version's admin; v1: self)
	prev    any                 // the previous config (for key 3)
	cfg     any
	secrets any
	members any // this version's member_list (254-net-update-members §2.2-3)
	// overrides for the negative tests (zero = the normal object)
	cc        string            // net_config key 5 ("US" when empty)
	noCC      bool              // no key 5
	secNid    []byte            // net_secrets key 1
	secVer    uint64            // net_secrets key 2
	secTarget []byte            // net_secrets key 3 (this node's DAC hash when nil)
	secSigner *ecdsa.PrivateKey // signs the net_secrets (signer when nil)
	memSigner *ecdsa.PrivateKey // signs the member_list (signer when nil)
	memNid    []byte            // member_list key 1
	memVer    uint64            // member_list key 2
}

func (r *rig) mkNet(v *netv) *netv {
	t := r.t
	var ad []any
	for _, k := range v.admins {
		ad = append(ad, pub(k))
	}
	cc := v.cc
	if cc == "" {
		cc = "US"
	}
	var prev any
	if v.prev != nil {
		prev = objHash(t, v.prev)
	}
	pl := cbor.M(1, v.nid, 2, v.ver, 3, prev, 5, cc, 6, cbor.M(1, v.meshID, 2, v.ch), 8, ad)
	if v.noCC {
		pl = cbor.M(1, v.nid, 2, v.ver, 3, prev, 6, cbor.M(1, v.meshID, 2, v.ch), 8, ad)
	}
	v.cfg = sign1(t, v.signer, cose.CTNetcfg, proto.LabelNetcfg, pl)
	mnid, mver, ms := v.nid, v.ver, v.signer
	if v.memNid != nil {
		mnid = v.memNid
	}
	if v.memVer != 0 {
		mver = v.memVer
	}
	if v.memSigner != nil {
		ms = v.memSigner
	}
	v.members = sign1(t, ms, cose.CTMembers, proto.LabelMembers, cbor.M(1, mnid, 2, mver, 3, nil, 4, []any{}, 5, []any{}, 6, []any{}, 7, []any{}))
	snid, sver := v.nid, v.ver
	if v.secNid != nil {
		snid = v.secNid
	}
	if v.secVer != 0 {
		sver = v.secVer
	}
	nroot := make32(9)
	// net_secrets: COSE_Encrypt to this node (ECDH-ES + HKDF-256, ChaCha20/Poly1305), as cose.Decrypt opens it
	dacHash := sha256.Sum256(r.ks.DACPub())
	other := append(append([]byte(nil), snid...), byte(sver>>24), byte(sver>>16), byte(sver>>8), byte(sver))
	eph, _ := ecdh.P256().GenerateKey(rand.Reader)
	z, err := proto.ECDHX(eph, r.ks.ECDHPub())
	if err != nil {
		t.Fatal(err)
	}
	rprot, _ := cbor.Encode(cbor.M(1, int64(-25)))
	cek := proto.HKDF32(z, cose.KDFContext(dacHash[:], rprot, other))
	prot, _ := cbor.Encode(cbor.M(1, uint64(24)))
	aad, _ := cbor.Encode([]any{"Encrypt", prot, []byte(proto.LabelSecrets)})
	aead, _ := chacha20poly1305.New(cek)
	iv := rnd(chacha20poly1305.NonceSize)
	pt, _ := cbor.Encode(cbor.M(1, []byte(v.sae), 2, nroot))
	ep := eph.PublicKey().Bytes()
	enc := cbor.Tag{Num: 96, V: []any{prot, cbor.M(5, iv), aead.Seal(nil, iv, pt, aad),
		[]any{[]any{rprot, cbor.M(int64(-1), cbor.M(1, uint64(2), int64(-1), uint64(1), int64(-2), ep[1:33], int64(-3), ep[33:])), []byte{}}}}}
	tgt, ss := dacHash[:], v.signer
	if v.secTarget != nil {
		tgt = v.secTarget
	}
	if v.secSigner != nil {
		ss = v.secSigner
	}
	v.secrets = sign1(t, ss, cose.CTSecrets, proto.LabelSecrets, cbor.M(1, snid, 2, sver, 3, tgt, 4, enc))
	return v
}

func newKey() *ecdsa.PrivateKey { k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader); return k }

// step: one update step of v (219-protocol.cddl update-step); the last step carries v's secrets
func step(v *netv, last bool) cbor.Map {
	if last {
		return cbor.M(1, v.cfg, 2, v.members, 3, v.secrets)
	}
	return cbor.M(1, v.cfg, 2, v.members)
}

func (r *rig) v1Net() *netv {
	a := newKey()
	return r.mkNet(&netv{nid: make32(4)[:16], ver: 1, meshID: "m1", ch: 28, sae: "sae-v1-pass", admins: []*ecdsa.PrivateKey{a}, signer: a})
}

func writeFile(t *testing.T, p string, b []byte) {
	t.Helper()
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(p string) ([]byte, error) { return os.ReadFile(p) }

func removeFile(p string) { _ = os.Remove(p) }

// request senders through the dispatcher (they reach the R verbs the same way)
func (r *rig) applyJoin(v *netv) int {
	c, _ := r.call("net.apply", cbor.M(1, r.h, 2, r.envelope("network/join", cbor.M(1, v.cfg, 3, v.secrets), r.owner)))
	return c
}

// applyUpdate sends network/update with versions vs (the last one carries its secrets)
func (r *rig) applyUpdate(vs ...*netv) int {
	var chain []any
	for i, v := range vs {
		chain = append(chain, step(v, i == len(vs)-1))
	}
	return r.applyUpdateBody(cbor.M(1, chain))
}

func (r *rig) applyUpdateBody(body cbor.Map) int {
	raw, _ := cbor.Encode(cbor.M(0, []any{uint64(1), uint64(0)}, 1, uint64(9), 2, "network/update", 3, body))
	c, _ := r.call("net.apply", cbor.M(1, r.h, 2, raw))
	return c
}

func (r *rig) leave() int {
	c, _ := r.call("network.leave", cbor.M(1, r.h, 2, r.envelope("network/leave", cbor.M(), r.owner)))
	return c
}

func (r *rig) sshSet() int {
	c, _ := r.call("ssh_keys.set", cbor.M(1, r.h, 2, r.envelope("ssh_keys/set", cbor.M(1, []any{"ssh-ed25519 AAAAx o"}), r.owner)))
	return c
}

func (r *rig) ownerAdd() int {
	o, e := newKey(), newKey()
	se, _ := proto.SignES256(o, append([]byte(proto.LabelOwnerEnc), pub(e)...))
	c, _ := r.call("owner.add", cbor.M(1, r.h, 2, r.envelope("owner/add", cbor.M(1, pub(o), 2, pub(e), 3, se), r.owner)))
	return c
}

// v2Of / v3Of: the next versions of v1 with the same admin (overrides via mod)
func (r *rig) next(prev *netv, ver uint64, mod func(v *netv)) *netv {
	v := &netv{nid: prev.nid, ver: ver, meshID: "m" + string(rune('0'+ver)), ch: 36, sae: "sae-v" + string(rune('0'+ver)) + "-pass",
		admins: prev.admins, signer: prev.admins[0], prev: prev.cfg}
	if mod != nil {
		mod(v)
	}
	return r.mkNet(v)
}

func otherNid() []byte { return make32(7)[:16] }

func mustEnc(m cbor.Map) []byte { b, _ := cbor.Encode(m); return b }

func noPassword(t *testing.T, res interface{ Get(any) (any, bool) }) {
	t.Helper()
	if _, ok := res.Get(3); ok {
		t.Fatal("a password was handed out")
	}
}

// replayEnv: ONE nonce gives both the CheckMac nonce and the owner-op's nonce_helper (claim.replay takes the newest
// unused node nonce for h, so r.envelope's own nonce call would break the CheckMac)
func (r *rig) replay() (int, interface{ Get(any) (any, bool) }) {
	nn, nh := r.nonce()
	body := cbor.M(1, r.claimResp(nn, pub(r.owner)))
	ah, _ := proto.ArgsHash(body)
	in, _ := proto.OwnerOpInput(r.h, nh, "claim/replay", ah)
	sig, _ := proto.SignES256(r.owner, in)
	b := append(cbor.Map(nil), body...)
	b = append(b, cbor.Entry{K: uint64(31), V: cbor.M(1, "claim/replay", 2, sig)})
	raw, _ := cbor.Encode(cbor.M(0, []any{uint64(1), uint64(0)}, 1, uint64(9), 2, "claim/replay", 3, b))
	c, res := r.call("claim.replay", cbor.M(1, r.h, 2, raw))
	return c, res
}

func (r *rig) reset() (int, interface{ Get(any) (any, bool) }) {
	c, res := r.call("root_password.reset", cbor.M(1, r.h, 2, r.envelope("root_password/reset", cbor.M(), r.owner)))
	return c, res
}

// claimedRig: a claimed node on R (SL-3 S7: the v1 claim that made it is gone)
func claimedRig(t testing.TB) *rig {
	tt, ok := t.(*testing.T)
	if !ok {
		t.Fatal("claimedRig needs a *testing.T")
	}
	r, _ := rRigClaimed(tt)
	return r
}

// settings.set through the owner-op path (254-p3-impl §3.3): codes + the reason in the error body
func (r *rig) settingsSet(body cbor.Map) (int, cbor.Map) {
	return r.call("settings.set", cbor.M(1, r.h, 2, r.envelope("settings/set", body, r.owner)))
}

func reasonOf(m cbor.Map) uint64 {
	v, _ := m.Get(1)
	u, _ := v.(uint64)
	return u
}

// rKeys: the ssh keys of R's effective state (claimedRig; SL-3 S4 ssh_keys.set writes R)
func (r *rig) rKeys() []string {
	a, _ := r.s4.store.Effective()
	if a == nil {
		return nil
	}
	return append([]string(nil), a.SSHKeys...)
}
