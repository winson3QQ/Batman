//go:build test463

package provd

// Trace: docs/design/463-trace.md §4 R1, R4. Design: docs/design/463-address-plan-design-v3.md §4 (re-pick over BLE
// only: the HTTP path also carries owner verbs, provd/http.go:3-6).
// Written before the product code (build tag test463). On main 970a2e91 the BLE half FAILS: addr/repick is not a
// known type, nothing reaches the helper. The HTTP half's negative control is a mutation at implementation time
// (remove the HTTP refusal -> the helper is called -> FAIL).

import (
	"testing"

	"batman-prov/cbor"
)

func TestRepickRelayBLE(t *testing.T) {
	k, pub := ownerKey(t)
	f, psks := claimedHelper(t, pub)
	f.set(func(f *fakeHelper) {
		f.handler = func(v string, a cbor.Map) (int, cbor.Map, bool) {
			if v == "addr.repick" {
				return 0, cbor.M(1, "10.41.72.239"), true
			}
			return 0, nil, false
		}
	})
	s := startServer(t, f, TestEnv{})
	p := dial(t, s)
	p.handshake("", psks[0])
	p.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, k, p.h, kidOf(pub))))
	body := cbor.M(31, cbor.M(1, "addr/repick", 2, randB(64)))
	if code, res := p.do("addr/repick", body); code != 0 || !same(res, cbor.M(1, "10.41.72.239")) {
		t.Fatalf("owner addr/repick over BLE: %d %v", code, res)
	}
	m := dial(t, s)
	m.handshake("", psks[4])
	if code, _ := m.do("addr/repick", body); code != EForbidden {
		t.Fatalf("member addr/repick: %d, want E_FORBIDDEN", code)
	}
	if f.count("addr.repick") != 1 {
		t.Fatalf("addr.repick reached the helper %d times, want 1", f.count("addr.repick"))
	}
}

func TestRepickNotOverHTTP(t *testing.T) {
	h := &hfield{healthy: true}
	windowField(h)
	r := newHTTPRig(t, h)
	h.set(func(*hfield) {
		r.extra = func(verb string, args cbor.Map) (int, cbor.Map, bool) {
			if verb == "addr.repick" {
				return 0, cbor.M(1, "10.41.72.239"), true
			}
			return 0, nil, false
		}
	})
	r.waitListening(true, "window")
	p := r.owner()
	code, _ := p.do("addr/repick", cbor.M(31, cbor.M(1, "addr/repick", 2, randB(64))))
	if code == 0 {
		t.Fatal("addr/repick was accepted over HTTP")
	}
	if r.f.count("addr.repick") != 0 {
		t.Fatalf("addr/repick over HTTP reached the helper %d times", r.f.count("addr.repick"))
	}
}
