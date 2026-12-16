package ckeys

// The node's address plan (#463, docs/design/463-address-plan-design-v3.md §5.1, §5.2, §5.6; trace 463-trace.md §1).
// The node address and the node's 16-address phone range are derived from the eth0 MAC at claim (the Doodle Labs model)
// or picked at random by the owner's addr/repick. Inputs are the MAC and a local random source only: never anything a
// neighbour sent, and never a probe of the network (design §1: a probe would add the missing element of US 8116336).
//
// Zones inside 10.41.0.0/16 (owner 2026-12-13: nodes get half):
//   node addresses   10.41.<1-127>.<1-254>
//   phone ranges     16 addresses from 10.41.128.0 on, never in 10.41.253.x / 10.41.254.x (upstream's reserved and
//                    bootstrap blocks); 2015 usable blocks of 16.
// Every ZoneOK value also passes AddrOK, so an older image reads it (design §8 downgrade).

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"

	"batman-prov/rstore"
)

const (
	nodeThirdMax  = 127
	phoneBase     = 32768 // 10.41.128.0, as an offset from 10.41.0.0 (dnsmasq's start)
	phoneBlock    = 16    // = ContDHCPLimit
	phoneBlocks   = 2015  // 2047 blocks of 16 from 10.41.128.0, minus the 32 in 10.41.253.x and 10.41.254.x
	phoneSkipFrom = 2000  // block 2000 starts 10.41.253.0
	phoneSkip     = 32
)

// phoneStart: the k-th usable phone block (0 <= k < phoneBlocks) as a dnsmasq start offset.
func phoneStart(k uint64) uint64 {
	if k >= phoneSkipFrom {
		k += phoneSkip
	}
	return phoneBase + phoneBlock*k
}

// DeriveAddr: the node address and phone range of a node whose eth0 MAC is mac (6 bytes).
func DeriveAddr(mac net.HardwareAddr) (*rstore.Addr, error) {
	if len(mac) != 6 {
		return nil, fmt.Errorf("ckeys: derive address: a MAC of %d bytes", len(mac))
	}
	b5, b6 := uint64(mac[4]), uint64(mac[5])
	return &rstore.Addr{
		IPAddr:    fmt.Sprintf("10.41.%d.%d", 1+b5%nodeThirdMax, 1+b6%254),
		DHCPStart: phoneStart((b5*256 + b6) % phoneBlocks),
	}, nil
}

// RandomAddr: a node address and phone range from r alone (addr/repick). An unreadable source is an error and no value.
func RandomAddr(r io.Reader) (*rstore.Addr, error) {
	var b [6]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return nil, errors.New("ckeys: random address: no random bytes")
	}
	third := 1 + uint64(b[0])%nodeThirdMax
	fourth := 1 + (uint64(b[1])<<8|uint64(b[2]))%254
	k := (uint64(b[3])<<16 | uint64(b[4])<<8 | uint64(b[5])) % phoneBlocks
	return &rstore.Addr{IPAddr: fmt.Sprintf("10.41.%d.%d", third, fourth), DHCPStart: phoneStart(k)}, nil
}

// ZoneOK: a is inside the #463 zones (stricter than AddrOK, which older images use).
func ZoneOK(a *rstore.Addr) bool {
	if a == nil || !AddrOK(a) {
		return false
	}
	ip, err := netip.ParseAddr(a.IPAddr)
	if err != nil {
		return false
	}
	b := ip.As4()
	if b[2] < 1 || b[2] > nodeThirdMax || b[3] < 1 || b[3] > 254 {
		return false
	}
	s := a.DHCPStart
	if s < phoneBase || (s-phoneBase)%phoneBlock != 0 || s+phoneBlock-1 > contNetSize {
		return false
	}
	if third := s / 256; third == 253 || third == 254 {
		return false
	}
	return true
}
