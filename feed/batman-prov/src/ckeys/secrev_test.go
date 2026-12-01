package ckeys

import (
	"fmt"
	"testing"
)

// SL-2 implementation security review (2026-12-01).
// F2: every secret-bearing option netifd knows (hostapd.sh / netifd-wireless.sh config_add_*; probes rc-probe26) is
// removed on a locked or unnamed interface; on the interfaces R names, every secret option except the one R writes
// (key) is removed too, so a value planted by an earlier writer of the file cannot survive S11. wifi-station and
// wifi-vlan sections lose their secrets in every verdict (R never uses them).
var planted = []string{"sae_password", "password", "wpa_psk_file", "sae_password_file", "auth_secret", "acct_secret",
	"dae_secret", "ppsk", "priv_key_pwd", "private_key_passwd", "multi_ap_backhaul_key", "wps_pin"}

func plant(u *fakeUCI, s string) {
	for _, o := range planted {
		u.m[s+"."+o] = "planted-" + o
	}
}

func TestSecretsPlantedOnNamedIfacesRemoved(t *testing.T) {
	u := node()
	u.m["wireless.radio0.type"] = "mac80211"
	u.m["wireless.radio1.type"] = "morse"
	plant(u, "wireless.@wifi-iface[0]") // R's AP
	plant(u, "wireless.@wifi-iface[1]") // R's mesh
	apply(t, u, member())
	for _, s := range []string{"wireless.@wifi-iface[0]", "wireless.@wifi-iface[1]"} {
		for _, o := range planted {
			if _, ok := u.m[s+"."+o]; ok {
				t.Errorf("%s.%s survived on an interface R names", s, o)
			}
		}
		if u.m[s+".key"] == "" {
			t.Errorf("%s lost R's key", s)
		}
	}
}

func TestSecretsPlantedRemovedWhenLocked(t *testing.T) {
	u := node()
	plant(u, "wireless.@wifi-iface[0]")
	plant(u, "wireless.@wifi-iface[1]")
	d, _ := Compute("f5", nil, nil, Rom{})
	apply(t, u, d)
	for _, s := range []string{"wireless.@wifi-iface[0]", "wireless.@wifi-iface[1]"} {
		for _, o := range planted {
			if _, ok := u.m[s+"."+o]; ok {
				t.Errorf("locked: %s.%s kept", s, o)
			}
		}
	}
}

func TestStationAndVlanSecretsRemoved(t *testing.T) {
	for _, code := range []string{"valid", "f5"} {
		u := node()
		u.m["wireless.radio0.type"] = "mac80211"
		u.m["wireless.radio1.type"] = "morse"
		u.m["wireless.@wifi-station[0]"] = "wifi-station"
		u.m["wireless.@wifi-station[0].key"] = "station-secret-01"
		u.m["wireless.@wifi-vlan[0]"] = "wifi-vlan"
		u.m["wireless.@wifi-vlan[0].key"] = "vlan-secret-0001"
		var d Desired
		if code == "valid" {
			d = member()
		} else {
			d, _ = Compute(code, nil, nil, Rom{})
		}
		apply(t, u, d)
		for _, k := range []string{"wireless.@wifi-station[0].key", "wireless.@wifi-vlan[0].key"} {
			if _, ok := u.m[k]; ok {
				t.Errorf("%s: %s kept", code, k)
			}
		}
	}
}

// F3: more wifi-iface sections than the plan walks is an error (fail closed), never a silent stop.
func TestTooManySectionsIsAnError(t *testing.T) {
	u := node()
	for i := 2; i <= maxSections; i++ {
		s := fmt.Sprintf("wireless.@wifi-iface[%d]", i)
		u.m[s] = "wifi-iface"
		u.m[s+".mode"] = "ap"
		u.m[s+".device"] = "radio0"
	}
	d, _ := Compute("f5", nil, nil, Rom{})
	if _, err := ApplyUCI(u, d); err == nil {
		t.Fatalf("%d+ wifi-iface sections: no error", maxSections+1)
	}
}

// F5: R's mesh secret and channel go only to a mesh interface on the morse (HaLow) radio.
func TestMeshOnlyOnMorseRadio(t *testing.T) {
	u := node()
	u.m["wireless.radio0.type"] = "mac80211"
	u.m["wireless.radio1.type"] = "morse"
	// a mesh interface on the 2.4 GHz radio, listed before the HaLow one
	u.m["wireless.@wifi-iface[2]"] = u.m["wireless.@wifi-iface[1]"]
	u.m["wireless.@wifi-iface[2].mode"] = "mesh"
	u.m["wireless.@wifi-iface[2].device"] = "radio1"
	u.m["wireless.@wifi-iface[1].device"] = "radio0" // iface[1] (mesh) now on radio0
	apply(t, u, member())
	if _, ok := u.m["wireless.@wifi-iface[1].key"]; ok || u.m["wireless.@wifi-iface[1].disabled"] != "1" {
		t.Errorf("mesh on the 2.4 GHz radio got R's key or stayed on")
	}
	if u.m["wireless.@wifi-iface[2].key"] == "" || u.m["wireless.radio0.channel"] == u.m["wireless.radio1.channel"] && u.m["wireless.radio0.channel"] != "" {
		t.Errorf("HaLow mesh did not get R's key, or the channel went to radio0")
	}
}
