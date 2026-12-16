//go:build test463

package main

// Trace: docs/design/463-trace.md §4 R5, R6 (implementation details A-M3 of the second review round).
// Design: docs/design/463-address-plan-design-v3.md §5.5 (the applier reloads network and dnsmasq for an address change
// and reads the address back from the kernel).
// Today buildRadioPlan reloads only when the WIRELESS file's hash changed (FileChanged) and nothing reads the kernel's
// address, so a re-pick would be reported applied while the old address is still up. On main 970a2e91 this file does
// not build (radioPlan.NetChanged, radioPlan.WantAddr, radioSys.dhcpReload, radioSys.kernAddr, parseKernAddr do not
// exist).
// The interface fixed here:
//   - radioPlanIn.Changed naming a network.ahwlan.* or dhcp.ahwlan.* key -> radioPlan.NetChanged
//   - radioStep with NetChanged: one `ubus call network reload` (s.reload) and one dnsmasq reload (s.dhcpReload),
//     even when the wireless file is unchanged
//   - radioPlan.WantAddr (the address R holds): the step passes only when the kernel's br-ahwlan has it
//     (s.kernAddr, from `ip -4 -o addr show dev br-ahwlan`)

import (
	"strings"
	"testing"
	"time"
)

// captured on 47ee, 2026-12-13 (iproute2-6.11.0): `ip -4 -o addr show dev br-ahwlan`
const ipAddrCapture = "5: br-ahwlan    inet 10.41.167.68/16 brd 10.41.255.255 scope global br-ahwlan\\       valid_lft forever preferred_lft forever\n"

func TestParseKernAddr(t *testing.T) {
	got, err := parseKernAddr(ipAddrCapture)
	if err != nil || len(got) != 1 || got[0] != "10.41.167.68" {
		t.Fatalf("parse: %v %v", got, err)
	}
	two := ipAddrCapture + strings.Replace(ipAddrCapture, "10.41.167.68", "10.41.72.239", 1)
	if got, err := parseKernAddr(two); err != nil || len(got) != 2 {
		t.Fatalf("two addresses: %v %v", got, err)
	}
	if got, err := parseKernAddr(""); err != nil || len(got) != 0 {
		t.Fatalf("no address is an empty list, not an error: %v %v", got, err)
	}
	if _, err := parseKernAddr("garbage without an inet field\n"); err == nil {
		t.Fatal("an unreadable line was accepted")
	}
}

func TestPlanNetChangedOnAddrKeys(t *testing.T) {
	f := newFakeRadio(t)
	uci := map[string]string{ // the two radios netifd lists in the fixture (as TestBuildRadioPlan)
		"wireless.@wifi-device[0]": "wifi-device", "wireless.@wifi-device[1]": "wifi-device",
		"wireless.radio0.type": "mac80211", "wireless.radio1.type": "morse",
	}
	get := func(k string) (string, bool) { v, ok := uci[k]; return v, ok }
	in := radioPlanIn{Status: f.st, Get: get, ShaBefore: "a", ShaNow: "a", // the wireless file did not change
		Changed: []string{"network.ahwlan.ipaddr", "dhcp.ahwlan.start"}}
	p, err := buildRadioPlan(in)
	if err != nil {
		t.Fatal(err)
	}
	if p.FileChanged || !p.NetChanged {
		t.Fatalf("an address change: FileChanged %v NetChanged %v, want false true", p.FileChanged, p.NetChanged)
	}
	in.Changed = []string{"dropbear.@dropbear[0].PasswordAuth"}
	if p, _ = buildRadioPlan(in); p.NetChanged {
		t.Fatal("a change outside network/dhcp marked the network changed")
	}
}

func TestApplyReloadsOnAddrChange(t *testing.T) {
	f := newFakeRadio(t)
	dhcp := 0
	s := f.sys()
	s.dhcpReload = func() error { dhcp++; return nil }
	s.kernAddr = func() ([]string, error) { return []string{"10.41.72.239"}, nil }
	p := radioPlan{NetChanged: true, WantAddr: "10.41.72.239", All: []string{"radio0", "radio1"}}
	if err := radioStep(s, p, 30*time.Second); err != nil {
		t.Fatalf("radio step: %v", err)
	}
	if f.n("reload") != 1 || dhcp != 1 {
		t.Fatalf("an address change: network reloads %d, dnsmasq reloads %d, want 1 and 1 (calls %v)", f.n("reload"), dhcp, f.calls)
	}
}

func TestApplyJudgesKernelAddr(t *testing.T) {
	f := newFakeRadio(t)
	s := f.sys()
	s.dhcpReload = func() error { return nil }
	addrs := []string{"10.41.167.68"} // the old one is still up
	s.kernAddr = func() ([]string, error) { return addrs, nil }
	p := radioPlan{NetChanged: true, WantAddr: "10.41.72.239", All: []string{"radio0", "radio1"}}
	if err := radioStep(s, p, 10*time.Second); err == nil {
		t.Fatal("the step passed while the kernel still had the old address only")
	}
	f2 := newFakeRadio(t)
	s2 := f2.sys()
	s2.dhcpReload = func() error { return nil }
	n := 0
	s2.kernAddr = func() ([]string, error) { // the new address appears after a while
		n++
		if n < 3 {
			return []string{"10.41.167.68"}, nil
		}
		return []string{"10.41.72.239"}, nil
	}
	if err := radioStep(s2, p, 30*time.Second); err != nil {
		t.Fatalf("the new address came up and the step still failed: %v", err)
	}
}
