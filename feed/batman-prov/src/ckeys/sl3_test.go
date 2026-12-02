package ckeys

// SL-3 §2 data placement as converge sees it (trace §9 N70 offline half): a member's channel comes from auth.mesh
// (derived from its record by the helper), a non-member's from cfg (always present; joining and leaving never write
// cfg), the country from cfg; the AP password from auth. Written before the code.

import (
	"testing"

	"batman-prov/provstore"
	"batman-prov/rstore"
)

func TestSL3ChannelAndAPKeySource(t *testing.T) {
	c := cfg()
	c.Channel = "42" // the non-member channel
	a := auth(t, provstore.Member)
	a.Mesh = &rstore.Mesh{Key: "meshkey-0123456789", ID: "batmesh-1", Channel: "28"}
	a.APKey = "apkey-01234567"
	d, err := Compute(rstore.Valid, a, c, prod)
	if err != nil {
		t.Fatal(err)
	}
	if d.Channel != "28" || d.Country != "US" || d.APKey != "apkey-01234567" {
		t.Fatalf("member: channel %q country %q ap key set %v", d.Channel, d.Country, d.APKey != "")
	}
	// the same R after leaving: no mesh, cfg's channel again (cfg was never written)
	a = auth(t, provstore.Claimed)
	a.Mesh, a.APKey = nil, "apkey-01234567"
	d, err = Compute(rstore.Valid, a, c, prod)
	if err != nil || d.Channel != "42" || d.Mesh != nil {
		t.Fatalf("claimed: %+v %v", d, err)
	}
}

func TestSL3UCIWritesAPKeyFromAuth(t *testing.T) {
	u := node()
	d := member()
	d.APKey = "apkey-fromauth-1"
	apply(t, u, d)
	if v := u.m["wireless.@wifi-iface[0].key"]; v != "apkey-fromauth-1" {
		t.Fatalf("AP key %q", v)
	}
}
