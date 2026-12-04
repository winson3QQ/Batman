package provd

// #255 protocol v2, docs/design/255-proto-v2-trace.md P6-P13, P15: node_cert in its two forms and id/prove.

import (
	"bytes"
	"encoding/hex"
	"sort"
	"testing"
	"time"

	"batman-prov/cbor"
	"batman-prov/proto"
)

const fakeDID = "010203040506070809" // hex of the fake helper's sn

func certKeys(m cbor.Map) []uint64 {
	var ks []uint64
	for _, e := range m {
		k, _ := e.K.(uint64)
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool { return ks[i] < ks[j] })
	return ks
}

func sameKeys(a, b []uint64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (f *fakeHelper) signCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if len(c.verb) > 5 && c.verb[:5] == "sign." {
			out = append(out, c.verb)
		}
	}
	return out
}

// P6: a file helper -> node_cert has exactly keys 1, 2, 4, 6, 7; one sign.ecdh_proof and no sign.static.
// Negative control: main's node_cert has seven keys and main calls sign.static.
func TestBuildNodeCertFile(t *testing.T) {
	f := newFakeHelper(t)
	s := startServer(t, f, TestEnv{})
	p := dial(t, s)
	if !p.handshake(fakeDID, nil) {
		t.Fatal("NX handshake")
	}
	if got := certKeys(p.cert); !sameKeys(got, []uint64{1, 2, 4, 6, 7}) {
		t.Fatalf("file form node_cert keys %v, want 1 2 4 6 7", got)
	}
	if calls := f.signCalls(); len(calls) != 1 || calls[0] != "sign.ecdh_proof" {
		t.Fatalf("signatures asked of the helper for node_cert: %v, want one sign.ecdh_proof", calls)
	}
}

// P7: a chip helper -> node_cert has exactly keys 1, 2, 7 and the helper was asked for no signature at all (the
// chip backend refuses the file backend's purposes; its ECDH key is in the certificate). Negative control: main asks
// for sign.static, which this helper does not have -> the server never gets ready (the chip image of 2026-12-04).
func TestBuildNodeCertChip(t *testing.T) {
	f := newFakeHelper(t)
	f.backend = "se"
	s := startServer(t, f, TestEnv{})
	p := dial(t, s)
	if !p.handshake(fakeDID, nil) {
		t.Fatal("NX handshake")
	}
	if got := certKeys(p.cert); !sameKeys(got, []uint64{1, 2, 7}) {
		t.Fatalf("chip form node_cert keys %v, want 1 2 7", got)
	}
	if calls := f.signCalls(); len(calls) != 0 {
		t.Fatalf("signatures asked of a chip helper for node_cert: %v, want none", calls)
	}
}

// P8: a backend provd does not know (or a helper that names none) -> no node_cert, the server does not get ready.
// The form is never guessed.
func TestBuildNodeCertUnknownBackend(t *testing.T) {
	for _, b := range []string{"tpm", ""} {
		f := newFakeHelper(t)
		f.backend = b
		s, err := NewServer(Config{HelperPath: f.path, Log: newLogCap(t).logf, Board: "bcm2711", FW: "1.5.14-test"})
		if err != nil {
			t.Fatal(err)
		}
		go s.Run()
		waitFor(t, "info.cert asked", func() bool { return f.count("info.cert") >= 1 })
		time.Sleep(300 * time.Millisecond)
		if s.Ready() {
			t.Fatalf("backend %q: the server built a node_cert", b)
		}
		if calls := f.signCalls(); len(calls) != 0 {
			t.Fatalf("backend %q: signatures asked: %v", b, calls)
		}
		s.Stop()
	}
}

// prove sends id/prove and checks the answer: {1: sig} by the helper's identity key over this connection's h.
func prove(t *testing.T, f *fakeHelper, p *phone, role string) {
	t.Helper()
	code, body := p.do("id/prove", cbor.M())
	sv, _ := body.Get(1)
	sig, _ := sv.([]byte)
	pub, _ := f.idKey.PublicKey.Bytes()
	if code != 0 || len(body) != 1 || !proto.VerifyES256(pub, append([]byte(proto.LabelNodeSession), p.h...), sig) {
		t.Fatalf("%s: id/prove %d %v: not {1: a signature over this connection's h}", role, code, body)
	}
}

