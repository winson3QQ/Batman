package node

// #13: regression tests of the shipped protections I-1, I-2, I-3 (docs/design/security-architecture.md §5), named by
// the invariant they prove so that the traceability table (docs/design/13-regression-trace.md) can point at them.
// Each refusal also checks that R did not change; each test ends with the accepted case as its positive control.
//   - I-1: a node joins a network it is not in only on its owner's signature made for this connection
//   - I-2: a node already in a network takes only the next version, linked to the live one, signed by its admins
//   - I-3: the network secrets open only for this node, this network id and this version
// I-4 (atomic commit, nothing changes in a trial) and I-12 (the placeholder key) have their tests already; the table
// lists them.

import (
	"crypto/ecdsa"
	"testing"

	"batman-prov/cbor"
	"batman-prov/provstore"
)

// i13Same fails when R's head moved or a pending appeared since base.
func i13Same(t *testing.T, s *s4Side, base, what string) {
	t.Helper()
	b, a, _, _ := s.head(t)
	if b != base {
		t.Fatalf("%s: R changed (head %q, was %q)", what, b, base)
	}
	if a.Pending != nil {
		t.Fatalf("%s: a pending version was stored", what)
	}
}

func TestI1JoinNeedsTheOwnerNow(t *testing.T) {
	r, s := rRigClaimed(t)
	v1 := r.v1Net()
	base, _, _, _ := s.head(t)

	// signed for this connection, but not by the owner (the admin of the network is not the owner of the node)
	for name, k := range map[string]*ecdsa.PrivateKey{"a stranger": newKey(), "the network's admin": v1.admins[0]} {
		if c, _ := r.op("net.apply", "network/join", joinBody(v1), k); c != EForbidden {
			t.Fatalf("join signed by %s: code %d, want EForbidden", name, c)
		}
		i13Same(t, s, base, "join signed by "+name)
	}
	// the stored objects alone, with no owner signature at all (as provd would forward them)
	if c, _ := r.fwd("network/join", joinBody(v1)); c == OK {
		t.Fatal("join without an owner signature was accepted")
	}
	i13Same(t, s, base, "join without an owner signature")
	// the first version cannot come in by the update path either
	if c, _ := r.updateR(v1); c != EStaleVersion {
		t.Fatalf("network/update on a node with no network: code %d, want EStaleVersion", c)
	}
	i13Same(t, s, base, "update without a network")
	if _, rec := s.effective(t); rec.State != provstore.Claimed || rec.Net != nil {
		t.Fatalf("state %s net %v after the refusals", rec.State, rec.Net)
	}

	// positive control: the owner's own join; then leave, and the very same signed request again is refused
	raw := r.envelope("network/join", joinBody(v1), r.owner)
	if c, _ := r.call("net.apply", cbor.M(1, r.h, 2, raw)); c != OK {
		t.Fatalf("the owner's join: code %d", c)
	}
	s.waitReboots(t, 1)
	s.rebooted(t, r)
	if _, rec := s.effective(t); rec.State != provstore.Member {
		t.Fatalf("state %s after the owner's join", rec.State)
	}
	if c := r.leave(); c != OK {
		t.Fatalf("leave: code %d", c)
	}
	s.rebooted(t, r)
	left, _, _, _ := s.head(t)
	if c, _ := r.call("net.apply", cbor.M(1, r.h, 2, raw)); c == OK {
		t.Fatal("a recorded join request put the node back in the network")
	}
	i13Same(t, s, left, "the recorded join request")
	if _, rec := s.effective(t); rec.State != provstore.Claimed || rec.Net != nil {
		t.Fatalf("state %s after the replay", rec.State)
	}
}

