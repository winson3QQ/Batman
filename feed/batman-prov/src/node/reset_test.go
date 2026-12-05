package node

// #255 ⑦ owner factory reset (docs/design/255-owner-reset.md §3.1–§3.3; trace 255-owner-reset-trace.md R1–R12): the
// helper's `reset` verb — who may send it, when the node accepts it, what it commits, what the node reports
// afterwards, and the one new rule between the commit and the reboot (HEAD factory while this boot's verdict is still
// valid: nothing changes state, a claim least of all).

import (
	"crypto/ecdsa"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"batman-prov/cbor"
	"batman-prov/provstore"
	"batman-prov/rstore"
)

func (r *rig) factoryReset(signer *ecdsa.PrivateKey) (int, cbor.Map) {
	return r.op("reset", "reset", cbor.M(), signer)
}

func (s *s4Side) base(t *testing.T) string {
	t.Helper()
	b, err := rstore.HeadBase(s.root)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (s *s4Side) progress() bool {
	_, err := os.Lstat(filepath.Join(s.root, "v2", "reset-progress"))
	return err == nil
}

// untouched: a refused reset wrote nothing.
func (s *s4Side) untouched(t *testing.T, before string) {
	t.Helper()
	if b := s.base(t); b != before || s.progress() {
		t.Fatalf("a refused reset wrote: HEAD %q -> %q, reset-progress %v", before, b, s.progress())
	}
	if n := s.reboots.Load(); n != 0 {
		t.Fatalf("a refused reset scheduled %d reboot(s)", n)
	}
}

// R1: the three tables agree — reset changes state, is an owner-op of envelope type "reset", and is on R.
func TestResetIsInTheVerbTables(t *testing.T) {
	if !stateChanging["reset"] || !rVerbs["reset"] || ownerOpType["reset"] != "reset" {
		t.Fatalf("reset: stateChanging %v rVerbs %v ownerOpType %q", stateChanging["reset"], rVerbs["reset"], ownerOpType["reset"])
	}
	for v := range stateChanging { // every state-changing verb is on R (a verb not on R is refused for ever)
		if !rVerbs[v] {
			t.Errorf("%s changes state and is not on R", v)
		}
	}
}

// R9, R10, R11: the commit, the reply {5, 6} and nothing else, the reboot; afterwards the node reports what is true —
// unclaimed, generation 0, no owners, no network keys.
func TestResetCommitsAndReportsUnclaimed(t *testing.T) {
	r, s := rRigClaimed(t)
	if c, res := r.call("info.state", cbor.M()); c != OK || val(res, 1) != provstore.Claimed || val(res, 3) != uint64(1) {
		t.Fatalf("before: info.state %d %v", c, res)
	}
	c, res := r.factoryReset(r.owner)
	if c != OK {
		t.Fatalf("reset: code %d %v", c, res)
	}
	if len(res) != 2 || val(res, 5) != uint64(0) || val(res, 6) != uint64(150) {
		t.Fatalf("reply %v (want only {5: reboot_in_s, 6: expected_down_s})", res)
	}
	if b := s.base(t); b != "factory 1" || !s.progress() {
		t.Fatalf("HEAD %q reset-progress %v", b, s.progress())
	}
	s.waitReboots(t, 1)
	if c, res := r.call("info.state", cbor.M()); c != OK || val(res, 1) != provstore.Unclaimed || val(res, 2) != uint64(0) ||
		val(res, 3) != uint64(0) {
		t.Fatalf("after: info.state %d %v", c, res)
	}
	if c, res := r.call("info.owners", cbor.M()); c != OK || len(val(res, 1).([]any)) != 0 {
		t.Fatalf("after: info.owners %d %v", c, res)
	}
	if c, res := r.call("psks.get", cbor.M()); c != OK {
		t.Fatalf("after: psks.get %d %v", c, res)
	} else if l, _ := val(res, 1).([]any); len(l) != 0 {
		t.Fatalf("after: psks.get still gives keys: %v", res)
	}
	if c, _ := r.call("adv.id", cbor.M()); c != EUnsupported {
		t.Fatalf("after: adv.id %d (an unclaimed node has no advert key)", c)
	}
	// S11 at the next boot reads a reset to finish
	if v := rstore.Stage1(s.root, func() (string, error) { return r.ks.DeviceID(), nil }); v.Code != rstore.FactoryPending ||
		!v.ResetPending {
		t.Fatalf("stage 1 after the reset: %+v", v)
	}
	noV1S4(t, r)
}

// R4 (security): only an owner's signature over a fresh nonce resets the node. Each refusal writes nothing.
func TestResetNeedsTheOwner(t *testing.T) {
	r, s := rRigClaimed(t)
	before := s.base(t)
	stranger := newKey()
	if c, _ := r.factoryReset(stranger); c != EForbidden {
		t.Fatalf("a stranger's signature: %d", c)
	}
	s.untouched(t, before)
	// the owner's envelope of another type, sent as reset
	if c, _ := r.call("reset", cbor.M(1, r.h, 2, r.envelope("network/leave", cbor.M(), r.owner))); c != EForbidden {
		t.Fatalf("an envelope of another type: %d", c)
	}
	s.untouched(t, before)
	// the owner's reset envelope, sent as another verb, does not reset either
	if c, _ := r.call("network.leave", cbor.M(1, r.h, 2, r.envelope("reset", cbor.M(), r.owner))); c != EForbidden {
		t.Fatalf("a reset envelope sent as network.leave: %d", c)
	}
	s.untouched(t, before)
	// no owner-op at all
	raw, _ := cbor.Encode(cbor.M(0, []any{uint64(1), uint64(0)}, 1, uint64(9), 2, "reset", 3, cbor.M()))
	if c, _ := r.call("reset", cbor.M(1, r.h, 2, raw)); c == OK {
		t.Fatal("a reset without an owner-op was accepted")
	}
	s.untouched(t, before)
	// a parameter the request does not have
	if c, _ := r.call("reset", cbor.M(1, r.h, 2, r.envelope("reset", cbor.M(1, "x"), r.owner))); c == OK {
		t.Fatal("a reset with a parameter was accepted")
	}
	s.untouched(t, before)
	// a replay: the same signed envelope twice — the second finds its nonce used. Sent while the node refuses for
	// another reason (a trial slot) first, so the first copy does not reset.
	env := r.envelope("reset", cbor.M(), r.owner)
	r.sys.trial = true
	if c, _ := r.call("reset", cbor.M(1, r.h, 2, env)); c != EBusy {
		t.Fatalf("trial: %d", c)
	}
	r.sys.trial = false
	s.untouched(t, before)
	env = r.envelope("reset", cbor.M(), r.owner)
	s.ro = true
	if c, _ := r.call("reset", cbor.M(1, r.h, 2, env)); c != EStorage {
		t.Fatalf("read-only p5: %d", c)
	}
	s.ro = false
	if c, _ := r.call("reset", cbor.M(1, r.h, 2, env)); c != EForbidden {
		t.Fatalf("the same envelope again (its nonce is used): %d", c)
	}
	s.untouched(t, before)
	// and the owner still can
	if c, _ := r.factoryReset(r.owner); c != OK {
		t.Fatalf("the owner's reset after the refusals: %d", c)
	}
}

// R2, R3, R5, R6, R7, R8: the node's conditions, each with its code; nothing is written.
func TestResetRefusals(t *testing.T) {
	t.Run("trial slot", func(t *testing.T) {
		r, s := rRigClaimed(t)
		before := s.base(t)
		r.sys.trial = true
		if c, _ := r.factoryReset(r.owner); c != EBusy {
			t.Fatalf("code %d", c)
		}
		s.untouched(t, before)
	})
	for _, code := range []string{"f1", "f5", "factory-pending", ""} {
		t.Run("verdict "+code, func(t *testing.T) {
			r, s := rRigClaimed(t)
			before := s.base(t)
			r.n.R2Verdict = func() string { return code }
			if c, _ := r.factoryReset(r.owner); c != EState {
				t.Fatalf("code %d", c)
			}
			s.untouched(t, before)
		})
	}
	t.Run("a member must leave first", func(t *testing.T) {
		r, s := rRigClaimed(t)
		if c, _ := r.op("net.apply", "network/join", joinBody(r.v1Net()), r.owner); c != OK {
			t.Fatal("join")
		}
		s.rebooted(t, r)
		s.reboots.Store(0)
		before := s.base(t)
		if c, _ := r.factoryReset(r.owner); c != EForbidden {
			t.Fatalf("code %d", c)
		}
		s.untouched(t, before)
	})
	t.Run("silenced", func(t *testing.T) {
		r, s := rRigClaimed(t)
		if c, _ := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); c != OK {
			t.Fatal("silence")
		}
		before := s.base(t)
		if c, _ := r.factoryReset(r.owner); c != EState {
			t.Fatalf("code %d", c)
		}
		s.untouched(t, before)
	})
	t.Run("a change waits for its reboot", func(t *testing.T) {
		r, s := rRigClaimed(t)
		if c, _ := r.op("settings.set", "settings/set", cbor.M(20, cbor.M(1, "batman-ap", 2, "correct-horse-battery")), r.owner); c != OK {
			t.Fatal("settings")
		}
		s.waitReboots(t, 1)
		s.reboots.Store(0)
		before := s.base(t)
		if c, _ := r.factoryReset(r.owner); c != EBusy {
			t.Fatalf("code %d", c)
		}
		s.untouched(t, before)
	})
	t.Run("p5 cannot be written", func(t *testing.T) {
		r, s := rRigClaimed(t)
		before := s.base(t)
		s.ro = true
		if c, _ := r.factoryReset(r.owner); c != EStorage {
			t.Fatalf("code %d", c)
		}
		s.untouched(t, before)
	})
	t.Run("an unclaimed node", func(t *testing.T) {
		r, rs := rRig(t)
		r.n.R2Verdict = func() string { return "valid" } // not a real combination; the owner check alone must refuse
		if c, _ := r.factoryReset(r.owner); c == OK {
			t.Fatal("an unclaimed node was reset")
		}
		if b, _, _ := rs.head(t); b != "factory 0" {
			t.Fatalf("HEAD %q", b)
		}
	})
}