// P9: every role may ask — anonymous (NX), candidate, owner, member, re-acquire — and the signature is over the h of
// the connection that asked. Negative control: main answers E_UNKNOWN_TYPE.
func TestIDProveEveryRole(t *testing.T) {
	f := newFakeHelper(t)
	s := startServer(t, f, TestEnv{})
	a := dial(t, s)
	if !a.handshake(fakeDID, nil) || a.s.Role() != RoleAnon {
		t.Fatal("NX handshake")
	}
	prove(t, f, a, "anonymous")

	k, pub := ownerKey(t)
	f, psks := claimedHelper(t, pub)
	s = startServer(t, f, TestEnv{})
	c := dial(t, s)
	if !c.handshake("", psks[0]) || c.s.Role() != RoleCandidate {
		t.Fatal("psk_owner handshake")
	}
	prove(t, f, c, "candidate")
	if code, _ := c.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, k, c.h, kidOf(pub)))); code != 0 || c.s.Role() != RoleOwner {
		t.Fatalf("auth/owner after id/prove: %d", code)
	}
	c.c.Close()
	waitFor(t, "slot freed", func() bool { return s.Sessions() == 0 })

	o := dial(t, s)
	if !o.handshake("", psks[0]) {
		t.Fatal("psk_owner handshake")
	}
	if code, _ := o.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, k, o.h, kidOf(pub)))); code != 0 || o.s.Role() != RoleOwner {
		t.Fatalf("auth/owner: %d", code)
	}
	prove(t, f, o, "owner")
	o.c.Close()
	waitFor(t, "slot freed", func() bool { return s.Sessions() == 0 })

	m := dial(t, s)
	if !m.handshake("", psks[4]) || m.s.Role() != RoleMember {
		t.Fatal("member handshake")
	}
	prove(t, f, m, "member")
	m.c.Close()
	waitFor(t, "slot freed", func() bool { return s.Sessions() == 0 })

	r := dial(t, s)
	if !r.handshake("", psks[5]) || r.s.Role() != RoleReacquire {
		t.Fatal("psk_replay handshake")
	}
	prove(t, f, r, "re-acquire")
	if got := f.count("sign.session"); got != 4 {
		t.Fatalf("the helper signed %d times for 4 connections", got)
	}
}

// P10: once per connection. The second request is E_FORBIDDEN and the helper is not asked again; another connection
// has its own. Negative control: idProve without the `proved` flag -> the second is answered and the count is 2.
func TestIDProveOncePerConnection(t *testing.T) {
	f := newFakeHelper(t)
	s := startServer(t, f, TestEnv{})
	p := dial(t, s)
	if !p.handshake(fakeDID, nil) {
		t.Fatal("NX handshake")
	}
	prove(t, f, p, "first")
	if code, _ := p.do("id/prove", cbor.M()); code != EForbidden {
		t.Fatalf("second id/prove on one connection: %d, want E_FORBIDDEN", code)
	}
	if got := f.count("sign.session"); got != 1 {
		t.Fatalf("the helper signed %d times for one connection", got)
	}
	if code, _ := p.do("info", cbor.M()); code != 0 {
		t.Fatalf("the connection after a refused id/prove: info %d", code)
	}
	p.c.Close()
	waitFor(t, "slot freed", func() bool { return s.Sessions() == 0 })
	q := dial(t, s)
	if !q.handshake(fakeDID, nil) {
		t.Fatal("NX handshake")
	}
	prove(t, f, q, "another connection")
}

// P11: a helper that cannot sign right now -> E_BUSY (its quota -> E_RATE); neither uses up the connection's one
// request: the next one is answered, and only then is a further one E_FORBIDDEN.
// Negative control: without resetting `proved` the retry is E_FORBIDDEN.
func TestIDProveHelperBusy(t *testing.T) {
	f := newFakeHelper(t)
	answers := []int{hEBusy, hERate}
	f.set(func(f *fakeHelper) {
		f.handler = func(v string, a cbor.Map) (int, cbor.Map, bool) {
			if v == "sign.session" && len(answers) > 0 {
				c := answers[0]
				answers = answers[1:]
				return c, cbor.M(), true
			}
			return 0, nil, false
		}
	})
	s := startServer(t, f, TestEnv{})
	p := dial(t, s)
	if !p.handshake(fakeDID, nil) {
		t.Fatal("NX handshake")
	}
	if code, _ := p.do("id/prove", cbor.M()); code != EBusy {
		t.Fatalf("id/prove with the helper busy: %d, want E_BUSY", code)
	}
	if code, _ := p.do("id/prove", cbor.M()); code != ERate {
		t.Fatalf("id/prove over the helper's quota: %d, want E_RATE", code)
	}
	prove(t, f, p, "after two refusals")
	if code, _ := p.do("id/prove", cbor.M()); code != EForbidden {
		t.Fatalf("id/prove after an answered one: %d, want E_FORBIDDEN", code)
	}
}

