package rwrite

// SL-3 §5 step 3 (the S89 report) — the store's half: a change committed in an earlier boot with last_op pending is
// awaiting its report (not during an OTA trial, I-4; not in the boot that committed it, N50), the report is committed
// under the lock, a read-only p5 leaves it pending (storage-ro is the caller's RUNDIR record), and a boot with
// nothing to report never asks for p5 read-write (N14). Trace: N46 / N14 offline halves. Written before the code.

import (
	"errors"
	"testing"
)

func TestReportAfterReboot(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	s := r.open()
	rep, err := s.Apply(ch("claim", true, addKey(keyTwo)))
	if err != nil || !rep.Reboot {
		t.Fatal(rep, err)
	}
	if _, ok := s.Awaiting(); ok {
		t.Fatal("awaiting a report in the boot that committed the change")
	}
	s.Stop()
	r.boot = bootB // the reboot
	s2 := r.open()
	defer s2.Stop()
	if n := r.reboots.Load(); n != 1 {
		t.Fatalf("reboots %d: the next boot rebooted again", n)
	}
	lo, ok := s2.Awaiting()
	if !ok || lo.Gen != rep.Gen || lo.Kind != "claim" || s2.HeadGen() != rep.Gen {
		t.Fatalf("awaiting %v %+v, head gen %d, committed %d", ok, lo, s2.HeadGen(), rep.Gen)
	}
	r.trial = true
	if _, ok := s2.Awaiting(); ok {
		t.Fatal("awaiting a report during an OTA trial (I-4)")
	}
	r.trial = false
	if err := s2.Report(lo.Op, "failed(converge)"); err != nil {
		t.Fatal(err)
	}
	if d := r.disk(); d.LastOp == nil || d.LastOp.Result != "failed(converge)" || !has(d, keyTwo) {
		t.Fatalf("on disk: %+v", d.LastOp)
	}
	if _, ok := s2.Awaiting(); ok {
		t.Fatal("still awaiting after the report")
	}
	if err := s2.Report(lo.Op, "ok"); !errors.Is(err, ErrNoReport) {
		t.Fatalf("a second report: %v", err)
	}
}

func TestReportReadOnlyP5StaysPending(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	s := r.open()
	if _, err := s.Apply(ch("claim", true, addKey(keyTwo))); err != nil {
		t.Fatal(err)
	}
	s.Stop()
	r.boot = bootB
	s2 := r.open()
	defer s2.Stop()
	lo, _ := s2.Awaiting()
	r.ro = true
	if err := s2.Report(lo.Op, "ok"); !errors.Is(err, ErrStorage) {
		t.Fatalf("read-only p5: %v", err)
	}
	if d := r.disk(); d.LastOp.Result != "pending" {
		t.Fatalf("on disk: %q", d.LastOp.Result)
	}
}

// N14: an ordinary boot (no last_op pending) never asks for p5 read-write.
func TestNoReportNoWrite(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	r.boot = bootB
	s := r.open()
	defer s.Stop()
	if _, ok := s.Awaiting(); ok {
		t.Fatal("awaiting with no last_op")
	}
	if n := r.rw.Load(); n != 0 {
		t.Fatalf("%d read-write mounts on a boot with nothing to report", n)
	}
	if s.HeadGen() != 1 {
		t.Fatalf("head gen %d", s.HeadGen())
	}
	// a factory HEAD: generation 0, nothing awaited
	f := newRig(t)
	fs := f.open()
	defer fs.Stop()
	if _, ok := fs.Awaiting(); ok || fs.HeadGen() != 0 {
		t.Fatalf("factory: %v %d", ok, fs.HeadGen())
	}
}
