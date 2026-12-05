package provd

// #255 owner factory reset, provd side (docs/design/255-owner-reset.md §5; trace rows P1-P3).
//
//	FR-P1  only an owner session may send `reset`; it goes to the helper verb `reset` as the whole original envelope
//	FR-P2  the helper's codes and its reply body reach the app as §5 says
//	FR-G12 behind the real helper and store: after the commit provd advertises "unclaimed", the owner's session is
//	       closed, and a new phone's claim is refused until the reboot

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
	"time"

	"batman-prov/cbor"
	"batman-prov/proto"
)

// resetBody: an owner-op body for `reset` (no arguments, key 31 = the signed op). The fake helper does not verify.
func resetBody() cbor.Map {
	return cbor.M(31, cbor.M(1, "reset", 2, randB(64)))
}

// FR-P1. Negative controls: "reset" missing from allowed[RoleOwner] -> the owner gets E_FORBIDDEN; "reset" added to
// another role -> the helper is called for it; the forward entry missing or the special case of route() kept -> the
// helper never sees the envelope.
func TestResetOnlyTheOwnerAndTheWholeEnvelope(t *testing.T) {
	k, pub := ownerKey(t)
	f, psks := claimedHelper(t, pub)
	f.state = "claimed"
	f.set(func(f *fakeHelper) {
		f.handler = func(v string, a cbor.Map) (int, cbor.Map, bool) {
			if v == "reset" {
				return 0, cbor.M(5, uint64(5), 6, uint64(150)), true
			}
			return 0, nil, false
		}
	})
	s := startServer(t, f, TestEnv{})

	refused := func(role string, p *phone) {
		t.Helper()
		if code, det := p.do("reset", resetBody()); code != EForbidden || len(det) != 0 {
			t.Errorf("%s: reset answered %d %v, want E_FORBIDDEN without details", role, code, det)
		}
		if n := f.count("reset"); n != 0 {
			t.Fatalf("%s: the helper got %d reset call(s)", role, n)
		}
	}
	// anonymous: an unclaimed node's session (a claimed node opens none without a credential)
	fu := newFakeHelper(t)
	su := startServer(t, fu, TestEnv{})
	anon := dial(t, su)
	if !anon.handshake(devID, nil) {
		t.Fatal("NX handshake")
	}
	if code, det := anon.do("reset", resetBody()); code != EForbidden || len(det) != 0 || fu.count("reset") != 0 {
		t.Errorf("anonymous: reset answered %d %v (helper calls %d), want E_FORBIDDEN without details", code, det, fu.count("reset"))
	}
	cand := dial(t, s)
	if !cand.handshake("", psks[0]) || cand.s.Role() != RoleCandidate {
		t.Fatal("psk_owner handshake")
	}
	refused("candidate", cand)
	mem := dial(t, s)
	if !mem.handshake("", psks[4]) || mem.s.Role() != RoleMember {
		t.Fatal("psk_member handshake")
	}
	refused("member", mem)
	re := dial(t, s)
	if !re.handshake("", psks[5]) || re.s.Role() != RoleReacquire {
		t.Fatal("psk_replay handshake")
	}
	refused("re-acquire", re)

	own := dial(t, s)
	if !own.handshake("", psks[0]) {
		t.Fatal("psk_owner handshake (owner)")
	}
	if code, _ := own.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, k, own.h, kidOf(pub)))); code != 0 {
		t.Fatalf("auth/owner %d", code)
	}
	env := own.env("reset", resetBody())
	own.sendEnv(env)
	r := own.resp(3 * time.Second)
	if st, _ := r.Get(4); st != uint64(0) {
		t.Fatalf("the owner's reset: %v", r)
	}
	bv, _ := r.Get(3)
	body, _ := bv.(cbor.Map)
	if len(body) != 2 {
		t.Fatalf("reset reply body %v, want only {5, 6}", body)
	}
	if v, _ := body.Get(5); v != uint64(5) {
		t.Errorf("reboot_in_s %v", v)
	}
	if v, _ := body.Get(6); v != uint64(150) {
		t.Errorf("expected_down_s %v", v)
	}
	a := f.last("reset")
	if v, _ := a.Get(2); !bytes.Equal(v.([]byte), env) {
		t.Fatal("the helper verb reset did not get the original envelope")
	}
	if v, _ := a.Get(1); !bytes.Equal(v.([]byte), own.h) {
		t.Fatal("the helper verb reset did not get this session's h")
	}
	if f.count("reset") != 1 {
		t.Fatalf("reset calls %d", f.count("reset"))
	}
}