// P12: a body with anything in it, or an idempotency key, is refused and the helper is not asked.
func TestIDProveBadRequest(t *testing.T) {
	f := newFakeHelper(t)
	s := startServer(t, f, TestEnv{})
	p := dial(t, s)
	if !p.handshake(fakeDID, nil) {
		t.Fatal("NX handshake")
	}
	if code, _ := p.do("id/prove", cbor.M(1, bytes.Repeat([]byte{7}, 32))); code != EBadObject {
		t.Fatalf("id/prove with a body: %d, want E_BAD_OBJECT", code)
	}
	if code, _ := p.do("id/prove", cbor.M(), 7, bytes.Repeat([]byte{1}, 16)); code != EUnsupported {
		t.Fatalf("id/prove with an idempotency key: %d, want E_UNSUPPORTED", code)
	}
	if got := f.count("sign.session"); got != 0 {
		t.Fatalf("the helper signed %d times for refused requests", got)
	}
	prove(t, f, p, "after the refusals")
}

// P13 / P15 (Noise side): msg2 around a v2 node_cert of either form is the vector's byte for byte, the first
// transport message decrypts to the id/prove request, and the fake msg2 has the real one's length.
func TestRespondNXVectorV2(t *testing.T) {
	for _, form := range []string{"file", "chip"} {
		v := "v2." + form
		cert := vhex(t, v+".node_cert")
		hs, err := Respond(vhex(t, v+".msg1"), staticKey(t), vhex(t, v+".prologue"), nil, cert, &fixedRand{vhex(t, "keys.node_ephemeral_priv")})
		if err != nil {
			t.Fatal(err)
		}
		if hs.Fake || !bytes.Equal(hs.Msg2, vhex(t, v+".msg2")) || !bytes.Equal(hs.H, vhex(t, v+".handshake_hash")) {
			t.Fatalf("%s: msg2 / h differ from the vector (fake=%v)", form, hs.Fake)
		}
		pt, err := hs.Recv.Decrypt(nil, nil, vhex(t, v+".id_prove.first_transport_message"))
		if err != nil || !bytes.Equal(pt, vhex(t, v+".id_prove.request")) {
			t.Fatalf("%s: the first transport message is not the id/prove request: %v", form, err)
		}
		want := int(vecs["v2"].(map[string]any)["fake_msg2_len"].(map[string]any)[form].(float64))
		fake, err := Respond(randKey()[:31], staticKey(t), vhex(t, v+".prologue"), nil, cert, &fixedRand{vhex(t, "keys.node_ephemeral_priv")})
		if err != nil || !fake.Fake || len(fake.Msg2) != want || len(hs.Msg2) != want {
			t.Fatalf("%s: fake msg2 %d B, real %d B, the vector says %d (fake=%v, %v)", form, len(fake.Msg2), len(hs.Msg2), want, fake.Fake, err)
		}
	}
}

