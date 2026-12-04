package node

// #255 chip backend slice 2, docs/design/255-chip-backend.md §3.4 (trace T32, T33, T35): what the node answers when
// the identity backend cannot do its part right now. The file backend never fails this way, so the backend here is
// the file one behind a switch that makes CheckMac, ECDH and SignPurpose fail as the chip backend does.

import (
	"fmt"
	"testing"
	"time"

	"batman-prov/cbor"
	"batman-prov/keystore"
)

type flakyIdentity struct {
	keystore.Identity
	dead                    bool
	checkMacs, ecdhs, signs int
}

func (f *flakyIdentity) gone() error {
	return fmt.Errorf("%w: test: no response", keystore.ErrTransient)
}

func (f *flakyIdentity) CheckMac(c, r []byte) (bool, error) {
	f.checkMacs++
	if f.dead {
		return false, f.gone()
	}
	return f.Identity.CheckMac(c, r)
}

func (f *flakyIdentity) ECDH(p []byte) ([]byte, error) {
	f.ecdhs++
	if f.dead {
		return nil, f.gone()
	}
	return f.Identity.ECDH(p)
}

func (f *flakyIdentity) SignPurpose(p string, fields ...[]byte) ([]byte, error) {
	f.signs++
	if f.dead {
		return nil, f.gone()
	}
	return f.Identity.SignPurpose(p, fields...)
}

func flaky(r *rig) *flakyIdentity {
	f := &flakyIdentity{Identity: r.ks}
	r.n.KS = f
	return f
}

// T32: a claim/replay the backend could not check passes nothing, is not one of the ten wrong answers an hour, and
// does not clear the ones already counted. Negative control: with the pre-change code (a chip error = "wrong
// response") the twelve tries below end in E_RATE and lock the owner out for an hour.
func TestClaimReplayTransient(t *testing.T) {
	r, _ := rRigClaimed(t)
	f := flaky(r)
	f.dead = true
	for i := 0; i < 12; i++ {
		if c, _ := r.replayBy(r.owner); c != EBusy {
			t.Fatalf("replay %d with the backend down: code %d, want E_BUSY %d", i+1, c, EBusy)
		}
	}
	if f.checkMacs != 12 || len(r.n.replayF) != 0 {
		t.Fatalf("backend asked %d times, %d failures counted (want 12 and 0)", f.checkMacs, len(r.n.replayF))
	}
	// nine wrong answers are counted; a backend fault in between neither adds one nor clears them
	f.dead = false
	for i := 0; i < 9; i++ {
		if c, _ := r.replayBy(newKey()); c != EForbidden {
			t.Fatalf("replay by another key %d: code %d", i+1, c)
		}
	}
	f.dead = true
	if c, _ := r.replayBy(r.owner); c != EBusy || len(r.n.replayF) != 9 {
		t.Fatalf("backend down after nine failures: code %d, %d counted (want E_BUSY and 9)", c, len(r.n.replayF))
	}
	f.dead = false
	if c, _ := r.replayBy(newKey()); c != EForbidden {
		t.Fatalf("the tenth wrong answer: code %d", c)
	}
	if c, _ := r.replayBy(r.owner); c != ERate {
		t.Fatalf("a valid replay after ten wrong answers: code %d, want E_RATE (the limit still stands)", c)
	}
	r.sys.now = r.sys.now.Add(time.Hour)
	if c, _ := r.replayBy(r.owner); c != OK {
		t.Fatalf("a valid replay an hour later: code %d", c)
	}
}

// T32, claim.verify: a backend fault is "try again", never "wrong proof", and claims nothing.
func TestClaimVerifyTransient(t *testing.T) {
	r, s := rRig(t)
	f := flaky(r)
	before, _, _ := s.head(t)
	f.dead = true
	if c, _ := r.claim(); c != EBusy {
		t.Fatalf("claim with the backend down: code %d, want E_BUSY", c)
	}
	if after, _, _ := s.head(t); after != before || s.reboots.Load() != 0 {
		t.Fatalf("R changed (%q -> %q) or a reboot was asked (%d) by a claim the backend could not check", before, after, s.reboots.Load())
	}
	f.dead = false
	if c, _ := r.claim(); c != OK {
		t.Fatalf("claim once the backend answers: code %d", c)
	}
}

