package rwrite

import (
	"fmt"

	"batman-prov/rstore"
)

// Carry is the carried commit (docs/design/255-s8-carried.md §4-4): R's auth.cont becomes c — what the running
// overlay holds, already through the acceptance rules — and nothing else changes: no last_op, no reboot. Every
// condition is judged under the store's lock, like the other writes:
//
//	an OTA trial, an armed OTA, hold() true (the caller's own reason to wait: maintenance mode — it must take no
//	lock that is ever held while this store's lock is taken), closes held unpersisted, a change waiting for its
//	report                                                                                -> ErrBusy (ask again later);
//	a factory HEAD (no claimed generation: a reset was committed)                         -> nothing, done;
//	c equal to what R holds                                                               -> nothing, done (no p5 mount).
//
// written reports a new generation. The values are not owner-signed: the caller is the only producer, and S11 checks
// an address group again before it applies it.
func (s *Store) Carry(c *rstore.Cont, hold func() bool) (written bool, err error) {
	return s.carryWith(hold, func(*rstore.Cont) (*rstore.Cont, bool) { return c, true })
}

// CarryName is the carried commit since #463 (docs/design/463-address-plan-design-v3.md §3): R's hostname becomes name
// ("" = none) and R's address group stays exactly as R holds it, read under the same lock — so a re-pick or a
// back-fill that lands between the caller's read of R and this write is never undone.
func (s *Store) CarryName(name string, hold func() bool) (written bool, err error) {
	return s.carryWith(hold, func(cur *rstore.Cont) (*rstore.Cont, bool) {
		var addr *rstore.Addr
		if cur != nil && cur.Addr != nil {
			a := *cur.Addr
			addr = &a
		}
		return contOf(name, addr), true
	})
}

// SetAddr writes R's address group (#463 back-fill, design §5.6), the hostname kept; under the lock it first asks
// replace(R's current address group) and writes nothing when that says false (the back-fill: only an address that is
// absent or outside the zones is replaced, never one a re-pick wrote meanwhile).
func (s *Store) SetAddr(a *rstore.Addr, replace func(*rstore.Addr) bool, hold func() bool) (written bool, err error) {
	return s.carryWith(hold, func(cur *rstore.Cont) (*rstore.Cont, bool) {
		var name string
		var old *rstore.Addr
		if cur != nil {
			name, old = cur.Hostname, cur.Addr
		}
		if replace != nil && !replace(old) {
			return nil, false
		}
		n := *a
		return contOf(name, &n), true
	})
}

// contOf: the Cont for a hostname and an address group; nil when neither is there (rstore.Cont's rule).
func contOf(name string, a *rstore.Addr) *rstore.Cont {
	if name == "" && a == nil {
		return nil
	}
	return &rstore.Cont{Hostname: name, Addr: a}
}

// carryWith: the shared body — every condition judged under the store's lock; next gives the Cont to write from the
// one R holds (false = write nothing).
func (s *Store) carryWith(hold func() bool, next func(cur *rstore.Cont) (*rstore.Cont, bool)) (written bool, err error) {
	unlock, err := s.env.Lock()
	if err != nil {
		return false, err
	}
	defer unlock()
	if s.env.Trial() || s.env.OTAArmed() || (hold != nil && hold()) {
		return false, ErrBusy
	}
	if s.a == nil {
		return false, nil
	}
	if len(s.unp) > 0 || (s.a.LastOp != nil && s.a.LastOp.Result == "pending") {
		return false, ErrBusy
	}
	c, ok := next(s.a.Cont)
	if !ok || s.a.Cont.Equal(c) {
		return false, nil
	}
	un, err := s.env.MountRW()
	if err != nil {
		return false, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	defer un()
	a := cloneAuth(s.a)
	a.Cont = c.Clone()
	if _, err := s.commit(a, cloneCfg(s.c)); err != nil {
		return false, err
	}
	return true, nil
}
