package rwrite

// #255 runtime apply (docs/design/255-radio-owner-design-v3.md §2, §5.2 A9 / A12, §8) — the reboot armed at the
// commit is the applier's dead-man, and only the Store owns it: Apply arms it, Extend moves it once (the publish),
// RebootNow fires it early (any failure), a Report that is written disarms it; once it has fired, Extend and Report
// refuse. Trace (255-radio-owner-trace.md): B3, D2, D13, E5 / T13, the unit halves of NT-l and NT-m.
// Written before the code.

import (
	"errors"
	"sync"
	"testing"
	"time"
)

// clock is an Env.After that hands out one channel per call and remembers what was asked for.
type clock struct {
	mu    sync.Mutex
	calls []clockCall
}

type clockCall struct {
	d time.Duration
	c chan time.Time
}

func (k *clock) After(d time.Duration) <-chan time.Time {
	k.mu.Lock()
	defer k.mu.Unlock()
	c := make(chan time.Time, 1)
	k.calls = append(k.calls, clockCall{d, c})
	return c
}

// wait returns the n-th timer (from 0) once it has been asked for, and checks its duration.
func (k *clock) wait(t *testing.T, n int, want time.Duration) chan time.Time {
	t.Helper()
	var got clockCall
	waitFor(t, func() bool {
		k.mu.Lock()
		defer k.mu.Unlock()
		if len(k.calls) <= n {
			return false
		}
		got = k.calls[n]
		return true
	})
	if got.d != want {
		t.Fatalf("timer %d waits %s, want %s", n, got.d, want)
	}
	return got.c
}

func (k *clock) count() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.calls)
}

const (
	tWin    = 123 * time.Second // start delay 3 s + T_WIN 120 s
	tJudge  = 210 * time.Second
	tReboot = 5 * time.Second
)

// armed opens a store on a claimed R and commits one change that arms the dead-man at tWin.
func armed(t *testing.T) (*rig, *Store, *clock, []byte) {
	t.Helper()
	r := newRig(t)
	r.seed(keyOwner)
	k := &clock{}
	env := r.env()
	env.After = k.After
	env.RebootDelay = tReboot
	s, err := Open(env)
	if err != nil {
		t.Fatal(err)
	}
	c := ch("claim", true, addKey(keyTwo))
	c.Delay = tWin
	rep, err := s.Apply(c)
	if err != nil || !rep.Reboot || rep.RebootIn != tWin {
		t.Fatal(rep, err)
	}
	return r, s, k, c.Op
}

func noReboot(t *testing.T, r *rig) {
	t.Helper()
	time.Sleep(50 * time.Millisecond)
	if n := r.reboots.Load(); n != 0 {
		t.Fatalf("%d reboots, want none", n)
	}
}

func rebooted(t *testing.T, r *rig, n int32) {
	t.Helper()
	waitFor(t, func() bool { return r.reboots.Load() >= n })
	time.Sleep(20 * time.Millisecond)
	if got := r.reboots.Load(); got != n {
		t.Fatalf("%d reboots, want %d", got, n)
	}
}

// D2 + NT-m (unit half): an applier that never comes back — the timer armed at the commit reboots the node.
func TestDeadManFiresWhenNobodyReports(t *testing.T) {
	r, s, k, _ := armed(t)
	defer s.Stop()
	tm := k.wait(t, 0, tWin)
	noReboot(t, r)
	tm <- time.Now()
	rebooted(t, r, 1)
	if lo := r.disk().LastOp; lo == nil || lo.Result != "pending" {
		t.Fatalf("last_op %+v: the next boot must still report it", lo)
	}
}

// D13: a Report that is written disarms the dead-man — the node does not reboot, and the next open is not busy.
// Negative control: without the disarm the old timer still reboots the node.
func TestReportDisarms(t *testing.T) {
	r, s, k, op := armed(t)
	tm := k.wait(t, 0, tWin)
	if err := s.Report(op, "ok"); err != nil {
		t.Fatal(err)
	}
	tm <- time.Now() // the timer it replaced: nobody may act on it
	noReboot(t, r)
	if s.Busy() {
		t.Fatal("busy after the report")
	}
	if lo := r.disk().LastOp; lo == nil || lo.Result != "ok" {
		t.Fatalf("on disk: %+v", lo)
	}
	done := make(chan struct{})
	go func() { s.Stop(); close(done) }() // the scheduler's goroutine has ended: Stop has nothing to wait for
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop hangs after a disarm")
	}
	noReboot(t, r)
	if n := k.count(); n != 1 {
		t.Fatalf("%d timers asked for, want 1", n)
	}
}