// Maintenance mode does not refuse the reset (the reboot ends it anyway).
func TestResetInMaintenanceMode(t *testing.T) {
	r, s, _ := s6Rig(t)
	if c, _ := r.enter(r.owner); c != OK {
		t.Fatal("maint.enter")
	}
	if c, res := r.factoryReset(r.owner); c != OK {
		t.Fatalf("reset in maintenance mode: %d %v", c, res)
	}
	after := s.base(t)
	if after[:8] != "factory " || !s.progress() {
		t.Fatalf("HEAD %q reset-progress %v", after, s.progress())
	}
	// R13: what still runs until the reboot writes nothing — the root channel's ota-gate, and maintenance mode
	// running out (MaintTick's maintEnd; its audit needs a record in the store)
	r.n.OTAGate()
	r.n.mu.Lock()
	r.n.maintEnd("timeout", nil)
	r.n.mu.Unlock()
	if b := s.base(t); b != after || !s.progress() {
		t.Fatalf("HEAD %q -> %q, reset-progress %v after the ota-gate and the maintenance timeout", after, b, s.progress())
	}
}

// R12 (security): between the commit and the reboot (HEAD factory, this boot's verdict still valid) the record says
// unclaimed and the verdict gate lets everything through — so a claim would succeed and put a generation back on a
// node that is about to lock itself. The one new rule: nothing in stateChanging ∪ ownerOpType answers. The list comes
// from the tables. A real, well-formed claim by a new phone is refused; so is everything else, in maintenance mode too.
func TestNothingChangesStateBetweenResetAndReboot(t *testing.T) {
	r, s, _ := s6Rig(t)
	// a working claim path, so that only the rule can refuse the claim below
	r.n.r.Seed = func() (*rstore.Cfg, []string, error) { return &rstore.Cfg{Country: "US", Channel: "28"}, nil, nil }
	r.n.r.HostKeys = func() ([]rstore.HostKey, error) {
		return []rstore.HostKey{{Name: "dropbear_ed25519_host_key", Data: []byte("PRIVATE")}}, nil
	}
	if c, _ := r.enter(r.owner); c != OK {
		t.Fatal("maint.enter")
	}
	if c, _ := r.factoryReset(r.owner); c != OK {
		t.Fatal("reset")
	}
	s.waitReboots(t, 1)
	after := s.base(t) // "factory N": N counts the maintenance audit's generation too
	if after[:8] != "factory " || !s.progress() {
		t.Fatalf("HEAD %q reset-progress %v after the reset", after, s.progress())
	}
	if c, res := r.claim(); c != EState {
		t.Fatalf("a claim between the reset and the reboot: code %d %v (want EState)", c, res)
	}
	if b := s.base(t); b != after || !s.progress() {
		t.Fatalf("HEAD %q -> %q, reset-progress %v after the refused claim", after, b, s.progress())
	}
	verbs := map[string]bool{}
	for v := range stateChanging {
		verbs[v] = true
	}
	for v := range ownerOpType {
		verbs[v] = true
	}
	var list []string
	for v := range verbs {
		list = append(list, v)
	}
	sort.Strings(list)
	if len(list) < 18 {
		t.Fatalf("only %d verbs in the tables: %v", len(list), list)
	}
	for _, v := range list {
		typ := ownerOpType[v]
		if typ == "" {
			typ = "claim/replay"
		}
		if c, _ := r.op(v, typ, cbor.M(), r.owner); c != EState {
			t.Errorf("%s between the reset and the reboot: code %d (want EState)", v, c)
		}
	}
	// reads still answer (provd needs them to see the change)
	if c, _ := r.call("info.state", cbor.M()); c != OK {
		t.Fatal("info.state refused")
	}
	if c, _ := r.call("nonce", cbor.M(1, r.h)); c != OK {
		t.Fatal("nonce refused")
	}
	if b := s.base(t); b != after || !s.progress() {
		t.Fatalf("HEAD %q -> %q, reset-progress %v at the end", after, b, s.progress())
	}
	// the rule is about THIS boot: after the reboot the verdict is factory-pending and the existing gate refuses; once
	// stage 2 says f1 a claim is accepted again.
	r.n.R2Verdict = func() string { return "factory-pending" }
	if c, _ := r.claim(); c != EState {
		t.Fatalf("claim while factory-pending: %d", c)
	}
}

