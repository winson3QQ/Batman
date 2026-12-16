//go:build test463

package ckeys

// Trace: docs/design/463-trace.md §1 (Z1-Z6), §2 (S1, S2, S3). Design: docs/design/463-address-plan-design-v3.md.
// Written before the product code (build tag test463): on main they do not build (DeriveAddr, ZoneOK, RandomAddr do
// not exist) or fail (S1, S2: today S11 keeps a reserved overlay's address and writes a 12h lease). The
// implementation PR removes the build tag.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/netip"
	"testing"

	"batman-prov/rstore"
)

func mac(b5, b6 byte) net.HardwareAddr { return net.HardwareAddr{0xd8, 0x3a, 0xdd, 0xf8, b5, b6} }

func ipOf(t *testing.T, a *rstore.Addr) [4]byte {
	t.Helper()
	ip, err := netip.ParseAddr(a.IPAddr)
	if err != nil || !ip.Is4() {
		t.Fatalf("not an IPv4 address: %q", a.IPAddr)
	}
	return ip.As4()
}

// Z1: node address = 10.41.(1 + b5 mod 127).(1 + b6 mod 254).
func TestDeriveNodeAddress(t *testing.T) {
	for _, c := range []struct {
		b5, b6 byte
		want   string
	}{
		{0x47, 0xee, "10.41.72.239"}, // 47ee: 0x47=71 -> 72; 0xee=238 -> 239
		{0x6c, 0x89, "10.41.109.138"},
		{0, 0, "10.41.1.1"},
		{126, 253, "10.41.127.254"},
		{127, 254, "10.41.1.1"},
		{253, 255, "10.41.127.2"}, // 253 mod 127 = 126; 255 mod 254 = 1
		{254, 0, "10.41.1.1"},
		{255, 1, "10.41.2.2"},
	} {
		a, err := DeriveAddr(mac(c.b5, c.b6))
		if err != nil {
			t.Fatalf("%x %x: %v", c.b5, c.b6, err)
		}
		if a.IPAddr != c.want {
			t.Errorf("%02x:%02x -> %s, want %s", c.b5, c.b6, a.IPAddr, c.want)
		}
	}
	for _, bad := range []net.HardwareAddr{nil, {1, 2, 3}, {1, 2, 3, 4, 5, 6, 7, 8}} {
		if _, err := DeriveAddr(bad); err == nil {
			t.Errorf("a MAC of %d bytes was accepted", len(bad))
		}
	}
}

// Z2: two MACs collide exactly when b5 agree mod 127 and b6 agree mod 254.
func TestDeriveCollisionSet(t *testing.T) {
	seen := map[string][2]int{}
	for b5 := 0; b5 < 256; b5++ {
		for b6 := 0; b6 < 256; b6++ {
			a, err := DeriveAddr(mac(byte(b5), byte(b6)))
			if err != nil {
				t.Fatal(err)
			}
			if p, ok := seen[a.IPAddr]; ok {
				if p[0]%127 != b5%127 || p[1]%254 != b6%254 {
					t.Fatalf("%v and %v collide on %s outside the stated set", p, [2]int{b5, b6}, a.IPAddr)
				}
			} else {
				seen[a.IPAddr] = [2]int{b5, b6}
			}
		}
	}
	if len(seen) != 127*254 {
		t.Fatalf("%d distinct node addresses, want %d", len(seen), 127*254)
	}
}

// Z3: phone range start = 32768 + 16k, the block index from the same MAC; never in 10.41.253.x / 10.41.254.x.
func TestDerivePhoneRange(t *testing.T) {
	blocks := map[uint64]bool{}
	for b5 := 0; b5 < 256; b5++ {
		for b6 := 0; b6 < 256; b6++ {
			a, err := DeriveAddr(mac(byte(b5), byte(b6)))
			if err != nil {
				t.Fatal(err)
			}
			s := a.DHCPStart
			if s < 32768 || (s-32768)%16 != 0 || s+15 > 65534 {
				t.Fatalf("%02x:%02x start %d", b5, b6, s)
			}
			third := 128 + (s-32768)/256
			if third == 253 || third == 254 {
				t.Fatalf("%02x:%02x start %d lies in 10.41.%d.x", b5, b6, s, third)
			}
			if !ZoneOK(a) {
				t.Fatalf("%02x:%02x derived value fails ZoneOK: %+v", b5, b6, a)
			}
			blocks[s] = true
		}
	}
	if len(blocks) != 2015 {
		t.Fatalf("%d phone blocks used, want 2015 (2047 minus the 32 in 10.41.253-254)", len(blocks))
	}
}

// Z4: ZoneOK, one failing value per rule.
func TestZoneOK(t *testing.T) {
	ok := &rstore.Addr{IPAddr: "10.41.72.239", DHCPStart: 32768 + 16*5}
	if !ZoneOK(ok) {
		t.Fatal("a good value fails")
	}
	for name, a := range map[string]*rstore.Addr{
		"nil":             nil,
		"not 10.41":       {IPAddr: "10.42.72.239", DHCPStart: 32768},
		"third 0":         {IPAddr: "10.41.0.5", DHCPStart: 32768},
		"third 128":       {IPAddr: "10.41.128.5", DHCPStart: 32768},
		"fourth 0":        {IPAddr: "10.41.5.0", DHCPStart: 32768},
		"fourth 255":      {IPAddr: "10.41.5.255", DHCPStart: 32768},
		"start low":       {IPAddr: "10.41.5.5", DHCPStart: 116},
		"start unaligned": {IPAddr: "10.41.5.5", DHCPStart: 32768 + 8},
		"start in 253":    {IPAddr: "10.41.5.5", DHCPStart: 253 * 256},
		"start in 254":    {IPAddr: "10.41.5.5", DHCPStart: 254*256 + 16},
		"start past end":  {IPAddr: "10.41.5.5", DHCPStart: 65536},
		"not canonical":   {IPAddr: "10.41.05.5", DHCPStart: 32768},
	} {
		if ZoneOK(a) {
			t.Errorf("%s: accepted %+v", name, a)
		}
	}
}

// Z5: every ZoneOK value passes the old images' AddrOK (downgrade safe).
func TestZoneImpliesAddrOK(t *testing.T) {
	r := rand.New(rand.NewSource(463))
	for i := 0; i < 100000; i++ {
		a := &rstore.Addr{
			IPAddr:    fmt.Sprintf("10.41.%d.%d", 1+r.Intn(127), 1+r.Intn(254)),
			DHCPStart: uint64(32768 + 16*r.Intn(2047)),
		}
		if ZoneOK(a) && !AddrOK(a) {
			t.Fatalf("ZoneOK but not AddrOK: %+v", a)
		}
	}
}

// Z6: the re-pick value comes from the local random source only, always passes ZoneOK; an unreadable source is an
// error and no value.
func TestRandomAddr(t *testing.T) {
	src := rand.New(rand.NewSource(1))
	for i := 0; i < 100000; i++ {
		a, err := RandomAddr(src)
		if err != nil {
			t.Fatal(err)
		}
		if !ZoneOK(a) {
			t.Fatalf("random value fails ZoneOK: %+v", a)
		}
	}
	if a, err := RandomAddr(bytes.NewReader(nil)); err == nil || a != nil {
		t.Fatalf("an empty source gave %+v, %v", a, err)
	}
	if a, err := RandomAddr(errReader{}); err == nil || a != nil {
		t.Fatalf("a failing source gave %+v, %v", a, err)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("no entropy") }

var _ io.Reader = errReader{}