// After a disarm the Store arms the next change by itself, and that timer is independent of the first.
func TestNextChangeArmsAgainAfterDisarm(t *testing.T) {
	r, s, k, op := armed(t)
	defer s.Stop()
	old := k.wait(t, 0, tWin)
	if err := s.Report(op, "ok"); err != nil {
		t.Fatal(err)
	}
	c := Change{Kind: "settings", Op: []byte("second-op-second-op-second-op-00"), Reboot: true, Delay: tWin,
		Mutate: addKey("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIN3 n3")}
	if _, err := s.Apply(c); err != nil {
		t.Fatal(err)
	}
	tm := k.wait(t, 1, tWin)
	old <- time.Now()
	noReboot(t, r)
	if s.Extend(op, tJudge) || s.RebootNow(op) {
		t.Fatal("the first op still moves the dead-man of the second")
	}
	noReboot(t, r)
	tm <- time.Now()
	rebooted(t, r, 1)
}

// NT-l (unit half): the report cannot be written (p5 read-only) — the dead-man stays armed, the node reboots at the
// timer and the next boot finds the report still owed.
func TestReportNotWrittenStaysArmed(t *testing.T) {
	r, s, k, op := armed(t)
	tm := k.wait(t, 0, tWin)
	r.ro = true
	if err := s.Report(op, "ok"); !errors.Is(err, ErrStorage) {
		t.Fatalf("read-only p5: %v", err)
	}
	if !s.Busy() {
		t.Fatal("not busy while the change still waits")
	}
	noReboot(t, r)
	tm <- time.Now()
	rebooted(t, r, 1)
	s.Stop()
	r.ro = false
	r.boot = bootB
	s2 := r.open()
	defer s2.Stop()
	if lo, ok := s2.Awaiting(); !ok || string(lo.Op) != string(op) {
		t.Fatalf("the next boot does not owe the report: %v %+v", ok, lo)
	}
}

// B3 + A9: Extend moves the dead-man to d from now, once per op; the timer it replaced does nothing; the new one fires.
func TestExtendOnce(t *testing.T) {
	r, s, k, op := armed(t)
	defer s.Stop()
	old := k.wait(t, 0, tWin)
	if !s.Extend(op, tJudge) {
		t.Fatal("Extend refused before the timer fired")
	}
	tm := k.wait(t, 1, tJudge)
	old <- time.Now()
	noReboot(t, r)
	if s.Extend(op, tJudge) {
		t.Fatal("a second Extend of the same op was accepted")
	}
	noReboot(t, r)
	if n := k.count(); n != 2 {
		t.Fatalf("%d timers asked for, want 2", n)
	}
	tm <- time.Now()
	rebooted(t, r, 1)
}

// B3: Extend acts only for the op that is pending and armed.
func TestExtendRefusals(t *testing.T) {
	r, s, k, op := armed(t)
	defer s.Stop()
	k.wait(t, 0, tWin)
	if s.Extend([]byte("another-op"), tJudge) || s.Extend(nil, tJudge) {
		t.Fatal("Extend accepted an op that is not the pending one")
	}
	if s.Extend(op, 0) {
		t.Fatal("Extend accepted a zero duration")
	}
	if n := k.count(); n != 1 {
		t.Fatalf("%d timers asked for, want 1", n)
	}
	if err := s.Report(op, "ok"); err != nil {
		t.Fatal(err)
	}
	if s.Extend(op, tJudge) {
		t.Fatal("Extend accepted after the report")
	}
	noReboot(t, r)
}

