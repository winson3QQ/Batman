package ckeys

// The carried settings (docs/design/255-s8-carried.md): what the helper may take from the overlay into R
// (Accept, §4-3) and what S11 may put back on a new overlay (AddrOK, §5). The values come from root-only uci files,
// but a layer-2 neighbour can steer what openmanetd writes there, so only what openmanetd's own address reservation
// can produce is accepted. Nothing here is an access key.

import (
	"net/netip"
	"regexp"
	"strconv"

	"batman-prov/rstore"
)

// The fixed part of what openmanetd 1.3.10's address reservation writes (internal/mgmt/address_reservation.go,
// internal/network/uci_dhcp.go:20); the tests pin the version.
const (
	ContNetmask   = "255.255.0.0"
	ContDHCPLimit = "16"
	contNetSize   = 65534 // usable offsets in 10.41.0.0/16, as openmanetd counts them
)

var (
	reContHostname = regexp.MustCompile(`^[A-Za-z0-9_-]{1,63}$`)
	contNet        = netip.MustParsePrefix("10.41.0.0/16")
)

// uci keys of the carried settings.
const (
	kHostname = "system.@system[0].hostname"
	kMarker   = "openmanetd.config.dhcpconfigured"
	kProto    = "network.ahwlan.proto"
	kIPAddr   = "network.ahwlan.ipaddr"
	kNetmask  = "network.ahwlan.netmask"
	kDHCP     = "dhcp.ahwlan"
	kStart    = "dhcp.ahwlan.start"
	kLimit    = "dhcp.ahwlan.limit"
	kLanNet   = "network.lan"
	kLanDHCP  = "dhcp.lan"
)

// AddrOK: an address group S11 may apply and the helper may store — a non-gateway address openmanetd selects
// (10.41.<1-252>.<1-254>) and a DHCP range of its fixed size inside the /16. Whether the address lies in its own
// range is NOT checked: openmanetd ignores fixed addresses when it places the range, so legitimate nodes of a mesh
// of ten or more have that combination.
func AddrOK(a *rstore.Addr) bool {
	if a == nil {
		return false
	}
	ip, err := netip.ParseAddr(a.IPAddr)
	if err != nil || !ip.Is4() || ip.String() != a.IPAddr || !contNet.Contains(ip) {
		return false
	}
	b := ip.As4()
	if b[2] < 1 || b[2] > 252 || b[3] < 1 || b[3] > 254 {
		return false
	}
	return a.DHCPStart >= 1 && a.DHCPStart+15 <= contNetSize
}

// Source is what the overlay holds now (one `uci get` per key; "" = missing).
type Source struct {
	Hostname, Proto, IPAddr, Netmask, Marker, DHCPStart, DHCPLimit string
	Lan                                                            bool // network.lan still exists
}

// ReadSource reads the carried settings' source keys. Any read error is returned: the caller skips this round.
func ReadSource(u UCI) (Source, error) {
	var s Source
	for _, kv := range []struct {
		k   string
		dst *string
	}{{kHostname, &s.Hostname}, {kProto, &s.Proto}, {kIPAddr, &s.IPAddr}, {kNetmask, &s.Netmask},
		{kMarker, &s.Marker}, {kStart, &s.DHCPStart}, {kLimit, &s.DHCPLimit}} {
		v, _, err := u.Get(kv.k)
		if err != nil {
			return Source{}, err
		}
		*kv.dst = v
	}
	_, lan, err := u.Get(kLanNet)
	if err != nil {
		return Source{}, err
	}
	s.Lan = lan
	return s, nil
}

// Accept gives the Cont R should hold for s (nil = nothing carried) and, per group that is not carried, the name of
// the first rule it failed ("" when carried) — the names are for the log, never the refused value.
func Accept(s Source) (c *rstore.Cont, nameWhy, addrWhy string) {
	c = &rstore.Cont{}
	if reContHostname.MatchString(s.Hostname) {
		c.Hostname = s.Hostname
	} else {
		nameWhy = "hostname-format"
	}
	st, serr := strconv.ParseUint(s.DHCPStart, 10, 32)
	switch {
	case s.Marker != "1":
		addrWhy = "not-reserved"
	case s.Proto != "static":
		addrWhy = "proto"
	case s.Netmask != ContNetmask:
		addrWhy = "netmask"
	case s.Lan:
		addrWhy = "lan-present"
	case s.DHCPLimit != ContDHCPLimit:
		addrWhy = "dhcp-limit"
	case serr != nil || strconv.FormatUint(st, 10) != s.DHCPStart:
		addrWhy = "dhcp-start"
	default:
		a := &rstore.Addr{IPAddr: s.IPAddr, DHCPStart: st}
		if AddrOK(a) {
			c.Addr = a
		} else {
			addrWhy = "address-range"
		}
	}
	if c.Hostname == "" && c.Addr == nil {
		return nil, nameWhy, addrWhy
	}
	return c, nameWhy, addrWhy
}

// ContEqual: the same carried settings.
func ContEqual(a, b *rstore.Cont) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Hostname != b.Hostname || (a.Addr == nil) != (b.Addr == nil) {
		return false
	}
	return a.Addr == nil || *a.Addr == *b.Addr
}
