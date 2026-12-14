//go:build test463

package main

// Trace: docs/design/463-trace.md §3 W2-W4. Design: docs/design/463-address-plan-design-v3.md §5.6.

import (
	"net"
	"testing"

	"batman-prov/ckeys"
	"batman-prov/rstore"
)

// W2-W4: the back-fill derivation (design §5.6). Interface fixed here for the implementation:
//   backfillRound(d *bfDeps) (wrote bool) — one look at R; when R has no address group, or one that fails
//   ckeys.ZoneOK, and the verdict is valid, the boot is committed and it is not a trial, it writes
//   ckeys.DeriveAddr(mac) into R (the hostname kept). It never reads the overlay.
// On main 970a2e91 this does not build (bfDeps, backfillRound do not exist).

type bfRig struct {
	verdict   string
	trial     bool
	committed bool
	mac       net.HardwareAddr
	r         *rstore.Cont
	writes    int
}

func (b *bfRig) deps() *bfDeps {
	return &bfDeps{
		verdict:   func() string { return b.verdict },
		trial:     func() bool { return b.trial },
		committed: func() bool { return b.committed },
		mac:       func() (net.HardwareAddr, error) { return b.mac, nil },
		cur:       func() (*rstore.Cont, bool) { return b.r, true },
		write: func(c *rstore.Cont) error {
			b.r = c.Clone()
			b.writes++
			return nil
		},
	}
}

func newBF() *bfRig {
	return &bfRig{verdict: "valid", committed: true, mac: net.HardwareAddr{0xd8, 0x3a, 0xdd, 0xf8, 0x47, 0xee}}
}

// W2: four starting points end in the derived value; the hostname stays.
func TestBackfillDerives(t *testing.T) {
	want, err := ckeys.DeriveAddr(net.HardwareAddr{0xd8, 0x3a, 0xdd, 0xf8, 0x47, 0xee})
	if err != nil {
		t.Fatal(err)
	}
	for name, start := range map[string]*rstore.Addr{
		"none":            nil,
		"old high":        {IPAddr: "10.41.200.5", DHCPStart: 116},
		"old low range":   {IPAddr: "10.41.20.5", DHCPStart: 116},
		"bootstrap value": {IPAddr: "10.41.254.7", DHCPStart: 100},
	} {
		b := newBF()
		b.r = &rstore.Cont{Hostname: "team_a", Addr: start}
		if !backfillRound(b.deps()) || b.writes != 1 {
			t.Fatalf("%s: no write (writes %d)", name, b.writes)
		}
		if b.r.Addr == nil || b.r.Addr.IPAddr != want.IPAddr || b.r.Addr.DHCPStart != want.DHCPStart || b.r.Hostname != "team_a" {
			t.Fatalf("%s: R %+v, want the derived %+v with the hostname kept", name, b.r, want)
		}
	}
	// already in the zones: nothing to do
	b := newBF()
	b.r = &rstore.Cont{Hostname: "team_a", Addr: &rstore.Addr{IPAddr: "10.41.5.5", DHCPStart: 32768}}
	if backfillRound(b.deps()) || b.writes != 0 {
		t.Fatalf("a ZoneOK value was rewritten: %+v", b.r)
	}
}

// W3: no back-fill in a trial, on a verdict that is not valid, or before the commit.
func TestBackfillOnlyWhenCommittedValid(t *testing.T) {
	for name, mod := range map[string]func(b *bfRig){
		"trial":         func(b *bfRig) { b.trial = true },
		"not valid":     func(b *bfRig) { b.verdict = "f5 broken" },
		"not committed": func(b *bfRig) { b.committed = false },
	} {
		b := newBF()
		b.r = &rstore.Cont{Hostname: "team_a"}
		mod(b)
		if backfillRound(b.deps()) || b.writes != 0 {
			t.Fatalf("%s: back-fill wrote %+v", name, b.r)
		}
	}
}

// W4: the overlay is never read: bfDeps has no overlay reader at all (a compile-time fact); a ZoneOK-looking value
// that only the overlay holds cannot reach R. Covered by W2 "none" (R ends with the derived value, not 10.41.20.5).
