package rwrite

// S8 (docs/design/255-s8-carried.md §4-4; trace §10, N77 the store's half): the carried commit changes auth.cont
// only, writes nothing when R already holds the value, and is refused or a no-op under every rule of §4-1 that the
// store can see — judged under its lock. Negative control: main 17bf538 has no Carry (nothing writes auth.cont).

import (
	"bytes"
	"errors"
	"testing"

	"batman-prov/rstore"
)

func mustOpen(t *testing.T, r *rig) *Store {
	t.Helper()
	s := r.open()
	t.Cleanup(s.Stop)
	return s
}

func contA() *rstore.Cont {
	return &rstore.Cont{Hostname: "team_a", Addr: &rstore.Addr{IPAddr: "10.41.134.15", DHCPStart: 116}}
}

func TestS8CarryChangesOnlyCont(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	s := mustOpen(t, r)
	before, _ := s.Effective()
	g0 := s.HeadGen()
	w, err := s.Carry(contA(), nil)
	if err != nil || !w {
		t.Fatalf("carry: %v %v", w, err)
	}
	if s.HeadGen() != g0+1 {
		t.Fatalf("generation %d, want %d", s.HeadGen(), g0+1)
	}
	after, _ := s.Effective()
	if !after.Cont.Equal(contA()) {
		t.Fatalf("cont %+v", after.Cont)
	}
	after.Cont = nil
	ab, _ := after.Encode()
	bb, _ := before.Encode()
	if !bytes.Equal(ab, bb) {
		t.Fatal("the carried commit changed something besides auth.cont")
	}
	if r.reboots.Load() != 0 {
		t.Fatal("the carried commit scheduled a reboot")
	}
	// the same value again: no p5 mount, no generation
	rw := r.rw.Load()
	if w, err := s.Carry(contA(), nil); err != nil || w || r.rw.Load() != rw || s.HeadGen() != g0+1 {
		t.Fatalf("an equal value wrote: %v %v", w, err)
	}
	// a group that is not carried any more is removed from R; nothing carried -> null
	if w, err := s.Carry(&rstore.Cont{Hostname: "team_a"}, nil); err != nil || !w {
		t.Fatal(err)
	}
	if a, _ := s.Effective(); a.Cont == nil || a.Cont.Addr != nil || a.Cont.Hostname != "team_a" {
		t.Fatalf("address group not removed: %+v", a.Cont)
	}
	if w, err := s.Carry(nil, nil); err != nil || !w {
		t.Fatal(err)
	}
	if a, _ := s.Effective(); a.Cont != nil {
		t.Fatalf("cont not cleared: %+v", a.Cont)
	}
	// the caller's Cont is not kept by reference
	c := contA()
	s.Carry(c, nil)
	c.Addr.IPAddr = "10.41.1.1"
	if a, _ := s.Effective(); a.Cont.Addr.IPAddr != "10.41.134.15" {
		t.Fatal("the store kept the caller's pointer")
	}
}

func TestS8CarryRefusals(t *testing.T) {
	// OTA trial, OTA armed: busy, nothing mounted
	for name, set := range map[string]func(r *rig){"trial": func(r *rig) { r.trial = true }, "armed": func(r *rig) { r.armed = true }} {
		r := newRig(t)
		r.seed(keyOwner)
		s := mustOpen(t, r)
		set(r)
		if w, err := s.Carry(contA(), nil); !errors.Is(err, ErrBusy) || w || r.rw.Load() != 0 {
			t.Errorf("%s: %v %v (rw mounts %d)", name, w, err, r.rw.Load())
		}
	}
	// a factory HEAD (never claimed, or a reset committed): nothing to do, no error, no mount
	r := newRig(t)
	s := mustOpen(t, r)
	if w, err := s.Carry(contA(), nil); err != nil || w || r.rw.Load() != 0 {
		t.Fatalf("factory HEAD: %v %v", w, err)
	}
	// a change waiting for its report (last_op pending, this boot or an earlier one)
	r = newRig(t)
	r.seed(keyOwner)
	s = mustOpen(t, r)
	if _, err := s.Apply(ch("ssh", true, addKey(keyTwo))); err != nil {
		t.Fatal(err)
	}
	g := s.HeadGen()
	if w, err := s.Carry(contA(), nil); !errors.Is(err, ErrBusy) || w || s.HeadGen() != g {
		t.Fatalf("pending last_op, this boot: %v %v", w, err)
	}
	r.boot = bootB // the next boot, before the report
	s2 := mustOpen(t, r)
	if w, err := s2.Carry(contA(), nil); !errors.Is(err, ErrBusy) || w || s2.HeadGen() != g {
		t.Fatalf("pending last_op, an earlier boot: %v %v", w, err)
	}
	// closes held unpersisted (read-only p5)
	r = newRig(t)
	r.seed(keyOwner, keyTwo)
	s = mustOpen(t, r)
	r.ro = true
	if _, err := s.Close(Close{Kind: "ssh", Arg: []byte(keyTwo)}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	r.ro = false
	g = s.HeadGen()
	if w, err := s.Carry(contA(), nil); !errors.Is(err, ErrBusy) || w || s.HeadGen() != g {
		t.Fatalf("unpersisted closes: %v %v", w, err)
	}
	// p5 cannot be written: a storage error, R unchanged
	r = newRig(t)
	r.seed(keyOwner)
	s = mustOpen(t, r)
	r.ro = true
	if w, err := s.Carry(contA(), nil); !errors.Is(err, ErrStorage) || w {
		t.Fatalf("read-only p5: %v %v", w, err)
	}
	if a, _ := s.Effective(); a.Cont != nil {
		t.Fatal("cont changed without a commit")
	}
}

// The conditions are judged under the lock: an OTA armed between the caller's own checks and the commit refuses it
// (review r2 A m5 / B m6-1). The rig's Lock is the hook: it arms the OTA as Carry takes the lock.
func TestS8CarryJudgesUnderTheLock(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	e := r.env()
	inner := e.Lock
	arm := false
	e.Lock = func() (func(), error) {
		if arm {
			r.armed = true
		}
		return inner()
	}
	s, err := Open(e)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	g := s.HeadGen()
	arm = true
	if w, err := s.Carry(contA(), nil); !errors.Is(err, ErrBusy) || w || s.HeadGen() != g {
		t.Fatalf("an OTA armed while taking the lock was not seen: %v %v", w, err)
	}
}

// The caller's hold (maintenance mode) is asked under the lock: entered after the caller's own check, it still stops
// the commit (S8 code review L3).
func TestS8CarryHold(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	s := mustOpen(t, r)
	g := s.HeadGen()
	if w, err := s.Carry(contA(), func() bool { return true }); !errors.Is(err, ErrBusy) || w || s.HeadGen() != g || r.rw.Load() != 0 {
		t.Fatalf("held: %v %v", w, err)
	}
	if w, err := s.Carry(contA(), func() bool { return false }); err != nil || !w {
		t.Fatalf("not held: %v %v", w, err)
	}
}