// T33: the two callers of decryptSecrets tell "the backend could not decrypt now" (E_BUSY, nothing changed) from
// "these secrets are not acceptable" (E_BAD_OBJECT). Negative control: with decryptSecrets answering nil for both,
// the update below is E_BAD_OBJECT and psks.get hands out a set without the member key.
func TestSecretsTransient(t *testing.T) {
	r, s, v1 := s5Member(t)
	f := flaky(r)
	now := time.Unix(9000, 0)
	r.n.clock = func() time.Time { return now }
	tick := func() { now = now.Add(2 * time.Second) }
	base, _, _, _ := s.head(t)

	// netRoot (psks.get)
	c, res := r.call("psks.get", cbor.M())
	if c != OK || val(res, 2) == nil || val(res, 3) == nil {
		t.Fatalf("psks.get with the backend up: %d %v", c, res)
	}
	tick()
	f.dead = true
	if c, res := r.call("psks.get", cbor.M()); c != EBusy || res != nil && val(res, 1) != nil {
		t.Fatalf("psks.get with the backend down: %d %v (want E_BUSY and no set at all)", c, res)
	}
	// openSecrets (network/update): the admins' real v2
	v2 := r.next(v1, 2, nil)
	if c, _ := r.updateR(v2); c != EBusy {
		t.Fatalf("update with the backend down: code %d, want E_BUSY", c)
	}
	i13Same(t, s, base, "update with the backend down")
	// data that is wrong stays "bad object" whether the backend is up or not asked at all
	f.dead = false
	bad := r.next(v1, 2, func(v *netv) { v.secTarget = make32(11) })
	if c, _ := r.updateR(bad); c != EBadObject {
		t.Fatalf("secrets addressed to another node: code %d, want E_BAD_OBJECT", c)
	}
	i13Same(t, s, base, "secrets for another node")
	if c, _ := r.updateR(v2); c != OK {
		t.Fatalf("the same v2 once the backend answers: code %d", c)
	}
	wantPending(t, s, v2, v1.admins[0])
}

// T35 (R101): the chip dies after the helper started serving. What does not need the chip is answered as before,
// what needs it says "try again" every time, and nothing is latched: the first request after the chip is back works.
func TestServeWithDeadChip(t *testing.T) {
	r, _, _ := s5Member(t)
	f := flaky(r)
	now := time.Unix(9000, 0)
	r.n.clock = func() time.Time { return now }
	f.dead = true
	for _, verb := range []string{"info.cert", "info.ecdh_pub", "info.counter", "nonce"} {
		a := cbor.M()
		if verb == "nonce" {
			a = cbor.M(1, r.h)
		}
		if c, _ := r.call(verb, a); c != OK {
			t.Fatalf("%s with the chip dead: code %d (does not need the chip)", verb, c)
		}
	}
	for i := 0; i < 3; i++ {
		now = now.Add(2 * time.Second)
		if c, _ := r.call("psks.get", cbor.M()); c != EBusy {
			t.Fatalf("psks.get %d with the chip dead: code %d", i+1, c)
		}
	}
	if c, _ := r.replayBy(r.owner); c != EBusy {
		t.Fatalf("claim.replay with the chip dead: code %d", c)
	}
	if f.ecdhs < 3 || f.checkMacs != 1 {
		t.Fatalf("the backend was asked ECDH %d, CheckMac %d times: a latch would stop asking", f.ecdhs, f.checkMacs)
	}
	f.dead = false
	now = now.Add(2 * time.Second)
	if c, _ := r.call("psks.get", cbor.M()); c != OK {
		t.Fatalf("psks.get once the chip is back: code %d", c)
	}
}

// T33, the other key psks.get derives with the backend: psk_replay (one owner, no network). A backend fault fails
// the whole request; the key is not silently left out of a set that provd would then install.
func TestPsksReplayKeyTransient(t *testing.T) {
	r, _ := rRigClaimed(t)
	f := flaky(r)
	now := time.Unix(9000, 0)
	r.n.clock = func() time.Time { return now }
	c, res := r.call("psks.get", cbor.M())
	if c != OK || val(res, 3) == nil {
		t.Fatalf("control: psks.get %d %v (want a replay key)", c, res)
	}
	now = now.Add(2 * time.Second)
	f.dead = true
	if c, _ := r.call("psks.get", cbor.M()); c != EBusy {
		t.Fatalf("psks.get with the backend down: code %d, want E_BUSY", c)
	}
}

// T33, netRoot alone: with two owners there is no replay key, so the member key (from the stored net_secrets) is the
// only thing psks.get needs the backend for. Negative control: netRoot answering "no root" on a backend fault hands
// out a set without the member key.
func TestPsksMemberKeyTransient(t *testing.T) {
	r, _, _ := s5Member(t)
	r.addOwner(t)
	f := flaky(r)
	now := time.Unix(9000, 0)
	r.n.clock = func() time.Time { return now }
	c, res := r.call("psks.get", cbor.M())
	if c != OK || val(res, 2) == nil || val(res, 3) != nil {
		t.Fatalf("control: psks.get %d %v (want a member key and no replay key)", c, res)
	}
	now = now.Add(2 * time.Second)
	f.dead = true
	if c, _ := r.call("psks.get", cbor.M()); c != EBusy {
		t.Fatalf("psks.get with the backend down: code %d, want E_BUSY", c)
	}
}
