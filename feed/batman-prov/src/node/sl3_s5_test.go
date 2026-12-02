package node

// SL-3 S5 (docs/design/255-sl3-write-side.md §6): the two-step mesh key change on R.
//   - network/update stores a pending (auth.pending) and changes nothing live: no reboot, the record, auth.mesh and
//     last_op stay (N54's node half)
//   - with a pending: only an extension — a chain from the live version that passes through the pending, or one that
//     starts right after it; a fork from the live version is EStaleVersion (N59, N71); the same object again is
//     idempotent; without a pending a chain that skips a version is refused
//   - network/switch: the signature (by the pending's admins, content type batman/network-switch) is checked before
//     anything is compared (N61): no pending → EState; a bad signature → EBadObject; a mismatch → EState; a match
//     commits record ← pending, clears the pending, keeps emcon, last_op {switch, pending}, reboot after 20 s
//   - C9: the same switch while it waits is answered from the first; a later update is EBusy; after the reboot the old
//     chain and the old switch replay nothing (N57)
//   - status.get: the owner sees the pending {version, signer_hash} and last_op; a member sees only that a pending
//     exists and last_op's result (§6 point 6, §8)
// Written before the code.

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"fmt"
	"testing"
	"time"

	"batman-prov/cbor"
	"batman-prov/cose"
	"batman-prov/proto"
	"batman-prov/rstore"
)

// s5Member: a #255 node in network v1 (joined on R, rebooted).
func s5Member(t *testing.T) (*rig, *s4Side, *netv) {
	t.Helper()
	r, s := rRigClaimed(t)
	v1 := r.v1Net()
	if c, _ := r.op("net.apply", "network/join", joinBody(v1), r.owner); c != OK {
		t.Fatalf("join %d", c)
	}
	s.waitReboots(t, 1)
	s.rebooted(t, r)
	return r, s, v1
}

// fwd: a forwardable object (no owner-op), as provd relays network/update and network/switch.
func (r *rig) fwd(typ string, body cbor.Map) (int, cbor.Map) {
	raw, _ := cbor.Encode(cbor.M(0, []any{uint64(1), uint64(0)}, 1, uint64(9), 2, typ, 3, body))
	return r.call("net.apply", cbor.M(1, r.h, 2, raw))
}

func (r *rig) updateR(vs ...*netv) (int, cbor.Map) {
	var chain []any
	for i, v := range vs {
		chain = append(chain, step(v, i == len(vs)-1))
	}
	return r.fwd("network/update", cbor.M(1, chain))
}

func (r *rig) switchObj(signer *ecdsa.PrivateKey, nid []byte, ver uint64, hash []byte) any {
	return sign1(r.t, signer, cose.CTSwitch, proto.LabelSwitch, cbor.M(1, nid, 2, ver, 3, hash))
}

func (r *rig) switchR(obj any) (int, cbor.Map) { return r.fwd("network/switch", cbor.M(1, obj)) }

func shOf(k *ecdsa.PrivateKey) []byte { h := sha256.Sum256(pub(k)); return h[:] }

func wantPending(t *testing.T, s *s4Side, v *netv, signer *ecdsa.PrivateKey) {
	t.Helper()
	_, a, _, _ := s.head(t)
	p := a.Pending
	if p == nil {
		t.Fatalf("no pending, want version %d", v.ver)
	}
	if p.Version != v.ver || !bytes.Equal(p.ObjHash, objHash(t, v.cfg)) || !bytes.Equal(p.SignerHash, shOf(signer)) ||
		!bytes.Equal(p.NetID, v.nid) || p.Mesh == nil ||
		*p.Mesh != (rstore.Mesh{Key: v.sae, ID: v.meshID, Channel: fmt.Sprint(v.ch)}) {
		t.Fatalf("pending %+v mesh %+v, want version %d", p, p.Mesh, v.ver)
	}
}

