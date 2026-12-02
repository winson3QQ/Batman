package provd

// SL-3 S5 (docs/design/255-sl3-write-side.md §6 point 2, C8): network/switch is a forwardable object like
// network/update — the owner and a member may send it, provd checks no owner-op (the helper verifies the signature)
// and forwards it as net.apply; the reply's version and the SL-3 keys 4-6 reach the app, nothing else. A guest or an
// unauthenticated session cannot. Written before the code.

import (
	"testing"

	"batman-prov/cbor"
)

func TestSL3SwitchForwarded(t *testing.T) {
	k, pub := ownerKey(t)
	f, psks := claimedHelper(t, pub)
	op := randB(32)
	var got []string
	f.set(func(f *fakeHelper) {
		f.handler = func(v string, a cbor.Map) (int, cbor.Map, bool) {
			if v == "net.apply" {
				raw, _ := a.Get(2)
				b, _ := raw.([]byte)
				x, _ := cbor.Decode(b)
				env, _ := x.(cbor.Map)
				typ, _ := env.Get(2)
				s, _ := typ.(string)
				got = append(got, s)
				return 0, cbor.M(1, uint64(2), 4, op, 5, uint64(20), 6, uint64(150), 9, "not for the app"), true
			}
			return 0, nil, false
		}
	})
	s := startServer(t, f, TestEnv{})
	body := cbor.M(1, randB(40))
	want := cbor.M(1, uint64(2), 4, op, 5, uint64(20), 6, uint64(150))

	p := dial(t, s)
	p.handshake("", psks[0])
	p.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, k, p.h, kidOf(pub))))
	if code, b := p.do("network/switch", body); code != 0 || !same(b, want) {
		t.Fatalf("owner network/switch %d %v", code, b)
	}
	m := dial(t, s)
	m.handshake("", psks[4])
	if code, b := m.do("network/switch", body); code != 0 || !same(b, want) {
		t.Fatalf("member network/switch %d %v", code, b)
	}
	if len(got) != 2 || got[0] != "network/switch" || got[1] != "network/switch" {
		t.Fatalf("forwarded %v", got)
	}
}
