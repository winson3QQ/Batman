package node

// #255 protocol v2, docs/design/255-proto-v2-trace.md P3-P5 and the helper half of P11: sign.session (id/prove's
// signature) and the backend name in info.cert.

import (
	"bytes"
	"testing"
	"time"

	"batman-prov/cbor"
	"batman-prov/keystore"
	"batman-prov/proto"
	"batman-prov/provstore"
)

// seNamed is the file identity reporting itself as the chip backend (what provd's choice of form reads).
type seNamed struct{ keystore.Identity }

func (seNamed) Backend() string { return "se" }

// P3: {1: h(32)} -> {1: sig(64)} over "batman-node-session-v1" ‖ h by the identity key; nothing else is accepted;
// the v1 sign.static is no verb any more; and the verb is read-only (answered while a state change holds the mutex).
// Negative control: main has no sign.session (ESchema "unknown verb") and still answers sign.static.
func TestSignSessionVerb(t *testing.T) {
	r := newRig(t, provstore.Unclaimed)
	h := bytes.Repeat([]byte{0x5a}, 32)
	c, res := r.call("sign.session", cbor.M(1, h))
	if c != OK {
		t.Fatalf("sign.session: code %d", c)
	}
	sv, _ := res.Get(1)
	sig, _ := sv.([]byte)
	if len(res) != 1 || len(sig) != 64 || !proto.VerifyES256(r.ks.DACPub(), append([]byte(proto.LabelNodeSession), h...), sig) {
		t.Fatalf("sign.session answered %v: not {1: a signature of label ‖ h by the identity key}", res)
	}
	other := bytes.Repeat([]byte{0x5b}, 32)
	if proto.VerifyES256(r.ks.DACPub(), append([]byte(proto.LabelNodeSession), other...), sig) {
		t.Fatal("the signature verifies over another h")
	}
	for name, a := range map[string]cbor.Map{"no h": cbor.M(), "31 bytes": cbor.M(1, h[:31]), "33 bytes": cbor.M(1, append(h[:32:32], 0)),
		"an extra key": cbor.M(1, h, 2, h), "text": cbor.M(1, "x")} {
		if c, _ := r.call("sign.session", a); c != ESchema {
			t.Fatalf("sign.session with %s: code %d, want ESchema", name, c)
		}
	}
	if c, _ := r.call("sign.static", cbor.M(1, h)); c == OK {
		t.Fatal("sign.static is still answered")
	}
	r.n.mu.Lock()
	done := make(chan int, 1)
	go func() { c, _ := r.call("sign.session", cbor.M(1, h)); done <- c }()
	select {
	case c := <-done:
		if c != OK {
			t.Fatalf("sign.session under a held mutex: code %d", c)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("sign.session waited for the mutex (a login would wait behind a state change)")
	}
	r.n.mu.Unlock()
}

// P4: its own helper-wide quota, 4/s with a burst of 8; over it ERate; the other signatures' 2/s is not touched.
// Negative control: without the take() the ninth call in one instant is answered.
func TestSignSessionRate(t *testing.T) {
	r := claimedRig(t)
	now := time.Unix(7000, 0)
	r.n.clock = func() time.Time { return now }
	h := bytes.Repeat([]byte{1}, 32)
	for i := 0; i < sessSignBurst; i++ {
		if c, _ := r.call("sign.session", cbor.M(1, h)); c != OK {
			t.Fatalf("call %d inside the burst: code %d", i+1, c)
		}
	}
	if c, _ := r.call("sign.session", cbor.M(1, h)); c != ERate {
		t.Fatalf("call %d in one instant: code %d, want ERate", sessSignBurst+1, c)
	}
	if _, e := r.n.sign("sign.ecdh_proof", cbor.M()); e != nil && e.Code == ERate {
		t.Fatal("sign.session used up the other signatures' quota")
	}
	now = now.Add(time.Second)
	for i := 0; i < sessSignRate; i++ {
		if c, _ := r.call("sign.session", cbor.M(1, h)); c != OK {
			t.Fatalf("call %d one second later: code %d", i+1, c)
		}
	}
	if c, _ := r.call("sign.session", cbor.M(1, h)); c != ERate {
		t.Fatalf("more than %d in the next second: code %d, want ERate", sessSignRate, c)
	}
}

// The helper half of P11: a backend that cannot sign right now (the chip does not answer) is EBusy — never a
// signature, never a schema error — and the next request works again.
func TestSignSessionTransient(t *testing.T) {
	r := newRig(t, provstore.Unclaimed)
	f := flaky(r)
	h := bytes.Repeat([]byte{2}, 32)
	f.dead = true
	if c, res := r.call("sign.session", cbor.M(1, h)); c != EBusy {
		t.Fatalf("sign.session with the backend down: code %d %v, want EBusy", c, res)
	}
	f.dead = false
	if c, _ := r.call("sign.session", cbor.M(1, h)); c != OK {
		t.Fatalf("sign.session after the backend came back: code %d", c)
	}
}

// P5: info.cert names the identity backend in key 3.
// Negative control: main answers {1, 2} only.
func TestInfoCertBackend(t *testing.T) {
	r := newRig(t, provstore.Unclaimed)
	for _, want := range []string{"file", "se"} {
		if want == "se" {
			r.n = New(r.n.P, seNamed{r.ks}, r.sys, func(string, ...any) {})
		}
		c, res := r.call("info.cert", cbor.M())
		bv, _ := res.Get(3)
		if c != OK || len(res) != 3 || bv != want {
			t.Fatalf("info.cert: code %d, %d keys, backend %v (want %q)", c, len(res), bv, want)
		}
	}
}

// Security review 2026-12-05 (finding 1): sign.session draws on its own quota only. With the shared read-only quota
// of the connection used up (status polls of every session go through provd's one ro connection), a login's
// sign.session is still answered. Negative control: signSession called after the shared takes -> ERate here.
func TestSignSessionNotBehindTheSharedQuota(t *testing.T) {
	r := newRig(t, provstore.Unclaimed)
	now := time.Unix(8000, 0)
	r.n.clock = func() time.Time { return now }
	conn := r.n.NewConn()
	req := func(verb string, a cbor.Map) int {
		raw, _ := cbor.Encode(cbor.M(1, verb, 2, uint64(1), 3, a)) // through the wire format, as the socket does
		dec, err := cbor.Decode(raw)
		if err != nil {
			t.Fatal(err)
		}
		resp := conn(dec.(cbor.Map))
		c, _ := resp.Get(2)
		return int(c.(uint64))
	}
	n := 0
	for req("info.boot_id", cbor.M()) == OK {
		if n++; n > 100 {
			t.Fatal("the per-connection read-only quota never ran out")
		}
	}
	if c := req("info.boot_id", cbor.M()); c != ERate {
		t.Fatalf("read-only verb with the quota used up: code %d", c)
	}
	if c := req("sign.session", cbor.M(1, bytes.Repeat([]byte{3}, 32))); c != OK {
		t.Fatalf("sign.session with the shared quota used up: code %d, want OK", c)
	}
}