// After the next boot's finisher (rstore.ResetReclaim, ResetDone) and stage 2 (f1), the same phone or another one
// claims again: generation numbers go on from the old owner's, the claim counter starts again.
func TestClaimAfterReset(t *testing.T) {
	r, s := rRigClaimed(t)
	r.n.r.Seed = func() (*rstore.Cfg, []string, error) { return &rstore.Cfg{Country: "US", Channel: "28"}, nil, nil }
	r.n.r.HostKeys = func() ([]rstore.HostKey, error) {
		return []rstore.HostKey{{Name: "dropbear_ed25519_host_key", Data: []byte("PRIVATE")}}, nil
	}
	if c, _ := r.factoryReset(r.owner); c != OK {
		t.Fatal("reset")
	}
	if err := rstore.ResetReclaim(s.root); err != nil {
		t.Fatal(err)
	}
	if err := rstore.ResetDone(s.root); err != nil {
		t.Fatal(err)
	}
	s.rebooted(t, r)
	r.n.R2Verdict = func() string { return "f1" }
	if c, res := r.claim(); c != OK {
		t.Fatalf("claim after the reset: %d %v", c, res)
	}
	b, _, _, rec := s.head(t)
	if b[:6] != "gen 2 " || rec.State != provstore.Claimed || rec.ClaimedCounter != 1 || len(rec.Owners) != 1 {
		t.Fatalf("HEAD %q record %+v", b, rec)
	}
}