// B3 (review A-m8 / B-m12): once the dead-man has fired, the applier that wakes up late can neither extend it nor
// report — the reboot is ordered, the next boot reports.
func TestFiredRefusesExtendAndReport(t *testing.T) {
	r, s, k, op := armed(t)
	defer s.Stop()
	tm := k.wait(t, 0, tWin)
	tm <- time.Now()
	rebooted(t, r, 1)
	if s.Extend(op, tJudge) {
		t.Fatal("Extend accepted after the dead-man fired")
	}
	if err := s.Report(op, "ok"); !errors.Is(err, ErrFired) {
		t.Fatalf("Report after the dead-man fired: %v", err)
	}
	if lo := r.disk().LastOp; lo == nil || lo.Result != "pending" {
		t.Fatalf("on disk: %+v", lo)
	}
	if !s.RebootNow(op) {
		t.Fatal("RebootNow after the dead-man fired must say the reboot is ordered")
	}
	rebooted(t, r, 1) // and it orders no second one
}

// A3 / §5.2 failures: RebootNow is C6 from now — the store's delay, then the reboot — and the timer it replaced does
// nothing.
func TestRebootNow(t *testing.T) {
	r, s, k, op := armed(t)
	defer s.Stop()
	old := k.wait(t, 0, tWin)
	if s.RebootNow([]byte("another-op")) || s.RebootNow(nil) {
		t.Fatal("RebootNow accepted an op that is not the pending one")
	}
	noReboot(t, r)
	if !s.RebootNow(op) {
		t.Fatal("RebootNow refused the pending op")
	}
	tm := k.wait(t, 1, tReboot)
	old <- time.Now()
	noReboot(t, r)
	if s.Extend(op, tJudge) {
		t.Fatal("Extend accepted after RebootNow")
	}
	if err := s.Report(op, "ok"); !errors.Is(err, ErrFired) {
		t.Fatalf("Report after RebootNow: %v", err)
	}
	tm <- time.Now()
	rebooted(t, r, 1)
}

// §8: RebootNow does nothing when the op is no longer pending (rebootFailed's own condition).
func TestRebootNowAfterReportDoesNothing(t *testing.T) {
	r, s, k, op := armed(t)
	defer s.Stop()
	k.wait(t, 0, tWin)
	if err := s.Report(op, "ok"); err != nil {
		t.Fatal(err)
	}
	if s.RebootNow(op) {
		t.Fatal("RebootNow accepted an op that was reported")
	}
	noReboot(t, r)
	if n := k.count(); n != 1 {
		t.Fatalf("%d timers asked for, want 1", n)
	}
}

// E5: the reboot RebootNow orders fails twice → last_op failed(reboot) (S5 / S5′), and the Store is no longer busy.
func TestRebootNowFailsTwice(t *testing.T) {
	r, s, k, op := armed(t)
	defer s.Stop()
	r.rcMu.Lock()
	r.rebootRC = []error{errors.New("rc 1"), errors.New("rc 1")}
	r.rcMu.Unlock()
	k.wait(t, 0, tWin)
	if !s.RebootNow(op) {
		t.Fatal("RebootNow refused")
	}
	k.wait(t, 1, tReboot) <- time.Now()
	k.wait(t, 2, retryAfter) <- time.Now()
	waitFor(t, func() bool { lo := r.disk().LastOp; return lo != nil && lo.Result == "failed(reboot)" })
	if n := r.reboots.Load(); n != 2 {
		t.Fatalf("%d reboot attempts, want 2", n)
	}
	if s.Busy() {
		t.Fatal("busy after failed(reboot)")
	}
}

