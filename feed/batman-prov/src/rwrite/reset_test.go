package rwrite

// #255 ⑦ owner factory reset (docs/design/255-owner-reset.md §3.2 rows 1, 6, 7, §3.3; trace 255-owner-reset-trace.md
// R2, R7, R8, R9, R10, R13, R15, R16): the store's Reset — the refusals of Apply, the commit, the reboot schedule,
// and that nothing writes R in the background once HEAD is factory.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"batman-prov/rstore"
)

type logs struct {
	mu sync.Mutex
	l  []string
}

func (l *logs) f(format string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.l = append(l.l, fmt.Sprintf(format, a...))
}

func (l *logs) has(sub string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range l.l {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func (r *rig) headLine() string {
	r.t.Helper()
	b, err := rstore.HeadBase(r.root)
	if err != nil {
		r.t.Fatal(err)
	}
	return b
}

func (r *rig) exists(name string) bool {
	_, err := os.Lstat(filepath.Join(r.root, "v2", name))
	return err == nil
}

// R9, R10, R16: the commit, the reply, the reboot after the delay, the unpersisted closes dropped.
func TestResetCommitsAndReboots(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner, keyTwo)
	env := r.env()
	env.RebootDelay = 5 * time.Second
	s, err := Open(env)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	r.ro = true // a close held unpersisted (it belongs to the owner that is about to be forgotten)
	if _, err := s.Close(Close{Kind: "ssh", Arg: []byte(keyTwo)}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	r.ro = false
	if s.FactoryHead() {
		t.Fatal("FactoryHead on a claimed store")
	}
	rep, err := s.Reset()
	if err != nil || !rep.Reboot || rep.RebootIn != 5*time.Second {
		t.Fatalf("Reset: %+v %v", rep, err)
	}
	if r.headLine() != "factory 1" || !r.exists("reset-progress") {
		t.Fatalf("after Reset: HEAD %q reset-progress %v", r.headLine(), r.exists("reset-progress"))
	}
	if a, c := s.Effective(); a != nil || c != nil {
		t.Fatal("the store still holds a generation after the reset")
	}
	if a, err := s.Snapshot(); a != nil || err != nil {
		t.Fatalf("Snapshot after the reset: %v %v", a, err)
	}
	if !s.FactoryHead() {
		t.Fatal("FactoryHead is false after the reset")
	}
	if _, err := os.Stat(filepath.Join(r.run, "unpersisted.cbor")); err == nil {
		t.Fatal("unpersisted.cbor left after the reset")
	}
	if s.Pending() {
		t.Fatal("closes still held after the reset")
	}
	time.Sleep(50 * time.Millisecond)
	if n := r.reboots.Load(); n != 0 {
		t.Fatalf("rebooted before the delay: %d", n)
	}
	r.ticks <- time.Now()
	waitFor(t, func() bool { return r.reboots.Load() == 1 })
	// a respawned helper reads the same thing from disk
	s2 := r.open()
	defer s2.Stop()
	if !s2.FactoryHead() {
		t.Fatal("a respawned helper does not see the factory HEAD")
	}
	if a, _ := s2.Effective(); a != nil {
		t.Fatal("a respawned helper holds a generation")
	}
}

// R2, R7, R8: the refusals; nothing is written by a refused reset.
func TestResetRefusals(t *testing.T) {
	cases := []struct {
		name string
		set  func(r *rig, s *Store)
		want error
	}{
		{"an OTA trial slot", func(r *rig, s *Store) { r.trial = true }, ErrBusy},
		{"an update armed", func(r *rig, s *Store) { r.armed = true }, ErrBusy},
		{"a change waiting for its reboot", func(r *rig, s *Store) {
			if _, err := s.Apply(ch("settings", true, addKey(keyTwo))); err != nil {
				r.t.Fatal(err)
			}
		}, ErrBusy},
		{"p5 cannot be written", func(r *rig, s *Store) { r.ro = true }, ErrStorage},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			r.seed(keyOwner)
			s := r.open()
			defer s.Stop()
			tc.set(r, s)
			before := r.headLine()
			if _, err := s.Reset(); !errors.Is(err, tc.want) {
				t.Fatalf("Reset: %v (want %v)", err, tc.want)
			}
			if r.headLine() != before || r.exists("reset-progress") || r.exists("reset-progress.tmp") {
				t.Fatalf("a refused reset wrote: HEAD %q -> %q, reset-progress %v", before, r.headLine(), r.exists("reset-progress"))
			}
			if a, _ := s.Effective(); a == nil {
				t.Fatal("a refused reset emptied the store")
			}
			if s.FactoryHead() {
				t.Fatal("FactoryHead after a refused reset")
			}
		})
	}
	// an unclaimed node has nothing to reset
	r := newRig(t)
	s := r.open()
	defer s.Stop()
	if _, err := s.Reset(); err == nil {
		t.Fatal("a factory store was reset")
	}
	if r.exists("reset-progress") || r.reboots.Load() != 0 {
		t.Fatal("a refused reset on a factory store wrote or rebooted")
	}
}

