package provd

// SL-3 S6 (docs/design/255-sl3-write-side.md §10, C8): maint/enter and maint/exit are owner-ops of the owner only —
// forwarded as maint.enter / maint.exit; enter's reply {1: idle_s} reaches the app, exit's is empty; a member is
// refused before the helper. Written before the code.

import (
	"testing"

	"batman-prov/cbor"
)

func TestSL3MaintForwarded(t *testing.T) {
	k, pub := ownerKey(t)
	f, psks := claimedHelper(t, pub)
	f.set(func(f *fakeHelper) {
		f.handler = func(v string, a cbor.Map) (int, cbor.Map, bool) {
			switch v {
			case "maint.enter":
				return 0, cbor.M(1, uint64(86400)), true
			case "maint.exit":
				return 0, cbor.M(), true
			}
			return 0, nil, false
		}
	})
	s := startServer(t, f, TestEnv{})
	p := dial(t, s)
	p.handshake("", psks[0])
	p.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, k, p.h, kidOf(pub))))
	opBody := func(typ string) cbor.Map { return cbor.M(31, cbor.M(1, typ, 2, randB(64))) }
	if code, body := p.do("maint/enter", opBody("maint/enter")); code != 0 || !same(body, cbor.M(1, uint64(86400))) {
		t.Fatalf("maint/enter %d %v", code, body)
	}
	if code, body := p.do("maint/exit", opBody("maint/exit")); code != 0 || len(body) != 0 {
		t.Fatalf("maint/exit %d %v", code, body)
	}
	m := dial(t, s)
	m.handshake("", psks[4])
	for _, typ := range []string{"maint/enter", "maint/exit"} {
		if code, _ := m.do(typ, opBody(typ)); code != EForbidden {
			t.Fatalf("member %s: %d", typ, code)
		}
	}
	if f.count("maint.enter") != 1 || f.count("maint.exit") != 1 {
		t.Fatalf("reached the helper: enter %d exit %d", f.count("maint.enter"), f.count("maint.exit"))
	}
}
