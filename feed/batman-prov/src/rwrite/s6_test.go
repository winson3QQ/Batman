package rwrite

// SL-3 S6 (docs/design/255-sl3-write-side.md §10, §12.1): the maintenance-mode audit (auth.last_maint) is its own
// commit — not an open: it changes nothing S11 applies, so an armed OTA does not refuse it (update.apply commits
// {exit, ota-reboot} after the arm) and neither does a change waiting for its reboot; an OTA trial does (I-4), and p5
// read-only is ErrStorage. Closes held unpersisted go into the same generation (C2). Facts is the root channel's read
// of R (ota-gate: last_op pending, emcon), under the store's lock. Written before the code.

import (
	"bytes"
	"errors"
	"testing"

	"batman-prov/rstore"
)

func lm(ev, how string) *rstore.LastMaint {
	return &rstore.LastMaint{Event: ev, How: how, SignerHash: bytes.Repeat([]byte{9}, 32)}
}

func TestAuditCommitsOnlyLastMaint(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner, keyTwo)
	r.armed = true
	s := r.open()
	defer s.Stop()
	before := r.disk()
	if _, err := s.Apply(ch("ssh", false, addKey("x"))); !errors.Is(err, ErrBusy) {
		t.Fatalf("open with OTA armed: %v", err)
	}
	if err := s.Audit(lm("exit", "ota-reboot")); err != nil {
		t.Fatalf("audit with OTA armed: %v", err)
	}
	a := r.disk()
	if a.LastMaint == nil || a.LastMaint.Event != "exit" || a.LastMaint.How != "ota-reboot" {
		t.Fatalf("last_maint %+v", a.LastMaint)
	}
	a.LastMaint = nil
	b1, _ := a.Encode()
	b0, _ := before.Encode()
	if !bytes.Equal(b0, b1) {
		t.Fatal("the audit changed more than last_maint")
	}
	if r.reboots.Load() != 0 {
		t.Fatal("the audit rebooted")
	}
}

func TestAuditWhileAChangeWaitsKeepsItsLastOp(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	s := r.open()
	defer s.Stop()
	if _, err := s.Apply(ch("join", true, addKey(keyTwo))); err != nil {
		t.Fatal(err)
	}
	if err := s.Audit(lm("exit", "request")); err != nil {
		t.Fatalf("audit while a change waits: %v", err)
	}
	a := r.disk()
	if a.LastOp == nil || a.LastOp.Result != "pending" || a.LastOp.Kind != "join" || a.LastMaint == nil {
		t.Fatalf("last_op %+v last_maint %+v", a.LastOp, a.LastMaint)
	}
}

func TestAuditRefusals(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	r.trial = true
	s := r.open()
	if err := s.Audit(lm("enter", "request")); !errors.Is(err, ErrBusy) {
		t.Fatalf("audit in an OTA trial: %v", err)
	}
	s.Stop()
	r.trial, r.ro = false, true
	s = r.open()
	defer s.Stop()
	if err := s.Audit(lm("enter", "request")); !errors.Is(err, ErrStorage) {
		t.Fatalf("audit with p5 read-only: %v", err)
	}
	if r.disk().LastMaint != nil {
		t.Fatal("written anyway")
	}
	r2 := newRig(t)
	s2 := r2.open() // factory HEAD: nothing to audit
	defer s2.Stop()
	if err := s2.Audit(lm("enter", "request")); err == nil {
		t.Fatal("an audit on a factory R")
	}
}

func TestAuditCommitsTheHeldCloses(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner, keyTwo)
	r.ro = true
	s := r.open()
	defer s.Stop()
	if p, err := s.Close(Close{Kind: "ssh", Arg: []byte(keyTwo)}, func() error { return nil }); err != nil || p {
		t.Fatalf("close: persisted %v %v", p, err)
	}
	r.ro = false
	if err := s.Audit(lm("enter", "request")); err != nil {
		t.Fatal(err)
	}
	if has(r.disk(), keyTwo) || s.Pending() {
		t.Fatal("the held close was not committed with the audit")
	}
}

func TestFacts(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	s := r.open()
	defer s.Stop()
	if p, e, err := s.Facts(); err != nil || p || e {
		t.Fatalf("fresh: pending %v emcon %v %v", p, e, err)
	}
	if _, err := s.Apply(ch("join", true, addKey(keyTwo))); err != nil {
		t.Fatal(err)
	}
	if p, _, err := s.Facts(); err != nil || !p {
		t.Fatalf("after an open that reboots: pending %v %v", p, err)
	}
	r2 := newRig(t)
	s2 := r2.open()
	defer s2.Stop()
	if _, _, err := s2.Facts(); err == nil {
		t.Fatal("facts of a factory R")
	}
}
