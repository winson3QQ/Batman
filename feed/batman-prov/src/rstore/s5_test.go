package rstore

// SL-3 S5: auth.pending carries the pending version's mesh values (key 7; the switch makes them auth.mesh). A
// pending without them, or with a bad one, is not a valid auth (written nor read).

import (
	"testing"

	"batman-prov/cbor"
)

func TestPendingNeedsItsMesh(t *testing.T) {
	good, err := sl3Auth().Encode()
	if err != nil {
		t.Fatal(err)
	}
	if a, err := DecodeAuth(good); err != nil || a.Pending.Mesh == nil || a.Pending.Mesh.Channel != "36" {
		t.Fatalf("round trip: %v %+v", err, a)
	}
	for name, m := range map[string]*Mesh{"none": nil, "short key": {Key: "short", ID: "batmesh-7f3b", Channel: "36"},
		"bad channel": {Key: "fedcba9876543210fedc", ID: "batmesh-7f3b", Channel: "x"}} {
		a := sl3Auth()
		a.Pending.Mesh = m
		if _, err := a.Encode(); err == nil {
			t.Errorf("%s: encoded", name)
		}
	}
	// read side: the stored pending without key 7
	x, _ := cbor.Decode(good)
	top := x.(cbor.Map)
	for i, e := range top {
		if e.K == uint64(10) {
			p := e.V.(cbor.Map)
			top[i].V = p.Without(7)
		}
	}
	raw, _ := cbor.Encode(top)
	if _, err := DecodeAuth(raw); err == nil {
		t.Fatal("a pending without its mesh decoded")
	}
}