// P15: with the vectors' identity behind the helper, the node_cert provd assembles is the vector's byte for byte
// (but its own Noise static key in key 2), in both forms.
func TestNodeCertMatchesVectorsV2(t *testing.T) {
	for _, form := range []string{"file", "chip"} {
		v := "v2." + form
		did := vec(t, v+".device_id")
		sn, _ := hex.DecodeString(did)
		f := newFakeHelper(t)
		f.backend = map[string]string{"file": "file", "chip": "se"}[form]
		f.set(func(f *fakeHelper) {
			f.handler = func(verb string, a cbor.Map) (int, cbor.Map, bool) {
				switch verb {
				case "info.cert":
					return 0, cbor.M(1, vhex(t, v+".cert_der"), 2, sn, 3, f.backend), true
				case "info.ecdh_pub":
					return 0, cbor.M(1, vhex(t, v+".ecdh_pub")), true
				case "sign.ecdh_proof":
					return 0, cbor.M(1, vhex(t, "v2.file.sig_ecdh")), true
				}
				return 0, nil, false
			}
		})
		s := startServer(t, f, TestEnv{})
		p := dial(t, s)
		if !p.handshake(did, nil) {
			t.Fatalf("%s: NX handshake", form)
		}
		got := append(cbor.Map(nil), p.cert...)
		for i := range got {
			if got[i].K == uint64(2) {
				got[i].V = vhex(t, "keys.s_node_pub")
			}
		}
		b, err := cbor.Encode(got)
		if err != nil || !bytes.Equal(b, vhex(t, v+".node_cert")) {
			t.Fatalf("%s: provd's node_cert differs from the vector (%v)", form, err)
		}
		p.c.Close()
	}
}

// Security review 2026-12-05 (finding 3): what the helper hands over is checked before it becomes a node_cert, and a
// helper that restarted while its identity was being read (another boot id at the end than at the start) is read
// again from the start — never a node_cert of one helper life with the boot id of the next.
func TestBuildNodeCertChecksWhatItRead(t *testing.T) {
	for name, h := range map[string]func(n *int) func(string, cbor.Map) (int, cbor.Map, bool){
		"a boot id that is not 16 bytes": func(n *int) func(string, cbor.Map) (int, cbor.Map, bool) {
			return func(v string, a cbor.Map) (int, cbor.Map, bool) {
				if v == "info.boot_id" {
					return 0, cbor.M(1, "x"), true
				}
				return 0, nil, false
			}
		},
		"a sig_ecdh that is not 64 bytes": func(n *int) func(string, cbor.Map) (int, cbor.Map, bool) {
			return func(v string, a cbor.Map) (int, cbor.Map, bool) {
				if v == "sign.ecdh_proof" {
					return 0, cbor.M(1, make([]byte, 63)), true
				}
				return 0, nil, false
			}
		},
		"a helper that restarts at every read": func(n *int) func(string, cbor.Map) (int, cbor.Map, bool) {
			return func(v string, a cbor.Map) (int, cbor.Map, bool) {
				if v == "info.boot_id" {
					*n++
					b := make([]byte, 16)
					b[0] = byte(*n)
					return 0, cbor.M(1, b), true
				}
				return 0, nil, false
			}
		},
	} {
		f := newFakeHelper(t)
		var n int
		handler := h(&n)
		f.set(func(f *fakeHelper) { f.handler = handler })
		s, err := NewServer(Config{HelperPath: f.path, Log: newLogCap(t).logf, Board: "bcm2711", FW: "1.5.14-test"})
		if err != nil {
			t.Fatal(err)
		}
		go s.Run()
		waitFor(t, name+": identity read", func() bool { return f.count("info.boot_id") >= 1 })
		time.Sleep(300 * time.Millisecond)
		if s.Ready() {
			t.Fatalf("%s: the server built a node_cert", name)
		}
		s.Stop()
	}
}

// The same finding, the case the test above cannot tell apart (there the poll loop also drops the node_cert): a
// helper that restarted ONCE while its identity was being read. What was read in the first pass belongs to the old
// helper life and is thrown away; the identity is read a second time before the server is ready.
func TestBuildNodeCertRereadsAfterAHelperRestart(t *testing.T) {
	f := newFakeHelper(t)
	var n int
	f.set(func(f *fakeHelper) {
		f.handler = func(v string, a cbor.Map) (int, cbor.Map, bool) {
			if v == "info.boot_id" {
				n++
				b := make([]byte, 16)
				if n > 1 {
					b[0] = 1 // the first read saw the old life; every later one the new
				}
				return 0, cbor.M(1, b), true
			}
			return 0, nil, false
		}
	})
	s, err := NewServer(Config{HelperPath: f.path, Log: newLogCap(t).logf, Board: "bcm2711", FW: "1.5.14-test"})
	if err != nil {
		t.Fatal(err)
	}
	go s.Run()
	defer s.Stop()
	waitFor(t, "ready after the second read", s.Ready)
	if c := f.count("info.cert"); c < 2 {
		t.Fatalf("info.cert read %d time(s): the identity read across a helper restart was kept", c)
	}
}