func TestI2OnlyTheNextVersionFromTheAdmins(t *testing.T) {
	r, s, v1 := s5Member(t)
	base, _, _, _ := s.head(t)
	stranger := newKey()
	other := r.v1Net() // an unrelated config, for a wrong previous-hash

	cases := []struct {
		name  string
		chain []*netv
		want  int
	}{
		{"v2 signed by someone who is not an admin of v1", []*netv{r.next(v1, 2, func(v *netv) { v.signer = stranger })}, EBadObject},
		{"v2 that names its own (new) admin and is signed by him", []*netv{r.next(v1, 2, func(v *netv) { v.signer = stranger; v.admins = []*ecdsa.PrivateKey{stranger} })}, EBadObject},
		{"the live version again", []*netv{r.next(v1, 1, nil)}, EStaleVersion},
		{"an older number", []*netv{r.next(v1, 0, nil)}, EStaleVersion},
		{"v3 alone (skips v2)", []*netv{r.next(v1, 3, nil)}, EStaleVersion},
		{"v2 linked to another config", []*netv{r.next(v1, 2, func(v *netv) { v.prev = other.cfg })}, EStaleVersion},
		{"v2 of another network id", []*netv{r.next(v1, 2, func(v *netv) { v.nid = make32(7)[:16] })}, EBadObject},
	}
	for _, c := range cases {
		if got, _ := r.updateR(c.chain...); got != c.want {
			t.Fatalf("%s: code %d, want %d", c.name, got, c.want)
		}
		i13Same(t, s, base, c.name)
	}
	// positive control: the real v2 is stored as the pending version
	v2 := r.next(v1, 2, nil)
	if c, _ := r.updateR(v2); c != OK {
		t.Fatalf("the admins' v2: code %d", c)
	}
	wantPending(t, s, v2, v1.admins[0])
}

func TestI3SecretsOnlyForThisNodeNetworkAndVersion(t *testing.T) {
	// at the join
	r, s := rRigClaimed(t)
	base, _, _, _ := s.head(t)
	otherNode := make32(11)
	a := newKey()
	mk := func(mod func(v *netv)) *netv {
		v := &netv{nid: make32(4)[:16], ver: 1, meshID: "m1", ch: 28, sae: "sae-v1-pass", admins: []*ecdsa.PrivateKey{a}, signer: a}
		mod(v)
		return r.mkNet(v)
	}
	for name, v := range map[string]*netv{
		"secrets addressed to another node": mk(func(v *netv) { v.secTarget = otherNode }),
		"secrets of another network id":     mk(func(v *netv) { v.secNid = make32(8)[:16] }),
		"secrets of another version":        mk(func(v *netv) { v.secVer = 2 }),
		"secrets signed by a non-admin":     mk(func(v *netv) { v.secSigner = newKey() }),
	} {
		if c, _ := r.op("net.apply", "network/join", joinBody(v), r.owner); c == OK {
			t.Fatalf("join with %s was accepted", name)
		}
		i13Same(t, s, base, "join with "+name)
	}
	if _, rec := s.effective(t); rec.State != provstore.Claimed {
		t.Fatalf("state %s after the refused joins", rec.State)
	}

	// at an update of a member
	r2, s2, v1 := s5Member(t)
	base2, _, _, _ := s2.head(t)
	for name, mod := range map[string]func(v *netv){
		"secrets addressed to another node": func(v *netv) { v.secTarget = otherNode },
		"secrets of another network id":     func(v *netv) { v.secNid = make32(8)[:16] },
		"secrets of the previous version":   func(v *netv) { v.secVer = 1 },
		"secrets signed by a non-admin":     func(v *netv) { v.secSigner = newKey() },
	} {
		if c, _ := r2.updateR(r2.next(v1, 2, mod)); c == OK {
			t.Fatalf("update with %s was accepted", name)
		}
		i13Same(t, s2, base2, "update with "+name)
	}
	// positive control
	v2 := r2.next(v1, 2, nil)
	if c, _ := r2.updateR(v2); c != OK {
		t.Fatalf("the real v2: code %d", c)
	}
	wantPending(t, s2, v2, v1.admins[0])
}
