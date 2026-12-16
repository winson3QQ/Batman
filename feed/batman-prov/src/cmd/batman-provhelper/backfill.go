package main

// The back-fill derivation (#463, docs/design/463-address-plan-design-v3.md §5.6; trace 463-trace.md §3 W2-W4).
// A claimed node whose R holds no address group, or one outside the #463 zones (an older node's openmanetd value, or
// none because it was upgraded before the carried commit ran), gets the address derived from its eth0 MAC — the same
// function the claim uses — written into R once, on a valid, committed, non-trial boot. It never reads the overlay
// (no neighbour-steered value can reach R this way). The new address is put on the overlay by S11 at the next boot
// (design §5.4).

import (
	"net"
	"os"
	"strings"
	"time"

	"batman-prov/ckeys"
	"batman-prov/rstore"
	"batman-prov/rwrite"
)

type bfDeps struct {
	verdict   func() string
	trial     func() bool
	committed func() bool
	mac       func() (net.HardwareAddr, error)
	cur       func() (*rstore.Cont, bool) // what R holds; false = not readable
	write     func(c *rstore.Cont) error
}

// backfillRound: one look. true = it wrote R's address group this round.
func backfillRound(d *bfDeps) bool {
	if d.verdict() != rstore.Valid || d.trial() || !d.committed() {
		return false
	}
	cur, ok := d.cur()
	if !ok || (cur != nil && ckeys.ZoneOK(cur.Addr)) {
		return false
	}
	mac, err := d.mac()
	if err != nil {
		return false
	}
	a, err := ckeys.DeriveAddr(mac)
	if err != nil {
		return false
	}
	c := &rstore.Cont{Addr: a}
	if cur != nil {
		c.Hostname = cur.Hostname
	}
	return d.write(c) == nil
}

const (
	bfEvery = 60 * time.Second
	bfTries = 30 // half an hour of a busy store or an unsettled verdict, then not again this boot
)

// runBackfill: until R holds a zone address, the round wrote one, or the tries are used up.
func runBackfill(d *bfDeps, sleep func(time.Duration)) {
	for i := 0; i < bfTries; i++ {
		if cur, ok := d.cur(); ok && cur != nil && ckeys.ZoneOK(cur.Addr) {
			return
		}
		if backfillRound(d) {
			logf("address: R had no address in the zones; derived from eth0 and written (applied at the next boot)")
			return
		}
		sleep(bfEvery)
	}
}

// ethMAC reads eth0's MAC (the derivation's only input).
func ethMAC() (net.HardwareAddr, error) {
	b, err := os.ReadFile("/sys/class/net/eth0/address")
	if err != nil {
		return nil, err
	}
	return net.ParseMAC(strings.TrimSpace(string(b)))
}

// nodeBF wires the back-fill to the node: the store's SetAddr replaces only an address group outside the zones,
// judged under its lock (a re-pick that lands meanwhile is never undone).
func nodeBF(rundir string, st *rwrite.Store, trial, maint func() bool) *bfDeps {
	return &bfDeps{
		verdict:   settledCode(rundir),
		trial:     trial,
		committed: func() bool { return !trial() },
		mac:       ethMAC,
		cur: func() (*rstore.Cont, bool) {
			a, err := st.Snapshot()
			if err != nil || a == nil {
				return nil, false
			}
			return a.Cont, true
		},
		write: func(c *rstore.Cont) error {
			_, err := st.SetAddr(c.Addr, func(old *rstore.Addr) bool { return !ckeys.ZoneOK(old) }, maint)
			return err
		},
	}
}
