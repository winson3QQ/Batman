//go:build test463

package main

// Trace: docs/design/463-trace.md §3 W1. Design: docs/design/463-address-plan-design-v3.md §3, §5.6.
// The carried commit keeps carrying the hostname but never the address any more: R's address group is written only
// by the claim, addr/repick and the back-fill derivation. Uses only today's API, so on main it builds and FAILS
// (negative control: today ccRound copies the reserved overlay's address into R, TestS8CCRFollowsTheOverlay).

import (
	"testing"

	"batman-prov/rstore"
)

func TestCarriedCommitNoAddr(t *testing.T) {
	// R already holds a derived address: the overlay's reserved one must not replace it
	c := newCC()
	mine := &rstore.Addr{IPAddr: "10.41.72.239", DHCPStart: 32768 + 16*5}
	c.r = &rstore.Cont{Hostname: "team_a", Addr: mine}
	ccRound(c.deps())
	if c.r == nil || c.r.Addr == nil || c.r.Addr.IPAddr != mine.IPAddr || c.r.Addr.DHCPStart != mine.DHCPStart {
		t.Fatalf("the carried commit changed R's address: %+v", c.r)
	}
	// R holds no address: none is taken from the overlay; the hostname still is
	c = newCC()
	c.r = &rstore.Cont{Hostname: "old_name"}
	ccRound(c.deps())
	if c.r == nil || c.r.Addr != nil {
		t.Fatalf("an address was carried from the overlay into R: %+v", c.r)
	}
	if c.r.Hostname != "team_a" {
		t.Fatalf("the hostname is no longer carried: %+v", c.r)
	}
}