// S5 / S5′ end at any boot (design v3 §6, S5′ row: "重開後 S11 套用已提交的一代"): the boot after a failed(reboot)
// owes the report like a pending one — otherwise the App, which reads failed(reboot) as "請將節點斷電重開", keeps
// saying so after the owner did it (47ee 2026-12-14, #255 batch 1). In the boot that wrote failed(reboot) nothing is
// owed (it was not applied), and once reported the result is final.
func TestFailedRebootIsReportedAtTheNextBoot(t *testing.T) {
	r, s, k, op := armed(t)
	r.rcMu.Lock()
	r.rebootRC = []error{errors.New("rc 1"), errors.New("rc 1")}
	r.rcMu.Unlock()
	k.wait(t, 0, tWin)
	if !s.RebootNow(op) {
		t.Fatal("RebootNow refused")
	}
	k.wait(t, 1, tReboot) <- time.Now()
	k.wait(t, 2, retryAfter) <- time.Now()
	waitFor(t, func() bool { lo := r.disk().LastOp; return lo != nil && lo.Result == "failed(reboot)" })
	if _, ok := s.Awaiting(); ok {
		t.Fatal("awaiting a report in the boot whose reboot failed")
	}
	if err := s.Report(op, "ok"); !errors.Is(err, ErrNoReport) {
		t.Fatalf("a report in the boot whose reboot failed: %v", err)
	}
	s.Stop()
	sr := r.open() // a helper restart in that same boot: no arm, still nothing owed (review finding 3)
	if _, ok := sr.Awaiting(); ok {
		t.Fatal("awaiting after a helper restart in the boot whose reboot failed")
	}
	if err := sr.Report(op, "ok"); !errors.Is(err, ErrNoReport) {
		t.Fatalf("a report after a helper restart in the boot whose reboot failed: %v", err)
	}
	sr.Stop()
	r.boot = bootB // the owner cut the power
	s2 := r.open()
	defer s2.Stop()
	lo, ok := s2.Awaiting()
	if !ok || string(lo.Op) != string(op) {
		t.Fatalf("the boot after failed(reboot) does not owe the report: %v %+v", ok, lo)
	}
	if err := s2.Report(lo.Op, "ok"); err != nil {
		t.Fatal(err)
	}
	if d := r.disk(); d.LastOp == nil || d.LastOp.Result != "ok" {
		t.Fatalf("on disk: %+v", d.LastOp)
	}
	if _, ok := s2.Awaiting(); ok {
		t.Fatal("still awaiting after the report")
	}
}

// The reset's reboot (no op) is not a dead-man anybody can move.
func TestResetRebootCannotBeMoved(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	k := &clock{}
	env := r.env()
	env.After = k.After
	env.RebootDelay = tReboot
	s, err := Open(env)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	if _, err := s.Reset(); err != nil {
		t.Fatal(err)
	}
	tm := k.wait(t, 0, tReboot)
	if s.Extend(nil, tJudge) || s.Extend([]byte{}, tJudge) || s.RebootNow(nil) {
		t.Fatal("the reset's reboot was moved")
	}
	tm <- time.Now()
	rebooted(t, r, 1)
}

// A helper that restarted in the middle (Open found the change still waiting): the reboot it schedules is C6's, and
// no applier may extend it (§5.2: "仍排重開", no inference that the work was done).
func TestRespawnedRebootCannotBeExtended(t *testing.T) {
	r, s, k, op := armed(t)
	k.wait(t, 0, tWin)
	s.Stop() // the helper dies
	k2 := &clock{}
	env := r.env()
	env.After = k2.After
	env.RebootDelay = tReboot
	s2, err := Open(env)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Stop()
	tm := k2.wait(t, 0, tReboot)
	if s2.Extend(op, tJudge) {
		t.Fatal("the reboot of a respawned helper was extended")
	}
	if err := s2.Report(op, "ok"); !errors.Is(err, ErrFired) {
		t.Fatalf("Report in a respawned helper: %v", err)
	}
	tm <- time.Now()
	rebooted(t, r, 1)
}

// The timer runs out at the same moment the applier moves or disarms it (white box: the scheduler is held at the
// point where it has taken the tick and not yet decided). Whoever got the Store's arm first wins: a tick that lost
// orders no reboot.
func TestTickLosesToAMoveOrADisarm(t *testing.T) {
	for name, win := range map[string]func(a *arm){
		"moved":    func(a *arm) { a.extended = true; a.restart(tJudge) },
		"disarmed": func(a *arm) { a.disarmed = true; close(a.cancel) },
	} {
		t.Run(name, func(t *testing.T) {
			r, s, k, _ := armed(t)
			defer s.Stop()
			tm := k.wait(t, 0, tWin)
			s.armMu.Lock()
			a := s.arm
			tm <- time.Now()
			waitFor(t, func() bool { return len(tm) == 0 }) // the scheduler took the tick and waits for the arm
			time.Sleep(20 * time.Millisecond)
			win(a)
			s.armMu.Unlock()
			noReboot(t, r)
			if name == "moved" {
				k.wait(t, 1, tJudge) <- time.Now()
				rebooted(t, r, 1)
			}
		})
	}
}
