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
	if s.a.Cont.Equal(c) {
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