// FR-P1, idempotency key: `reset` carries no secret, so an idem key is E_UNSUPPORTED{idem} as for every other type,
// and the helper is not called.
func TestResetWithAnIdemKey(t *testing.T) {
	k, pub := ownerKey(t)
	f, psks := claimedHelper(t, pub)
	s := startServer(t, f, TestEnv{})
	p := dial(t, s)
	p.handshake("", psks[0])
	p.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, k, p.h, kidOf(pub))))
	code, det := p.do("reset", resetBody(), 7, bytes.Repeat([]byte{1}, 16))
	if v, _ := det.Get(1); code != EUnsupported || v != "idem" {
		t.Fatalf("reset with an idem key: %d %v", code, det)
	}
	if f.count("reset") != 0 {
		t.Fatal("the helper was called")
	}
}

// FR-P2: the helper's answer -> the app's (design §5 table). Negative control: a special case that turns any of
// these into another code, or adds a reason, fails its line.
func TestResetCodeMapping(t *testing.T) {
	k, pub := ownerKey(t)
	f, psks := claimedHelper(t, pub)
	var answer int
	f.set(func(f *fakeHelper) {
		f.handler = func(v string, a cbor.Map) (int, cbor.Map, bool) {
			if v == "reset" {
				return answer, cbor.M(), true
			}
			return 0, nil, false
		}
	})
	s := startServer(t, f, TestEnv{})
	p := dial(t, s)
	p.handshake("", psks[0])
	if code, _ := p.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, k, p.h, kidOf(pub)))); code != 0 {
		t.Fatalf("auth/owner %d", code)
	}
	for _, c := range []struct {
		what   string
		helper int
		want   int
	}{
		{"the signature is not the owner's / the node is in a network", hEForbidden, EForbidden},
		{"a change is in progress", hEBusy, EBusy},
		{"p5 cannot be written", hEStorage, EStorage},
		{"silenced / reset already committed", hEState, ERejected},
		{"an old helper without the verb answers a schema error", hESchema, ERejected},
	} {
		f.set(func(*fakeHelper) { answer = c.helper })
		code, det := p.do("reset", resetBody())
		if code != c.want || len(det) != 0 {
			t.Errorf("%s: helper %d -> %d %v, want %d without details", c.what, c.helper, code, det, c.want)
		}
	}
	if f.count("reset") != 5 {
		t.Fatalf("reset calls %d, want 5", f.count("reset"))
	}
}

// FR-P1 over the HTTP channel (8095): the owner's reset is forwarded there too (it is not one of the BLE-only actions).
func TestResetOverHTTP(t *testing.T) {
	h := &hfield{healthy: true}
	windowField(h)
	r := newHTTPRig(t, h)
	h.set(func(*hfield) {
		r.extra = func(verb string, args cbor.Map) (int, cbor.Map, bool) {
			if verb == "reset" {
				return 0, cbor.M(5, uint64(5), 6, uint64(150)), true
			}
			return 0, nil, false
		}
	})
	r.waitListening(true, "window")
	p := r.owner()
	code, body := p.do("reset", resetBody())
	if v, _ := body.Get(5); code != 0 || v != uint64(5) {
		t.Fatalf("reset over HTTP: %d %v", code, body)
	}
	if r.f.count("reset") != 1 {
		t.Fatalf("reset calls %d", r.f.count("reset"))
	}
}

