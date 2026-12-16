package node

// #255 batch 2 (v1.6 unit prov-country-join-254 retired): a node in a network keeps the network's country. Both
// writers of the country are refused while the node is a member, with reason 14 (ReasonCountryJoin), and R is not
// committed:
//   - settings.set key 2 (node/sl3verbs.go settingsR: key == 2 && rec.Net != nil)
//   - network/update whose chain carries another country, or none (node/sl3net.go verifyChain: key 5 == the live one)
// The control: the same update with the live country is accepted (so the refusal is the country, not the chain).

import (
	"testing"

	"batman-prov/cbor"
)

func TestCountryKeptWhileMember(t *testing.T) {
	r, s, v1 := s5Member(t)
	base0, _, cf0, rec0 := s.head(t)
	if rec0.Net == nil || cf0.Country == "" {
		t.Fatalf("not a member with a country: %+v %+v", rec0.Net, cf0)
	}
	for _, cc := range []string{"JP", "TW"} {
		if cc == cf0.Country {
			continue
		}
		c, b := r.op("settings.set", "settings/set", cbor.M(2, cc), r.owner)
		if c != EReject || reasonOf(b) != ReasonCountryJoin {
			t.Fatalf("settings.set country %s while a member: code %d reason %d (want EReject 14)", cc, c, reasonOf(b))
		}
	}
	for name, mod := range map[string]func(v *netv){
		"another country": func(v *netv) { v.cc = "JP" },
		"no country":      func(v *netv) { v.noCC = true },
	} {
		c, b := r.updateR(r.next(v1, 2, mod))
		if c != EReject || reasonOf(b) != ReasonCountryJoin {
			t.Fatalf("network/update with %s: code %d reason %d (want EReject 14)", name, c, reasonOf(b))
		}
	}
	if b, a, cf, rec := s.head(t); b != base0 || cf.Country != cf0.Country || a.Pending != nil || rec.Net.Version != rec0.Net.Version {
		t.Fatalf("R changed by a refused country change: base %v -> %v, country %q, pending %+v", base0, b, cf.Country, a.Pending)
	}
	// control: the same chain with the live country (the rig's default, "US") is taken
	if cf0.Country != "US" {
		t.Fatalf("the rig's network country is %q; the control assumes US", cf0.Country)
	}
	if c, res := r.updateR(r.next(v1, 2, nil)); c != OK || val(res, 1) != uint64(2) {
		t.Fatalf("control update with the live country: %d %v", c, res)
	}
}