func TestS5UpdateStoresPendingN54(t *testing.T) {
	r, s, v1 := s5Member(t)
	base0, a0, _, _ := s.head(t)
	v2 := r.next(v1, 2, nil)
	c, res := r.updateR(v2)
	if c != OK || val(res, 1) != uint64(2) {
		t.Fatalf("update %d %v", c, res)
	}
	base1, a, _, rec := s.head(t)
	if base1 == base0 {
		t.Fatal("the pending was not committed")
	}
	wantPending(t, s, v2, v1.admins[0])
	if rec.Net == nil || rec.Net.Version != 1 || a.Mesh == nil || a.Mesh.Key != "sae-v1-pass" {
		t.Fatalf("the live network changed: %+v %+v", rec.Net, a.Mesh)
	}
	if a.LastOp == nil || a.LastOp.Kind != "join" || !bytes.Equal(a.LastOp.Op, a0.LastOp.Op) {
		t.Fatalf("last_op changed: %+v", a.LastOp)
	}
	time.Sleep(30 * time.Millisecond)
	if n := s.reboots.Load(); n != 1 {
		t.Fatalf("storing a pending rebooted: %d", n)
	}
	// the same object again: idempotent, nothing committed
	if c, res := r.updateR(v2); c != OK || val(res, 1) != uint64(2) {
		t.Fatalf("resend %d %v", c, res)
	}
	if b, _, _, _ := s.head(t); b != base1 {
		t.Fatal("the resend committed")
	}
	noV1S4(t, r)
}

func TestS5NotAMember(t *testing.T) {
	r, s := rRigClaimed(t)
	v1 := r.v1Net()
	base, _, _, _ := s.head(t)
	if c, _ := r.updateR(r.next(v1, 2, nil)); c != EStaleVersion {
		t.Fatalf("update while not a member: %d", c)
	}
	if c, _ := r.switchR(r.switchObj(v1.admins[0], v1.nid, 2, make32(1))); c != EState {
		t.Fatalf("switch while not a member: %d", c)
	}
	if b, _, _, _ := s.head(t); b != base {
		t.Fatal("a refusal committed")
	}
}

// N59: a fork of the live version (v2-fork signed by v1's admin) cannot replace a pending v2, also as a longer chain.
func TestS5ForkRefusedN59(t *testing.T) {
	r, s, v1 := s5Member(t)
	v2 := r.next(v1, 2, nil)
	if c, _ := r.updateR(v2); c != OK {
		t.Fatal(c)
	}
	base, _, _, _ := s.head(t)
	v2f := r.next(v1, 2, func(v *netv) { v.sae, v.meshID = "sae-fork-pass", "mf" })
	v3f := r.next(v2f, 3, nil)
	for name, chain := range map[string][]*netv{"fork v2": {v2f}, "fork v2 -> v3": {v2f, v3f}, "fork v3 alone": {v3f}} {
		if c, _ := r.updateR(chain...); c != EStaleVersion {
			t.Fatalf("%s: %d, want EStaleVersion", name, c)
		}
	}
	if b, _, _, _ := s.head(t); b != base {
		t.Fatal("a fork committed")
	}
	wantPending(t, s, v2, v1.admins[0])
}

// N71: with v2 pending, the chain v2→v3 (from the live version, through the pending) and v3 alone (right after the
// pending) extend it; without a pending, v3 alone skips a version.
func TestS5ChainThroughPendingN71(t *testing.T) {
	for _, form := range []string{"through", "after"} {
		r, s, v1 := s5Member(t)
		v2 := r.next(v1, 2, nil)
		v3 := r.next(v2, 3, nil)
		if c, _ := r.updateR(v2); c != OK {
			t.Fatal(c)
		}
		chain := []*netv{v2, v3}
		if form == "after" {
			chain = chain[1:]
		}
		if c, res := r.updateR(chain...); c != OK || val(res, 1) != uint64(3) {
			t.Fatalf("%s: %d %v", form, c, res)
		}
		wantPending(t, s, v3, v2.admins[0])
	}
	r, s, v1 := s5Member(t)
	v2 := r.next(v1, 2, nil)
	v3 := r.next(v2, 3, nil)
	base, _, _, _ := s.head(t)
	if c, _ := r.updateR(v3); c != EStaleVersion {
		t.Fatalf("v3 with nothing pending: %d", c)
	}
	if b, _, _, _ := s.head(t); b != base {
		t.Fatal("committed")
	}
	if c, _ := r.updateR(v2, v3); c != OK { // a two-step chain from the live version, nothing pending
		t.Fatalf("v2->v3: %d", c)
	}
	wantPending(t, s, v3, v2.admins[0])
}