// FR-G12 (trace P3): the real node, store and helper behind the real provd. After the owner's reset: the reply says
// when the node reboots; provd's next poll advertises "unclaimed" and closes the owner's session; a new phone's
// claim/begin + claim/finish is refused with E_REJECTED (the R1 rule) and the node stays unowned until the reboot.
// Negative control: remove the R1 rule in node/sl3.go (dispatchR) -> claim/finish succeeds here -> FAIL.
func TestRealHelperResetThenClaimRefused(t *testing.T) {
	path, K := realHelper(t)
	s := startOn(t, path)
	s.mu.Lock()
	did := s.c.deviceID
	s.mu.Unlock()
	sk, pub := ownerKey(t)
	enc, _ := ecdh.P256().GenerateKey(rand.Reader)
	encPub := enc.PublicKey().Bytes()
	sigEnc, _ := proto.SignES256(sk, append([]byte(proto.LabelOwnerEnc), encPub...))

	p := dial(t, s)
	if !p.handshake(did, nil) {
		t.Fatal("NX handshake")
	}
	_, b := p.do("claim/begin", cbor.M(1, pub))
	nv, _ := b.Get(1)
	code, b := p.do("claim/finish", cbor.M(1, checkResp(K, nv.([]byte), p.h, p.cert, pub), 2, encPub, 3, sigEnc))
	if code != 0 {
		t.Fatalf("claim/finish %d %v", code, b)
	}
	tv, _ := b.Get(1)
	p.c.Close()
	rebootHelper(t) // the claim's reboot: this boot's verdict is valid
	waitFor(t, "claimed state + PSKs", func() bool { return s.stateIs("claimed") && s.Sessions() == 0 })

	o := dial(t, s)
	if !o.handshake("", proto.PskOwner(tv.([]byte), did)) {
		t.Fatal("psk_owner handshake")
	}
	if code, _ := o.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, sk, o.h, kidOf(pub)))); code != 0 {
		t.Fatalf("auth/owner %d", code)
	}
	signed := func(q *phone, typ string) cbor.Map {
		code, r := q.do("op/nonce", cbor.M())
		if code != 0 {
			t.Fatalf("op/nonce %d", code)
		}
		nh, _ := r.Get(1)
		ah, _ := proto.ArgsHash(cbor.M())
		in, _ := proto.OwnerOpInput(q.h, nh.([]byte), typ, ah)
		sig, _ := proto.SignES256(sk, in)
		return cbor.M(31, cbor.M(1, typ, 2, sig))
	}
	// a reset signed by another key changes nothing
	other, _ := ownerKey(t)
	{
		_, r := o.do("op/nonce", cbor.M())
		nh, _ := r.Get(1)
		ah, _ := proto.ArgsHash(cbor.M())
		in, _ := proto.OwnerOpInput(o.h, nh.([]byte), "reset", ah)
		sig, _ := proto.SignES256(other, in)
		if code, _ := o.do("reset", cbor.M(31, cbor.M(1, "reset", 2, sig))); code != EForbidden {
			t.Fatalf("a reset signed by a stranger: %d, want E_FORBIDDEN", code)
		}
		waitFor(t, "still claimed after the refused reset", func() bool { return s.stateIs("claimed") })
	}
	code, b = o.do("reset", signed(o, "reset"))
	if code != 0 {
		t.Fatalf("reset %d %v", code, b)
	}
	if _, ok := b.Get(5); !ok || len(b) != 2 { // this rig's reboot delay is 0 s
		t.Fatalf("reset reply is not {5 reboot_in_s, 6 expected_down_s}: %v", b)
	}
	if v, _ := b.Get(6); v != uint64(150) {
		t.Fatalf("reset reply expected_down_s: %v", b)
	}
	waitFor(t, "provd advertises unclaimed", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.c.state == "unclaimed"
	})
	if !o.closedWithin(3 * time.Second) {
		t.Fatal("the former owner's session stayed open after the reset")
	}
	waitFor(t, "sessions gone", func() bool { return s.Sessions() == 0 })

	// a new phone, before the reboot: the claim is refused and the node stays unowned
	sk2, pub2 := ownerKey(t)
	enc2, _ := ecdh.P256().GenerateKey(rand.Reader)
	enc2Pub := enc2.PublicKey().Bytes()
	sig2, _ := proto.SignES256(sk2, append([]byte(proto.LabelOwnerEnc), enc2Pub...))
	q := dial(t, s)
	if !q.handshake(did, nil) {
		t.Fatal("NX handshake after the reset")
	}
	if _, info := q.do("info", cbor.M()); func() bool { v, _ := info.Get(7); return v != uint64(0) }() {
		t.Fatalf("info after the reset does not say unclaimed: %v", info)
	}
	code, b = q.do("claim/begin", cbor.M(1, pub2))
	if code == 0 {
		nv2, _ := b.Get(1)
		code, b = q.do("claim/finish", cbor.M(1, checkResp(K, nv2.([]byte), q.h, q.cert, pub2), 2, enc2Pub, 3, sig2))
	}
	if code != ERejected {
		t.Fatalf("a claim between the reset and the reboot: %d %v, want E_REJECTED", code, b)
	}
	if q.s.Role() == RoleOwner {
		t.Fatal("the new phone became the owner before the reboot")
	}
	time.Sleep(300 * time.Millisecond)
	s.mu.Lock()
	st := s.c.state
	s.mu.Unlock()
	if st != "unclaimed" {
		t.Fatalf("state after the refused claim: %q", st)
	}
}

