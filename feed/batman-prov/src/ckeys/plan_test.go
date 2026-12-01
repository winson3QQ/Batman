package ckeys

// SL-3 C4 / I3 (trace §13 N66 offline half): before a change that reboots is committed, the helper plans the boot
// of the new R with the same code S11 runs — Compute, then ApplyUCI against the live uci without running anything.
// A member without a mesh interface is refused by ApplyUCI (uci.go "a member node without a mesh interface"), which
// Compute alone does not see. Written before the code.

import (
	"testing"

	"batman-prov/provstore"
)

func TestSL3PlanRefusesWhatS11Would(t *testing.T) {
	// claimed, not a member: plans
	u := node()
	a := auth(t, provstore.Claimed)
	a.Mesh = nil
	if err := Plan(a, cfg(), prod, u); err != nil {
		t.Fatalf("claimed: %v", err)
	}
	if len(u.batches) != 0 {
		t.Fatalf("the plan ran a uci batch: %d", len(u.batches))
	}
	// member, but the node has no mesh interface: Compute alone passes (the I3 gap), Plan refuses
	u = node()
	for _, k := range []string{"wireless.@wifi-iface[1]", "wireless.@wifi-iface[1].mode", "wireless.@wifi-iface[1].device",
		"wireless.@wifi-iface[1].key", "wireless.@wifi-iface[1].mesh_id"} {
		delete(u.m, k)
	}
	m := auth(t, provstore.Member)
	if _, err := Compute("valid", m, cfg(), prod); err != nil {
		t.Fatalf("Compute alone: %v", err)
	}
	if err := Plan(m, cfg(), prod, u); err == nil {
		t.Fatal("a member without a mesh interface planned")
	}
	if len(u.batches) != 0 {
		t.Fatalf("the plan ran a uci batch: %d", len(u.batches))
	}
	// a record that cannot be valid (unclaimed) does not plan either
	if err := Plan(auth(t, provstore.Unclaimed), cfg(), prod, node()); err == nil {
		t.Fatal("an unclaimed record planned")
	}
}

// The claim's seed (SL-3 §2: cfg always holds the non-member country and channel): what the HaLow radio of the
// first mesh interface (the one R names, the same rule as the plan) runs now. Read with named gets only.
func TestSL3LiveNonMember(t *testing.T) {
	u := node()
	u.m["wireless.radio1.channel"] = "28"
	c, err := LiveNonMember(u)
	if err != nil || c.Country != "US" || c.Channel != "28" || c.AP != nil || c.TxPower != "" {
		t.Fatalf("%+v %v", c, err)
	}
	u = node()
	u.m["wireless.@wifi-iface[1].mode"] = "ap" // no mesh interface on the HaLow radio
	if _, err := LiveNonMember(u); err == nil {
		t.Fatal("seeded without a mesh radio")
	}
	u = node()
	delete(u.m, "wireless.radio1.channel")
	if _, err := LiveNonMember(u); err == nil {
		t.Fatal("seeded without a channel")
	}
	u = node()
	u.failGet = "wireless"
	if _, err := LiveNonMember(u); err == nil {
		t.Fatal("seeded from an unreadable wireless")
	}
}
