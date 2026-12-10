package provd

// #174 time/set (docs/design/174-rtc-boot-design-v5.md D5; trace 174-rtc-trace.md F4, X2): an owner-op of the owner
// only — forwarded whole as time.set, the helper's reply {1..7} reaches the app unchanged; a member and an anonymous
// session are refused before the helper. Written before the code: on main 85981b4d time/set is an unknown type.

import (
	"testing"

	"batman-prov/cbor"
)

func TestTimeSetForwarded(t *testing.T) {
	k, pub := ownerKey(t)
	f, psks := claimedHelper(t, pub)
	reply := cbor.M(1, true, 2, "build", 3, int64(5000), 4, "ok", 5, true, 6, true, 7, "persisted")
	f.set(func(f *fakeHelper) {
		f.handler = func(v string, a cbor.Map) (int, cbor.Map, bool) {
			if v == "time.set" {
				return 0, reply, true
			}
			return 0, nil, false
		}
	})
	s := startServer(t, f, TestEnv{})
	p := dial(t, s)
	p.handshake("", psks[0])
	p.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, k, p.h, kidOf(pub))))
	body := cbor.M(1, uint64(1800000000000), 31, cbor.M(1, "time/set", 2, randB(64)))
	if code, got := p.do("time/set", body); code != 0 || !same(got, reply) {
		t.Fatalf("time/set %d %v", code, got)
	}
	m := dial(t, s)
	m.handshake("", psks[4])
	if code, _ := m.do("time/set", body); code != EForbidden {
		t.Fatalf("member: %d", code)
	}
	fu := newFakeHelper(t) // anonymous: an unclaimed node's session (a claimed node opens none without a credential)
	su := startServer(t, fu, TestEnv{})
	anon := dial(t, su)
	if !anon.handshake(devID, nil) {
		t.Fatal("NX handshake")
	}
	if code, _ := anon.do("time/set", body); code != EForbidden || fu.count("time.set") != 0 {
		t.Fatalf("anonymous: %d (helper calls %d)", code, fu.count("time.set"))
	}
	if f.count("time.set") != 1 {
		t.Fatalf("reached the helper %d times", f.count("time.set"))
	}
}
