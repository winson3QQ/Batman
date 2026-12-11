package provd

// SL-3 S4 (docs/design/255-sl3-write-side.md §4, §5, §12.3 "關的回覆 helper → app: 原欄位＋persisted"): a #255 helper's
// reply carries op / reboot_in_s / expected_down_s (keys 4-6) for a change that reboots and persisted (key 7) for a
// close. provd rewrites most forwarded replies (network/join → {1: 0}, the empty ones → no body); those SL-3 keys
// must reach the app, nothing else may. A v1 helper's reply has none of them and the response stays as it was.
// silence/* are owner-only (C8). Written before the code.

import (
	"testing"

	"batman-prov/cbor"
)

func TestSL3FieldsRelayed(t *testing.T) {
	k, pub := ownerKey(t)
	f, psks := claimedHelper(t, pub)
	op := randB(32)
	f.set(func(f *fakeHelper) {
		f.handler = func(v string, a cbor.Map) (int, cbor.Map, bool) {
			switch v {
			case "net.apply":
				return 0, cbor.M(1, uint64(1), 4, op, 5, uint64(5), 6, uint64(150)), true
			case "network.leave":
				return 0, cbor.M(7, false), true
			case "silence.enter":
				return 0, cbor.M(7, true), true
			case "silence.exit":
				return 0, cbor.M(4, op, 5, uint64(5), 6, uint64(150)), true
			case "owner.remove", "ssh_keys.set":
				return 0, cbor.M(7, true, 9, "not for the app"), true
			}
			return 0, nil, false
		}
	})
	s := startServer(t, f, TestEnv{})
	p := dial(t, s)
	p.handshake("", psks[0])
	p.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, k, p.h, kidOf(pub))))
	opBody := func(typ string) cbor.Map { return cbor.M(31, cbor.M(1, typ, 2, randB(64))) }

	code, body := p.do("network/join", cbor.M(1, randB(8), 2, randB(8), 3, randB(8), 31, cbor.M(1, "network/join", 2, randB(64))))
	if code != 0 || !same(body, cbor.M(1, uint64(0), 4, op, 5, uint64(5), 6, uint64(150))) {
		t.Fatalf("network/join %d %v", code, body)
	}
	if code, body := p.do("network/leave", opBody("network/leave")); code != 0 || !same(body, cbor.M(7, false)) {
		t.Fatalf("network/leave %d %v", code, body)
	}
	if code, body := p.do("silence/enter", opBody("silence/enter")); code != 0 || !same(body, cbor.M(7, true)) {
		t.Fatalf("silence/enter %d %v", code, body)
	}
	if code, body := p.do("silence/exit", opBody("silence/exit")); code != 0 || !same(body, cbor.M(4, op, 5, uint64(5), 6, uint64(150))) {
		t.Fatalf("silence/exit %d %v", code, body)
	}
	if code, body := p.do("ssh_keys/set", cbor.M(1, []any{}, 31, cbor.M(1, "ssh_keys/set", 2, randB(64)))); code != 0 || !same(body, cbor.M(7, true)) {
		t.Fatalf("ssh_keys/set %d %v (only the SL-3 keys reach the app)", code, body)
	}
	// a member is not an owner: silence is refused before the helper
	m := dial(t, s)
	m.handshake("", psks[4])
	if code, _ := m.do("silence/enter", opBody("silence/enter")); code != EForbidden {
		t.Fatalf("member silence/enter: %d", code)
	}
	if f.count("silence.enter") != 1 {
		t.Fatalf("silence.enter reached the helper %d times", f.count("silence.enter"))
	}
}

// A v1 helper's empty reply stays an empty response.
func TestSL3FieldsAbsentOnV1(t *testing.T) {
	k, pub := ownerKey(t)
	f, psks := claimedHelper(t, pub)
	f.set(func(f *fakeHelper) {
		f.handler = func(v string, a cbor.Map) (int, cbor.Map, bool) {
			if v == "network.leave" {
				return 0, cbor.M(), true
			}
			return 0, nil, false
		}
	})
	s := startServer(t, f, TestEnv{})
	p := dial(t, s)
	p.handshake("", psks[0])
	p.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, k, p.h, kidOf(pub))))
	if code, body := p.do("network/leave", cbor.M(31, cbor.M(1, "network/leave", 2, randB(64)))); code != 0 || len(body) != 0 {
		t.Fatalf("v1 network/leave %d %v", code, body)
	}
}

func same(a, b cbor.Map) bool {
	x, _ := cbor.Encode(a)
	y, _ := cbor.Encode(b)
	return string(x) == string(y)
}

// #255 runtime apply (docs/design/255-radio-owner-design-v3.md §3): a change applied without a reboot answers
// {4 op, 6 expected_down_s, 8 apply_max_s} and no key 5 — key 8 must reach the app through the same whitelist, and
// still nothing else may. Written before the code.
func TestSL3ApplyMaxRelayed(t *testing.T) {
	k, pub := ownerKey(t)
	f, psks := claimedHelper(t, pub)
	op := randB(32)
	f.set(func(f *fakeHelper) {
		f.handler = func(v string, a cbor.Map) (int, cbor.Map, bool) {
			switch v {
			case "net.apply":
				return 0, cbor.M(1, uint64(1), 4, op, 6, uint64(150), 8, uint64(333)), true
			case "silence.exit":
				return 0, cbor.M(4, op, 6, uint64(150), 8, uint64(333), 9, "not for the app"), true
			}
			return 0, nil, false
		}
	})
	s := startServer(t, f, TestEnv{})
	p := dial(t, s)
	p.handshake("", psks[0])
	p.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, k, p.h, kidOf(pub))))
	code, body := p.do("network/join", cbor.M(1, randB(8), 2, randB(8), 3, randB(8), 31, cbor.M(1, "network/join", 2, randB(64))))
	if code != 0 || !same(body, cbor.M(1, uint64(0), 4, op, 6, uint64(150), 8, uint64(333))) {
		t.Fatalf("network/join %d %v", code, body)
	}
	code, body = p.do("silence/exit", cbor.M(31, cbor.M(1, "silence/exit", 2, randB(64))))
	if code != 0 || !same(body, cbor.M(4, op, 6, uint64(150), 8, uint64(333))) {
		t.Fatalf("silence/exit %d %v", code, body)
	}
}
