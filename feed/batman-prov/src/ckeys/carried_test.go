package ckeys

// Trace: docs/design/255-s8-carried.md, 255-state-layout-trace.md §10.
//   N76 — the acceptance rules (§4-3): one failing input per rule, the two groups independent, everything
//         openmanetd 1.3.10 itself produces for 3-30 nodes joining in order is accepted.
//   N78 — the S11 apply (§5): the whole result of the address reservation in two steps, the marker only after the
//         read-back; a failed or cut-short step 1 leaves a bootstrap overlay; the hostname rule.
//   N85 — an address group in R that fails the rules is treated as absent (not a lock-down).
// Negative controls on main 17bf538 (recorded 2026-12-02): continuity() writes 5 keys in ONE batch with the marker
// (TestS8ApplyWholeReservation: dhcp.ahwlan stays 100/150 and network.lan stays; TestS8MarkerOnlyAfterReadBack: the
// marker is committed although a set was dropped).

import (
	"fmt"
	"strings"
	"testing"

	"batman-prov/rstore"
)

func reservedSource() Source {
	return Source{Hostname: "BCM2711-47ee", Proto: "static", IPAddr: "10.41.134.15", Netmask: "255.255.0.0",
		Marker: "1", DHCPStart: "116", DHCPLimit: "16"}
}

func TestS8AcceptReserved(t *testing.T) {
	c, nw, aw := Accept(reservedSource())
	if c == nil || c.Hostname != "BCM2711-47ee" || c.Addr == nil || c.Addr.IPAddr != "10.41.134.15" || c.Addr.DHCPStart != 116 || nw != "" || aw != "" {
		t.Fatalf("a reserved overlay was not accepted: %+v %q %q", c, nw, aw)
	}
}

// N76: each address rule, one failing input; the name group is still carried.
func TestS8AcceptAddressRules(t *testing.T) {
	cases := map[string]struct {
		mut func(*Source)
		why string
	}{
		"bootstrap marker 0":      {func(s *Source) { s.Marker = "0" }, "not-reserved"},
		"marker missing":          {func(s *Source) { s.Marker = "" }, "not-reserved"},
		"proto dhcp":              {func(s *Source) { s.Proto = "dhcp" }, "proto"},
		"netmask /24":             {func(s *Source) { s.Netmask = "255.255.255.0" }, "netmask"},
		"lan still there":         {func(s *Source) { s.Lan = true }, "lan-present"},
		"limit 150 (factory)":     {func(s *Source) { s.DHCPLimit = "150" }, "dhcp-limit"},
		"limit 17":                {func(s *Source) { s.DHCPLimit = "17" }, "dhcp-limit"},
		"start missing":           {func(s *Source) { s.DHCPStart = "" }, "dhcp-start"},
		"start 0":                 {func(s *Source) { s.DHCPStart = "0" }, "address-range"},
		"start leading zero":      {func(s *Source) { s.DHCPStart = "0116" }, "dhcp-start"},
		"start negative":          {func(s *Source) { s.DHCPStart = "-1" }, "dhcp-start"},
		"start past the /16":      {func(s *Source) { s.DHCPStart = "65520" }, "address-range"},
		"outside 10.41/16":        {func(s *Source) { s.IPAddr = "192.168.1.1" }, "address-range"},
		"gateway range (third 0)": {func(s *Source) { s.IPAddr = "10.41.0.7" }, "address-range"},
		"third 253":               {func(s *Source) { s.IPAddr = "10.41.253.7" }, "address-range"},
		"bootstrap range 254":     {func(s *Source) { s.IPAddr = "10.41.254.77" }, "address-range"},
		"third 255":               {func(s *Source) { s.IPAddr = "10.41.255.7" }, "address-range"},
		"fourth 0":                {func(s *Source) { s.IPAddr = "10.41.12.0" }, "address-range"},
		"fourth 255":              {func(s *Source) { s.IPAddr = "10.41.12.255" }, "address-range"},
		"not an address":          {func(s *Source) { s.IPAddr = "10.41.1.1; reboot" }, "address-range"},
		"leading zero octet":      {func(s *Source) { s.IPAddr = "10.41.012.1" }, "address-range"},
		"ipv6":                    {func(s *Source) { s.IPAddr = "fe80::1" }, "address-range"},
	}
	for name, tc := range cases {
		s := reservedSource()
		tc.mut(&s)
		c, _, aw := Accept(s)
		if c == nil || c.Addr != nil {
			t.Errorf("%s: address group carried (%+v)", name, c)
			continue
		}
		if aw != tc.why {
			t.Errorf("%s: refused for %q, want %q", name, aw, tc.why)
		}
		if c.Hostname != "BCM2711-47ee" {
			t.Errorf("%s: the name group was dropped with the address group", name)
		}
	}
	// the last start that fits (openmanetd: start + 15 <= 65534)
	s := reservedSource()
	s.DHCPStart = "65519"
	if c, _, _ := Accept(s); c == nil || c.Addr == nil {
		t.Error("start 65519 refused")
	}
}