// N61: the switch's signature is checked before anything is compared; a refusal says nothing about the pending.
func TestS5SwitchVerifiesFirstN61(t *testing.T) {
	r, s, v1 := s5Member(t)
	nb := newKey()
	if c, res := r.switchR(r.switchObj(v1.admins[0], v1.nid, 2, make32(1))); c != EState || len(res) != 0 {
		t.Fatalf("no pending: %d %v", c, res)
	}
	v2 := r.next(v1, 2, func(v *netv) { v.admins = []*ecdsa.PrivateKey{nb} }) // the handover: v2's admin is nb
	if c, _ := r.updateR(v2); c != OK {
		t.Fatal(c)
	}
	h := objHash(t, v2.cfg)
	base, _, _, _ := s.head(t)
	wrongCT := sign1(t, nb, cose.CTNetcfg, proto.LabelSwitch, cbor.M(1, v1.nid, 2, uint64(2), 3, h))
	for name, obj := range map[string]any{
		"by v1's admin (not the pending's)": r.switchObj(v1.admins[0], v1.nid, 2, h),
		"by a stranger":                     r.switchObj(newKey(), v1.nid, 2, h),
		"by a stranger, wrong hash":         r.switchObj(newKey(), v1.nid, 2, make32(9)), // no comparison before the signature
		"wrong content type":                wrongCT,
		"not a COSE object":                 []byte("x"),
	} {
		if c, res := r.switchR(obj); c != EBadObject || len(res) != 0 {
			t.Fatalf("%s: %d %v", name, c, res)
		}
	}
	for name, obj := range map[string]any{
		"wrong hash":    r.switchObj(nb, v1.nid, 2, make32(9)),
		"wrong version": r.switchObj(nb, v1.nid, 3, h),
		"wrong net id":  r.switchObj(nb, otherNid(), 2, h),
	} {
		if c, _ := r.switchR(obj); c != EState {
			t.Fatalf("%s: %d", name, c)
		}
	}
	if b, _, _, _ := s.head(t); b != base {
		t.Fatal("a refused switch committed")
	}
	obj := r.switchObj(nb, v1.nid, 2, h)
	c, res := r.switchR(obj)
	sw, _ := cose.Sign1Payload(obj, cose.CTSwitch, proto.LabelSwitch)
	op, _ := val(res, 4).([]byte)
	if c != OK || val(res, 1) != uint64(2) || !bytes.Equal(op, sw.ObjectHash) || val(res, 5) != uint64(20) ||
		val(res, 6) != uint64(150) {
		t.Fatalf("switch %d %v", c, res)
	}
	_, a, _, rec := s.head(t)
	if rec.Net == nil || rec.Net.Version != 2 || len(rec.Admins) != 1 || !bytes.Equal(rec.Admins[0], pub(nb)) ||
		!bytes.Equal(rec.Net.NetID, v1.nid) {
		t.Fatalf("record %+v", rec.Net)
	}
	if a.Mesh == nil || *a.Mesh != (rstore.Mesh{Key: "sae-v2-pass", ID: "m2", Channel: "36"}) || a.Pending != nil {
		t.Fatalf("mesh %+v pending %+v", a.Mesh, a.Pending)
	}
	if lo := a.LastOp; lo == nil || lo.Kind != "switch" || lo.Result != "pending" || !bytes.Equal(lo.Op, sw.ObjectHash) ||
		!bytes.Equal(lo.SignerHash, shOf(nb)) {
		t.Fatalf("last_op %+v", a.LastOp)
	}
	time.Sleep(30 * time.Millisecond)
	if n := s.reboots.Load(); n != 1 { // the join's; the switch waits its 20 s (rwrite TestChangeDelayOverridesTheDefault)
		t.Fatalf("rebooted before switch_delay_s: %d", n)
	}
	noV1S4(t, r)
}