// R15: both reboots fail -> the store gives up, says so in the log once, and never tries again; HEAD stays factory.
// The same when the reboot "succeeds" but the node is still up 60 s later (I10).
func TestResetRebootFailsTwice(t *testing.T) {
	for name, rc := range map[string][]error{
		"error twice":      {errors.New("rc 1"), errors.New("rc 1")},
		"no reboot in 60s": nil,
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.seed(keyOwner)
			r.rebootRC = rc
			lg := &logs{}
			env := r.env()
			env.Logf = lg.f
			s, err := Open(env)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Stop()
			if _, err := s.Reset(); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 3; i++ {
				r.ticks <- time.Now()
			}
			waitFor(t, func() bool { return lg.has("factory reset failed twice") })
			want := int32(2)
			if rc == nil {
				want = 1
			}
			time.Sleep(50 * time.Millisecond)
			if n := r.reboots.Load(); n != want {
				t.Fatalf("reboots %d (want %d: no third try)", n, want)
			}
			if r.headLine() != "factory 1" || !r.exists("reset-progress") {
				t.Fatalf("HEAD %q reset-progress %v after the failed reboot", r.headLine(), r.exists("reset-progress"))
			}
		})
	}
}

// R13: with a factory HEAD nothing writes R in the background — closes, the unpersisted flush, the maintenance audit
// (enter, exit and the 24 h expiry all go through Audit), the carried commit, the boot report. These are every
// writer of the store besides Apply and Reset. HEAD stays "factory N", reset-progress stays, p5 is not even mounted read-write.
func TestNothingWritesAfterReset(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	s := r.open()
	defer s.Stop()
	if _, err := s.Reset(); err != nil {
		t.Fatal(err)
	}
	rw := r.rw.Load()
	if persisted, err := s.Close(Close{Kind: "ssh", Arg: []byte(keyOwner)}, func() error { return nil }); err != nil || !persisted {
		t.Fatalf("Close: %v %v", persisted, err)
	}
	if ok, err := s.Flush(); err != nil || !ok {
		t.Fatalf("Flush: %v %v", ok, err)
	}
	if err := s.Audit(&rstore.LastMaint{}); err == nil {
		t.Fatal("Audit wrote on a factory HEAD")
	}
	if w, err := s.Carry(&rstore.Cont{}, nil); w || err != nil {
		t.Fatalf("Carry: %v %v", w, err)
	}
	if _, _, err := s.Facts(); err == nil {
		t.Fatal("Facts answered on a factory HEAD")
	}
	if err := s.Report([]byte("op"), "ok"); !errors.Is(err, ErrNoReport) {
		t.Fatalf("Report on a factory HEAD: %v", err)
	}
	if lo, ok := s.Awaiting(); ok {
		t.Fatalf("a boot report is awaited on a factory HEAD: %+v", lo)
	}
	if _, ok := s.Dup("settings", []byte{1}); ok {
		t.Fatal("Dup on a factory HEAD")
	}
	if _, err := s.Reset(); err == nil {
		t.Fatal("a second reset on the factory HEAD")
	}
	if got := r.rw.Load(); got != rw {
		t.Fatalf("p5 was mounted read-write %d more time(s) after the reset", got-rw)
	}
	if r.headLine() != "factory 1" || !r.exists("reset-progress") {
		t.Fatalf("HEAD %q reset-progress %v", r.headLine(), r.exists("reset-progress"))
	}
	if _, err := os.Stat(filepath.Join(r.run, "unpersisted.cbor")); err == nil {
		t.Fatal("unpersisted.cbor written after the reset")
	}
}

// A reset cut after its commit point counts as done (I4): the reply goes out and the reboot is scheduled.
func TestResetStaleHeadRereads(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	s := r.open()
	defer s.Stop()
	// HEAD moves under the store (never in production: one writer; the store must not decide from its copy)
	a, c := claimed()
	b, _ := rstore.HeadBase(r.root)
	if _, err := rstore.Commit(r.root, b, a, c); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reset(); !errors.Is(err, rstore.ErrStale) {
		t.Fatalf("Reset on a moved HEAD: %v", err)
	}
	if r.exists("reset-progress") {
		t.Fatal("reset-progress written on a stale reset")
	}
	if _, err := s.Reset(); err != nil { // reread: the next try works on what is on disk
		t.Fatalf("Reset after the reread: %v", err)
	}
	if r.headLine() != "factory 2" {
		t.Fatalf("HEAD %q", r.headLine())
	}
}
