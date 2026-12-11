package rwrite

// The dead-man of a change that is applied at runtime (docs/design/255-radio-owner-design-v3.md §2, §5.2, §8): the
// reboot Apply schedules is armed at the commit, and the applier may only move it through the three methods here and
// Report. Whatever happens to the applier — it fails, it hangs, the helper dies — the node ends in today's
// "reboot → S11 → report".

import (
	"bytes"
	"time"
)

// arm is one scheduled reboot. Its fields are the Store's armMu's.
type arm struct {
	op       []byte        // last_op op of the change (nil: the factory reset)
	d        time.Duration // the wait of the current gen
	gen      int           // Extend and RebootNow start a new wait
	fired    bool          // the reboot is ordered: no Extend, no Report
	extended bool          // Extend was accepted once
	disarmed bool          // a Report was written: no reboot
	kick     chan struct{} // a new wait started
	cancel   chan struct{} // closed by the disarm
}

// await waits out the arm and reports whether the reboot is to be done now (false: disarmed or the store stopped).
func (s *Store) await(a *arm) bool {
	for {
		s.armMu.Lock()
		gen, d := a.gen, a.d
		select { // this wait is the newest: a kick sent before now is already served
		case <-a.kick:
		default:
		}
		s.armMu.Unlock()
		if d > 0 {
			select {
			case <-s.env.After(d):
			case <-a.kick:
				continue
			case <-a.cancel:
				return false
			case <-s.stop:
				return false
			}
		}
		s.armMu.Lock()
		switch {
		case a.disarmed:
			s.armMu.Unlock()
			return false
		case a.gen != gen: // moved while this wait ended: wait the new one
			s.armMu.Unlock()
			continue
		}
		if !a.fired && a.extended {
			s.env.Logf("rwrite: the change was published and not reported in time: rebooting")
		}
		a.fired = true
		s.armMu.Unlock()
		return true
	}
}

func (a *arm) restart(d time.Duration) {
	a.gen++
	a.d = d
	select {
	case a.kick <- struct{}{}:
	default:
	}
}

// pendingHere: op is the change this boot committed and that still waits (the caller holds the store's lock).
func (s *Store) pendingHere(op []byte) bool {
	if len(op) == 0 || !s.waitingReboot() {
		return false
	}
	a, _ := s.Effective()
	return bytes.Equal(a.LastOp.Op, op)
}

// Extend moves the armed reboot of op to d from now (A9: the publish). It is accepted once per op, and only while the
// reboot is not ordered; false = nothing changed and the caller must not publish.
func (s *Store) Extend(op []byte, d time.Duration) bool {
	unlock, err := s.env.Lock()
	if err != nil {
		return false
	}
	defer unlock()
	if d <= 0 || !s.pendingHere(op) {
		return false
	}
	s.armMu.Lock()
	defer s.armMu.Unlock()
	a := s.arm
	if a == nil || !bytes.Equal(a.op, op) || a.fired || a.extended || a.disarmed {
		return false
	}
	a.extended = true
	a.restart(d)
	return true
}

// RebootNow orders the reboot of op now (any failure of the applier): C6 from here — the store's delay, the reboot,
// one retry, failed(reboot). It reports whether the reboot is ordered; false = op is not the change that waits.
func (s *Store) RebootNow(op []byte) bool {
	unlock, err := s.env.Lock()
	if err != nil {
		return false
	}
	defer unlock()
	if !s.pendingHere(op) {
		return false
	}
	s.armMu.Lock()
	a := s.arm
	if a != nil && bytes.Equal(a.op, op) && !a.disarmed {
		if !a.fired {
			a.fired = true
			a.restart(s.env.RebootDelay)
		}
		s.armMu.Unlock()
		return true
	}
	s.armMu.Unlock()
	s.schedule(op, s.env.RebootDelay, true) // no reboot is scheduled for it (cannot happen: Apply and Open arm one)
	return true
}