// N76: the name group — openmanetd's own rename accepts [a-zA-Z0-9_-]+; a name it cannot be carried under leaves
// the address group alone.
func TestS8AcceptHostname(t *testing.T) {
	for _, ok := range []string{"team_a", "-x-", "A", strings.Repeat("a", 63)} {
		s := reservedSource()
		s.Hostname = ok
		if c, nw, _ := Accept(s); c == nil || c.Hostname != ok || nw != "" {
			t.Errorf("%q not carried", ok)
		}
	}
	for _, bad := range []string{"", strings.Repeat("a", 64), "a b", "a.b", "a'b", "a\nb", "名"} {
		s := reservedSource()
		s.Hostname = bad
		c, nw, _ := Accept(s)
		if c == nil || c.Hostname != "" || nw != "hostname-format" {
			t.Errorf("%q carried or not reported (%+v %q)", bad, c, nw)
		}
		if c == nil || c.Addr == nil {
			t.Errorf("%q: the address group was dropped with the name group", bad)
		}
	}
	// neither group: nothing carried at all
	s := reservedSource()
	s.Hostname, s.Marker = "a b", "0"
	if c, _, _ := Accept(s); c != nil {
		t.Errorf("an empty Cont: %+v", c)
	}
}

// N76 (review r2 B M1): what openmanetd 1.3.10 produces without any attacker must be accepted. Nodes joining in
// order: the m-th (m >= 3) takes 10.41.1.(m-2) (uci_network.go, the sequential branch) and the DHCP range
// 100 + 16(m-1) (uci_dhcp.go CalculateAvailableDHCPStart: the first gap between the other nodes' ranges; fixed
// addresses are not looked at) — from the 11th on the address lies inside the node's own range. Computed from the
// source's rule, not by running openmanetd.
func TestS8AcceptWhatOpenmanetdProduces(t *testing.T) {
	inOwnRange := 0
	for m := 3; m <= 30; m++ {
		s := reservedSource()
		s.IPAddr = fmt.Sprintf("10.41.1.%d", m-2)
		start := 100 + 16*(m-1)
		s.DHCPStart = fmt.Sprint(start)
		if off := 256 + (m - 2); off >= start && off < start+16 {
			inOwnRange++
		}
		if c, _, aw := Accept(s); c == nil || c.Addr == nil {
			t.Errorf("node %d of an ordered join (%s, start %d) refused: %s", m, s.IPAddr, start, aw)
		}
	}
	if inOwnRange == 0 {
		t.Fatal("the table has no address inside its own range: it does not test what it claims")
	}
}

// ---- N78: S11 ------------------------------------------------------------------------------------------------------

func carried() *rstore.Cont {
	return &rstore.Cont{Hostname: "team_a", Addr: &rstore.Addr{IPAddr: "10.41.134.15", DHCPStart: 116}}
}

func withCont(c *rstore.Cont) Desired {
	d := member()
	d.Cont = c
	return d
}

// reservedGolden: the carried keys as openmanetd 1.3.10 left them on node 02 after its own reservation (probe P4,
// 2026-12-02; address and start of the test's Cont). network.ahwlan.dns is not a carried key.
var reservedGolden = map[string]string{
	"network.ahwlan.proto": "static", "network.ahwlan.device": "br-ahwlan", "network.ahwlan.ipaddr": "10.41.134.15",
	"network.ahwlan.netmask": "255.255.0.0", "network.ahwlan.ip6assign": "64", "network.ahwlan.ip6ifaceid": "eui64",
	"network.ahwlan.ip6class": "local",
	"dhcp.ahwlan":             "dhcp", "dhcp.ahwlan.interface": "ahwlan", "dhcp.ahwlan.start": "116", "dhcp.ahwlan.limit": "16",
	"dhcp.ahwlan.leasetime": "1h", "dhcp.ahwlan.force": "1", // #463 design v3 §5.2: 1h (openmanetd wrote 12h)
	"openmanetd.config.dhcpconfigured": "1",
}

