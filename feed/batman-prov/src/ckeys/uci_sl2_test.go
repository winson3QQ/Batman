package ckeys

import "testing"

// SL-2 re-freeze 2026-12-01 (design §6.1, trace §8; r9 A m7 / B 5, r9 A MINOR-4).
// Locked plan = allowlist: every wifi-iface whose mode is not sta is disabled and loses every secret option, whatever
// its mode string; sta (the field uplink) keeps its settings. Valid plan: the mesh is pinned to SAE; R's AP goes only
// to the AP on the non-HaLow radio, any other non-sta interface R does not name (e.g. the AP morse.sh adds with a new
// morse section) is disabled.

func withExtraIfaces(u *fakeUCI) *fakeUCI {
	u.m["wireless.radio0.type"] = "mac80211"
	u.m["wireless.radio1.type"] = "morse"
	// an interface of a mode the old blocklist did not know, carrying a secret
	u.m["wireless.@wifi-iface[2]"] = "wifi-iface"
	u.m["wireless.@wifi-iface[2].mode"] = "monitor"
	u.m["wireless.@wifi-iface[2].device"] = "radio0"
	u.m["wireless.@wifi-iface[2].key"] = "extra-secret-0001"
	// the field uplink
	u.m["wireless.@wifi-iface[3]"] = "wifi-iface"
	u.m["wireless.@wifi-iface[3].mode"] = "sta"
	u.m["wireless.@wifi-iface[3].device"] = "radio0"
	u.m["wireless.@wifi-iface[3].key"] = "uplink-secret-0001"
	// the AP morse.sh appends to a new morse section
	u.m["wireless.@wifi-iface[4]"] = "wifi-iface"
	u.m["wireless.@wifi-iface[4].mode"] = "ap"
	u.m["wireless.@wifi-iface[4].device"] = "radio1"
	u.m["wireless.@wifi-iface[4].key"] = "morse-ap-secret-01"
	return u
}

func TestUCILockedAllowlistNonStaOff(t *testing.T) {
	u := withExtraIfaces(node())
	d, _ := Compute("f5", nil, nil, Rom{})
	apply(t, u, d)
	for _, i := range []string{"0", "1", "2", "4"} {
		s := "wireless.@wifi-iface[" + i + "]"
		if u.m[s+".disabled"] != "1" {
			t.Errorf("%s (mode %s) not disabled", s, u.m[s+".mode"])
		}
		if _, ok := u.m[s+".key"]; ok {
			t.Errorf("%s (mode %s) kept its secret", s, u.m[s+".mode"])
		}
	}
	if u.m["wireless.@wifi-iface[3].disabled"] == "1" || u.m["wireless.@wifi-iface[3].key"] != "uplink-secret-0001" {
		t.Errorf("sta uplink touched: disabled=%q", u.m["wireless.@wifi-iface[3].disabled"])
	}
}

func TestUCIValidMeshIsSAE(t *testing.T) {
	u := node()
	apply(t, u, member())
	if got := u.m["wireless.@wifi-iface[1].encryption"]; got != "sae" {
		t.Fatalf("mesh encryption = %q, want sae", got)
	}
}

func TestUCIValidUnnamedNonStaOff(t *testing.T) {
	u := withExtraIfaces(node())
	apply(t, u, member())
	for _, i := range []string{"2", "4"} {
		s := "wireless.@wifi-iface[" + i + "]"
		if u.m[s+".disabled"] != "1" {
			t.Errorf("%s (mode %s on %s) not disabled", s, u.m[s+".mode"], u.m[s+".device"])
		}
		if _, ok := u.m[s+".key"]; ok {
			t.Errorf("%s kept a secret", s)
		}
	}
	if u.m["wireless.@wifi-iface[0].ssid"] != "bat-1" || u.m["wireless.@wifi-iface[0].disabled"] == "1" {
		t.Errorf("R's AP not on the radio0 AP: ssid=%q disabled=%q", u.m["wireless.@wifi-iface[0].ssid"], u.m["wireless.@wifi-iface[0].disabled"])
	}
	if u.m["wireless.@wifi-iface[3].key"] != "uplink-secret-0001" {
		t.Error("sta uplink touched")
	}
}