// Trace P4: the protocol vectors' `reset` (tests/vectors/219-protocol, the reference the App's codec is tested with)
// through provd. The vector request goes to the helper byte for byte; its owner-op verifies with this side's
// OwnerOpInput / ArgsHash; a helper answer {5: 5, 6: 150} leaves provd as the vector's response_reset.
func TestResetProtocolVector(t *testing.T) {
	vp := os.Getenv("VECTORS")
	if vp == "" {
		vp = "../../../../tests/vectors/219-protocol/vectors.json"
	}
	raw, err := os.ReadFile(vp)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	hexOf := func(sec, key string) []byte {
		s, _ := v[sec][key].(string)
		b, err := hex.DecodeString(s)
		if err != nil || len(b) == 0 {
			t.Fatalf("vectors.json: %s.%s missing", sec, key)
		}
		return b
	}
	req, want := hexOf("envelope", "request_reset"), hexOf("envelope", "response_reset")

	// the vector's owner-op, checked with the node side's own functions
	x, err := cbor.Decode(req)
	if err != nil {
		t.Fatal(err)
	}
	bv, _ := x.(cbor.Map).Get(3)
	body, _ := bv.(cbor.Map)
	if len(body) != 1 {
		t.Fatalf("the vector's reset body has %d keys, want only 31", len(body))
	}
	ov, _ := body.Get(31)
	op, _ := ov.(cbor.Map)
	verb, _ := op.Get(1)
	sig, _ := op.Get(2)
	ah, _ := proto.ArgsHash(cbor.M())
	in, _ := proto.OwnerOpInput(hexOf("noise_nxpsk0_owner", "handshake_hash"), hexOf("owner_op", "nonce_helper"), "reset", ah)
	if verb != "reset" || !proto.VerifyES256(hexOf("keys", "owner_sign_pub"), in, sig.([]byte)) {
		t.Fatal("the vector's reset owner-op does not verify with proto.OwnerOpInput")
	}

	k, pub := ownerKey(t)
	f, psks := claimedHelper(t, pub)
	f.set(func(f *fakeHelper) {
		f.handler = func(verb string, a cbor.Map) (int, cbor.Map, bool) {
			if verb == "reset" {
				return 0, cbor.M(5, uint64(5), 6, uint64(150), 99, "not for the app"), true
			}
			return 0, nil, false
		}
	})
	s := startServer(t, f, TestEnv{})
	p := dial(t, s)
	p.handshake("", psks[0])
	if code, _ := p.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, k, p.h, kidOf(pub)))); code != 0 {
		t.Fatalf("auth/owner %d", code)
	}
	p.sendEnv(req) // id 9 in the vector: above this session's last id
	m, err := p.readMsg(3 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.recv.Decrypt(nil, nil, m)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("provd's reset response\n got %x\nwant %x (vectors response_reset)", got, want)
	}
	if a, _ := f.last("reset").Get(2); !bytes.Equal(a.([]byte), req) {
		t.Fatal("the helper did not get the vector's envelope byte for byte")
	}
}