func TestS8ApplyWholeReservation(t *testing.T) {
	u := node()
	r := apply(t, u, withCont(carried()))
	for k, v := range reservedGolden {
		if u.m[k] != v {
			t.Errorf("%s = %q, want %q", k, u.m[k], v)
		}
	}
	for k := range u.m {
		if strings.HasPrefix(k, "network.lan") || strings.HasPrefix(k, "dhcp.lan") {
			t.Errorf("%s still there", k)
		}
	}
	if u.m["network.ahwlan.dns"] != "1.1.1.1" {
		t.Error("dns (not a carried key) was touched")
	}
	if u.m["system.@system[0].hostname"] != "team_a" || r.Hostname != "team_a" {
		t.Errorf("hostname %q, kernel hostname to set %q", u.m["system.@system[0].hostname"], r.Hostname)
	}
	// the marker is a batch of its own, after everything else was committed
	last := u.batches[len(u.batches)-1]
	if len(u.batches) < 2 || last != "set openmanetd.config.dhcpconfigured='1'\ncommit openmanetd\n" {
		t.Fatalf("the marker was not written in a step of its own: %q", u.batches)
	}
	for _, b := range u.batches[:len(u.batches)-1] {
		if strings.Contains(b, "dhcpconfigured") {
			t.Fatal("the marker is in the first step")
		}
	}
	// the read-back: nothing left, no drift
	rr, err := ApplyUCI(DryUCI{Inner: u}, withCont(carried()))
	if err != nil || len(rr.Changed) != 0 || len(rr.ContDrift) != 0 {
		t.Fatalf("read-back after a full apply: %v %v %v", err, rr.Changed, rr.ContDrift)
	}
}

// A set that did not take (uci answered 0, the value is not there): the marker is not written, the apply fails
// (valid -> f5 internal), and the next boot applies again.
func TestS8MarkerOnlyAfterReadBack(t *testing.T) {
	for _, drop := range []string{"set dhcp.ahwlan.start=", "set network.ahwlan.ipaddr=", "delete network.lan", "set dhcp.ahwlan.limit="} {
		u := node()
		u.dropLine = drop
		_, err := ApplyUCI(u, withCont(carried()))
		if err == nil {
			t.Fatalf("%s dropped: apply succeeded", drop)
		}
		if strings.Contains(err.Error(), "10.41.134.15") || strings.Contains(err.Error(), "116") {
			t.Errorf("the error carries a value: %v", err)
		}
		if u.m["openmanetd.config.dhcpconfigured"] != "0" {
			t.Fatalf("%s dropped: the marker was written", drop)
		}
		u.dropLine = ""
		apply(t, u, withCont(carried())) // the next boot
		if u.m["openmanetd.config.dhcpconfigured"] != "1" || u.m["dhcp.ahwlan.start"] != "116" || u.m["system.@system[0].hostname"] != "team_a" {
			t.Fatalf("%s: the second apply did not complete: %v", drop, u.m)
		}
	}
}

// A batch that fails (uci rc != 0) between the two steps, or the marker's own write failing: an error, and a
// bootstrap overlay.
func TestS8ApplyFailures(t *testing.T) {
	u := node()
	u.failBatch = 1 // step 1
	if _, err := ApplyUCI(u, withCont(carried())); err == nil || u.m["openmanetd.config.dhcpconfigured"] != "0" {
		t.Fatalf("step 1 failed: err %v marker %q", err, u.m["openmanetd.config.dhcpconfigured"])
	}
	u = node()
	u.failBatch = 2 // the marker
	if _, err := ApplyUCI(u, withCont(carried())); err == nil || u.m["openmanetd.config.dhcpconfigured"] != "0" {
		t.Fatalf("marker write failed: err %v", err)
	}
	// the marker's write answered 0 but did not take: found by its own read-back
	u = node()
	u.dropLine = "set openmanetd.config.dhcpconfigured="
	if _, err := ApplyUCI(u, withCont(carried())); err == nil {
		t.Fatal("a marker that did not take was not noticed")
	}
	// power cut after step 1 (the marker never written): the read-back pass says "not done", the next boot finishes
	u = node()
	u.failBatch = 2
	ApplyUCI(u, withCont(carried()))
	u.failBatch = 0
	if _, err := ApplyUCI(DryUCI{Inner: u}, withCont(carried())); err == nil {
		t.Fatal("read-back passed although the marker is missing")
	}
	apply(t, u, withCont(carried()))
	if u.m["openmanetd.config.dhcpconfigured"] != "1" {
		t.Fatal("the next boot did not finish the apply")
	}
}

