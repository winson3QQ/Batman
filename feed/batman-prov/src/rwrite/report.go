package rwrite

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"batman-prov/rstore"
)

// ErrNoReport: no last_op is awaiting a report (or it is not the one named).
var ErrNoReport = errors.New("rwrite: nothing to report")

// ErrFired: the reboot of this change is already ordered (its dead-man fired, RebootNow, or a helper that restarted
// with the change still waiting); nothing was written and the next boot reports.
var ErrFired = errors.New("rwrite: the reboot of this change is already ordered")

// HeadGen is the generation HEAD names (0 for a factory HEAD).
func (s *Store) HeadGen() uint64 {
	unlock, err := s.env.Lock()
	if err != nil {
		return 0
	}
	defer unlock()
	return headGen(s.base)
}

func headGen(base string) uint64 {
	f := strings.Fields(base)
	if len(f) < 2 || f[0] != "gen" {
		return 0
	}
	n, _ := strconv.ParseUint(f[1], 10, 64)
	return n
}

// Awaiting is §5 step 3's first rows: last_op pending, committed in an earlier boot, and this boot is not an OTA trial
// (I-4: a trial neither decides nor writes). The boot that committed it waits for its reboot instead (N50).
func (s *Store) Awaiting() (*rstore.LastOp, bool) {
	unlock, err := s.env.Lock()
	if err != nil {
		return nil, false
	}
	defer unlock()
	a, _ := s.Effective()
	if a == nil || !owed(a.LastOp, s.env.BootID()) || a.LastOp.CommitBootID == s.env.BootID() || s.env.Trial() {
		return nil, false
	}
	lo := *a.LastOp
	return &lo, true
}

// owed: last_op still waits for its report in boot — pending, or failed(reboot) written in an earlier boot (S5 / S5′
// end at any boot, which applies the committed generation: design v3 §6; until this the App kept showing
// "請將節點斷電重開" after the node had been restarted, 47ee 2026-12-14).
func owed(lo *rstore.LastOp, boot string) bool {
	return lo != nil && (lo.Result == "pending" || (lo.Result == "failed(reboot)" && lo.CommitBootID != boot))
}

// ShownResult: last_op's result as status key 10 says it in this boot. A failed(reboot) written in an earlier boot is
// being reported (the S89 judge may take 120 s): it reads "pending", not S5′ — otherwise the App tells the owner to
// cut the power of a node that has just been restarted (review of the fix above, finding 1).
func (s *Store) ShownResult(lo *rstore.LastOp) string {
	if lo == nil {
		return ""
	}
	if lo.Result == "failed(reboot)" && owed(lo, s.env.BootID()) {
		return "pending"
	}
	return lo.Result
}

// Report commits result as last_op's result, if last_op is still the op named and owed its report. A p5 that cannot
// be written leaves it as it was — pending, or an earlier boot's failed(reboot) — and the next boot reports again
// (ErrStorage; the caller records storage-ro in RUNDIR).
// In the boot that committed the change (#255 runtime apply, A12) a report that is written disarms the reboot armed at
// the commit; once that reboot is ordered the report is refused (ErrFired). The dead-man cannot fire while the report
// is being written: it is held from the check to the disarm.
func (s *Store) Report(op []byte, result string) error {
	unlock, err := s.env.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if s.env.Trial() {
		return ErrBusy
	}
	a, c := s.Effective()
	if a == nil || !owed(a.LastOp, s.env.BootID()) || string(a.LastOp.Op) != string(op) {
		return ErrNoReport
	}
	s.armMu.Lock()
	defer s.armMu.Unlock()
	arm := s.arm
	if arm != nil && string(arm.op) != string(op) {
		arm = nil
	}
	if arm != nil && arm.fired {
		return ErrFired
	}
	a.LastOp.Result = result
	un, err := s.env.MountRW()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrStorage, err)
	}
	defer un()
	if _, err := s.commit(a, c); err != nil {
		return err
	}
	s.clearUnpersisted()
	if arm != nil {
		arm.disarmed = true
		close(arm.cancel)
		s.arm = nil
	}
	return nil
}
