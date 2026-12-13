//go:build test463

package ckeys

// Trace: docs/design/463-trace.md §2 (S1, S2, S3). These use only today's API, so on main they build and S1, S2 FAIL
// (negative control: today S11 keeps a reserved overlay's address and writes a 12h lease); S3 passes (a guard).

import (
	"fmt"
	"testing"

	"batman-prov/rstore"
)

// S1: valid and R holds an address -> S11 writes it on EVERY boot, also over an overlay that reserved already
// (negative control: TestUCIContinuity, uci_test.go:301, asserts the opposite today).
func TestS11WritesRAddrOnReservedOverlay(t *testing.T) {
	want := &rstore.Addr{IPAddr: "10.41.72.239", DHCPStart: 32768 + 16*5}
	u := node()
	apply(t, u, withCont(&rstore.Cont{Hostname: "manet-1", Addr: want}))
	u.m["network.ahwlan.ipaddr"] = "10.41.99.1" // a value someone else left on a reserved overlay
	u.m["dhcp.ahwlan.start"] = "116"
	if u.m["openmanetd.config.dhcpconfigured"] != "1" {
		t.Fatal("setup: the overlay is not reserved")
	}
	r := apply(t, u, withCont(&rstore.Cont{Hostname: "manet-1", Addr: want}))
	if u.m["network.ahwlan.ipaddr"] != want.IPAddr || u.m["dhcp.ahwlan.start"] != fmt.Sprint(want.DHCPStart) {
		t.Fatalf("R's address not written over a reserved overlay: ip %s start %s", u.m["network.ahwlan.ipaddr"], u.m["dhcp.ahwlan.start"])
	}
	if len(r.ContDrift) != 0 {
		t.Fatalf("drift reported instead of written: %v", r.ContDrift)
	}
}

// S2: the lease written is 1h.
func TestS11LeaseOneHour(t *testing.T) {
	u := node()
	apply(t, u, withCont(&rstore.Cont{Hostname: "manet-1", Addr: &rstore.Addr{IPAddr: "10.41.72.239", DHCPStart: 32768}}))
	if u.m["dhcp.ahwlan.leasetime"] != "1h" {
		t.Fatalf("leasetime %q", u.m["dhcp.ahwlan.leasetime"])
	}
}

// S3: not valid (F5) -> no address is written (as today).
func TestS11LockedWritesNoAddr(t *testing.T) {
	u := node()
	d, _ := Compute("f1", nil, nil, Rom{})
	apply(t, u, d)
	if u.m["network.ahwlan.ipaddr"] != "10.41.254.77" || u.m["openmanetd.config.dhcpconfigured"] != "0" {
		t.Fatalf("a locked apply touched the address: %s %s", u.m["network.ahwlan.ipaddr"], u.m["openmanetd.config.dhcpconfigured"])
	}
}