// N85: R's address group outside the rules -> as if absent: the overlay stays bootstrap (openmanetd reserves again),
// no error (not a lock-down); the hostname is still applied.
func TestS8BadAddressInRIsAbsent(t *testing.T) {
	for _, a := range []rstore.Addr{{IPAddr: "192.168.1.1", DHCPStart: 116}, {IPAddr: "10.41.0.5", DHCPStart: 116}, {IPAddr: "10.41.12.1", DHCPStart: 65530}} {
		u := node()
		ad := a
		r := apply(t, u, withCont(&rstore.Cont{Hostname: "team_a", Addr: &ad}))
		if u.m["network.ahwlan.ipaddr"] != "10.41.254.77" || u.m["openmanetd.config.dhcpconfigured"] != "0" || u.m["dhcp.ahwlan.limit"] != "150" {
			t.Errorf("%+v applied: %v", a, u.m)
		}
		if _, ok := u.m["network.lan"]; !ok {
			t.Errorf("%+v: network.lan deleted", a)
		}
		if u.m["system.@system[0].hostname"] != "team_a" || r.Hostname != "team_a" {
			t.Errorf("%+v: hostname not applied", a)
		}
	}
}

// The groups are independent on the way back too; and the marker missing is a bootstrap overlay like 0.
func TestS8ApplyGroups(t *testing.T) {
	u := node()
	r := apply(t, u, withCont(&rstore.Cont{Addr: &rstore.Addr{IPAddr: "10.41.134.15", DHCPStart: 116}}))
	if u.m["system.@system[0].hostname"] != "BCM2711-47ee" || r.Hostname != "" || u.m["network.ahwlan.ipaddr"] != "10.41.134.15" {
		t.Fatalf("address only: %v %q", u.m, r.Hostname)
	}
	u = node()
	delete(u.m, "openmanetd.config.dhcpconfigured")
	apply(t, u, withCont(&rstore.Cont{Hostname: "team_a"}))
	if u.m["system.@system[0].hostname"] != "team_a" || u.m["network.ahwlan.ipaddr"] != "10.41.254.77" {
		t.Fatalf("name only: %v", u.m)
	}
	if _, ok := u.m["openmanetd.config.dhcpconfigured"]; ok {
		t.Fatal("name only: the marker was written")
	}
}

// An overlay that reserved already (the marker is 1). #463 design v3 §5.4 replaced the S8 rule for the address: R is
// the only source, so the address group is written back to R's values; the hostname keeps the S8 rule (review r2 A m1:
// a name changed back on this slot is not overwritten by R's) and is reported.
func TestS8ReservedOverlayIsKept(t *testing.T) {
	u := node()
	apply(t, u, withCont(carried()))
	u.m["network.ahwlan.ipaddr"] = "10.41.99.1" // something moved it
	u.m["dhcp.ahwlan.start"] = "132"
	u.m["system.@system[0].hostname"] = "BCM2711-47ee" // renamed back in the web UI
	r := apply(t, u, withCont(carried()))
	if u.m["network.ahwlan.ipaddr"] != "10.41.134.15" || u.m["dhcp.ahwlan.start"] != "116" {
		t.Fatalf("R's address not written back: %s %s", u.m["network.ahwlan.ipaddr"], u.m["dhcp.ahwlan.start"])
	}
	if u.m["system.@system[0].hostname"] != "BCM2711-47ee" || r.Hostname != "" {
		t.Fatal("the hostname was written on a reserved overlay")
	}
	if strings.Join(r.ContDrift, ",") != "system.@system[0].hostname" {
		t.Fatalf("drift %v", r.ContDrift)
	}
}

// ip6class is a list in uci (openmanetd and meshpoint use add_list): an option left by something else is replaced by
// a list, an equal value is left alone.
func TestS8IP6ClassIsAList(t *testing.T) {
	u := node()
	u.m["network.ahwlan.ip6class"] = "ULA"
	apply(t, u, withCont(carried()))
	all := strings.Join(u.batches, "")
	if !strings.Contains(all, "delete network.ahwlan.ip6class\nadd_list network.ahwlan.ip6class='local'\n") {
		t.Fatalf("ip6class not rewritten as a list: %q", all)
	}
	u = node()
	apply(t, u, withCont(carried()))
	if strings.Contains(strings.Join(u.batches, ""), "ip6class") {
		t.Fatal("an equal ip6class was rewritten")
	}
}
