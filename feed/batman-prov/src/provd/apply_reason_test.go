package provd

import (
	"testing"

	"batman-prov/cbor"
)

// A r2 m1: the helper's EApply with a reason (settings.set rc 6) reaches the app as E_REJECTED{2: reason}
func TestApplyReasonOnTheWire(t *testing.T) {
	k, pub := ownerKey(t)
	f, psks := claimedHelper(t, pub)
	f.set(func(f *fakeHelper) {
		f.handler = func(v string, a cbor.Map) (int, cbor.Map, bool) {
			if v == "settings.set" {
				return hEApply, cbor.M(1, uint64(13)), true
			}
			return 0, nil, false
		}
	})
	s := startServer(t, f, TestEnv{})
	a := dial(t, s)
	a.handshake("", psks[0])
	a.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, k, a.h, kidOf(pub))))
	code, det := a.do("settings/set", cbor.M(2, "JP", 31, cbor.M(1, "settings/set", 2, randB(64))))
	if r, _ := det.Get(2); code != ERejected || r != uint64(13) {
		t.Fatalf("rc 6 on the wire: %d %v, want E_REJECTED{2: 13}", code, det)
	}
}

// 329-sshkeys-cut §3.4: ssh_keys.set's "not known to be persisted" (helper EApply{1: 25}) reaches the app as
// E_REJECTED{2: 25}; the helper error code EInput (also 25) never shows up as a reason (different namespaces)
func TestSSHUnpersistedReasonOnTheWire(t *testing.T) {
	for _, c := range []struct {
		code   int
		body   cbor.Map
		reason any
	}{{hEApply, cbor.M(1, uint64(25)), uint64(25)}, {hEInput, cbor.M(), nil}, {hEApply, cbor.M(), nil}} {
		k, pub := ownerKey(t)
		f, psks := claimedHelper(t, pub)
		f.set(func(f *fakeHelper) {
			f.handler = func(v string, a cbor.Map) (int, cbor.Map, bool) {
				if v == "ssh_keys.set" {
					return c.code, c.body, true
				}
				return 0, nil, false
			}
		})
		s := startServer(t, f, TestEnv{})
		a := dial(t, s)
		a.handshake("", psks[0])
		a.do("auth/owner", cbor.M(1, kidOf(pub), 2, authSig(t, k, a.h, kidOf(pub))))
		code, det := a.do("ssh_keys/set", cbor.M(1, []any{"ssh-ed25519 AAAAx x"}, 31, cbor.M(1, "ssh_keys/set", 2, randB(64))))
		r, _ := det.Get(2)
		if code != ERejected || r != c.reason {
			t.Fatalf("helper %d %v -> %d %v, want E_REJECTED reason %v", c.code, c.body, code, det, c.reason)
		}
	}
}

// #255 (45d7, 2026-12-14): claim.verify's EApply with reason 29 (no mesh interface on a HaLow radio) reaches the app
// as E_REJECTED{2: 29}, so it can say the claim will not work by waiting; EApply without a reason stays E_REJECTED
// without one (what the app already reads as "not ready"). Negative control: claim/finish through mapHelper (main
// 290a333f) drops the reason -> FAILS.
func TestClaimFinishPassesTheReason(t *testing.T) {
	for _, tc := range []struct {
		body cbor.Map
		want any
	}{{cbor.M(1, uint64(29)), uint64(29)}, {cbor.M(), nil}} {
		f := newFakeHelper(t)
		s := startServer(t, f, TestEnv{})
		p := dial(t, s)
		p.handshake(devID, nil)
		body := tc.body
		f.set(func(f *fakeHelper) {
			f.handler = func(v string, a cbor.Map) (int, cbor.Map, bool) {
				if v == "claim.verify" {
					return hEApply, body, true
				}
				return 0, nil, false
			}
		})
		_, pub := ownerKey(t)
		p.do("claim/begin", cbor.M(1, pub))
		code, det := p.do("claim/finish", cbor.M(1, randB(32), 2, randB(65), 3, randB(64)))
		if r, _ := det.Get(2); code != ERejected || r != tc.want {
			t.Fatalf("helper EApply %v: %d %v (want E_REJECTED{2: %v})", tc.body, code, det, tc.want)
		}
	}
}