// C9 and C7 while the switch waits; N57 after its reboot.
func TestS5SwitchResendAndReplayN57(t *testing.T) {
	r, s, v1 := s5Member(t)
	v2 := r.next(v1, 2, nil)
	if c, _ := r.updateR(v2); c != OK {
		t.Fatal(c)
	}
	obj := r.switchObj(v1.admins[0], v1.nid, 2, objHash(t, v2.cfg))
	if c, _ := r.switchR(obj); c != OK {
		t.Fatal(c)
	}
	base, _, _, _ := s.head(t)
	c, res := r.switchR(obj)
	if c != OK || val(res, 5) == nil {
		t.Fatalf("resend while it waits: %d %v", c, res)
	}
	if c, _ := r.switchR(r.switchObj(newKey(), v1.nid, 2, objHash(t, v2.cfg))); c == OK {
		t.Fatal("an unauthorized copy was answered")
	}
	if c, _ := r.updateR(r.next(v2, 3, nil)); c != EBusy {
		t.Fatalf("update while the switch waits: %d", c)
	}
	if b, _, _, _ := s.head(t); b != base {
		t.Fatal("committed while waiting")
	}
	time.Sleep(20 * time.Millisecond)
	if n := s.reboots.Load(); n != 1 { // the join's; the switch's reboot still waits
		t.Fatalf("reboots %d", n)
	}
	s.rebooted(t, r)
	if c, _ := r.updateR(v2); c != EStaleVersion {
		t.Fatalf("old chain replayed: %d", c)
	}
	if c, _ := r.switchR(obj); c != EState {
		t.Fatalf("old switch replayed: %d", c)
	}
	if b, _, _, _ := s.head(t); b != base {
		t.Fatal("a replay committed")
	}
}

// §6 point 5: a switch while silenced keeps emcon; leave clears a pending.
func TestS5SilenceAndLeave(t *testing.T) {
	r, s, v1 := s5Member(t)
	v2 := r.next(v1, 2, nil)
	if c, _ := r.updateR(v2); c != OK {
		t.Fatal(c)
	}
	if c, _ := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); c != OK {
		t.Fatal("silence")
	}
	if c, _ := r.switchR(r.switchObj(v1.admins[0], v1.nid, 2, objHash(t, v2.cfg))); c != OK {
		t.Fatal(c)
	}
	if _, a, _, _ := s.head(t); !a.EMCON {
		t.Fatal("the switch dropped emcon")
	}

	r, s, v1 = s5Member(t)
	if c, _ := r.updateR(r.next(v1, 2, nil)); c != OK {
		t.Fatal(c)
	}
	if c, _ := r.op("network.leave", "network/leave", cbor.M(), r.owner); c != OK {
		t.Fatal("leave")
	}
	if _, a, _, _ := s.head(t); a.Pending != nil {
		t.Fatal("leave kept the pending")
	}
}

// §6 point 6, §8: the owner sees the pending's version and signer and last_op; a member only that one exists and
// last_op's result.
func TestS5StatusPending(t *testing.T) {
	r, _, v1 := s5Member(t)
	f := &fakeStatus{js: []byte(`{}`), inline: true}
	r.n.SetStatusSource(f.src())
	r.n.status.runAsync = func(fn func()) { fn() }
	now := time.Unix(1000, 0)
	r.n.clock = func() time.Time { now = now.Add(2 * time.Second); return now }
	m := statusCall(t, r, true)
	if _, ok := m.Get(uint64(11)); ok {
		t.Fatalf("a pending shown with none: %v", m)
	}
	if c, _ := r.updateR(r.next(v1, 2, nil)); c != OK {
		t.Fatal(c)
	}
	m = statusCall(t, r, true)
	p, _ := val(m, 11).(cbor.Map)
	lo, _ := val(m, 10).(cbor.Map)
	sh, _ := val(p, 2).([]byte)
	if val(p, 1) != uint64(2) || !bytes.Equal(sh, shOf(v1.admins[0])) || val(lo, 1) != "pending" || val(lo, 2) != "join" {
		t.Fatalf("owner: pending %v last_op %v", p, lo)
	}
	m = statusCall(t, r, false)
	p, isMap := val(m, 11).(cbor.Map)
	lo, _ = val(m, 10).(cbor.Map)
	if !isMap || len(p) != 0 || len(lo) != 1 || val(lo, 1) != "pending" {
		t.Fatalf("member: pending %v last_op %v", val(m, 11), lo)
	}
}
