package rwrite

// SL-3 S4 (docs/design/255-sl3-write-side.md §3 C9, §4): the write core's part of the remaining verbs.
//   - C9 (trace N62): a change that reboots, sent again while its first copy waits for the reboot (same kind, same op),
//     is answered from that copy: no second commit, no second reboot. Another change is still EBusy (C7). Once the
//     result is settled (a later boot) the same request is a retry: committed again. A change that does not reboot is
//     never deduplicated.
//   - a close's Final step (the owner.remove advertising key rotation) runs only on a generation that is committed
//     now: it is not a close (a removed owner must not get the key, so it is no secret kept in unpersisted.cbor, I9),
//     so on a read-only p5 it is skipped and a later commit does not bring it back.
// Written before the code.

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"batman-prov/rstore"
)

func TestC9DedupePendingChange(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	s := r.open()
	opX := bytes.Repeat([]byte{1}, 32)
	first, err := s.Apply(Change{Kind: "join", Op: opX, Reboot: true, Mutate: addKey(keyTwo)})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return r.reboots.Load() == 1 })
	head, _ := rstore.HeadBase(r.root)
	again, err := s.Apply(Change{Kind: "join", Op: opX, Reboot: true, Mutate: addKey("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIX x")})
	if err != nil || !again.Dup || again.Gen != first.Gen || !again.Reboot {
		t.Fatalf("resend while pending: %+v %v (want Dup, gen %d)", again, err, first.Gen)
	}
	if h2, _ := rstore.HeadBase(r.root); h2 != head {
		t.Fatalf("a resend committed: %q -> %q", head, h2)
	}
	if r.reboots.Load() != 1 {
		t.Fatalf("a resend scheduled another reboot: %d", r.reboots.Load())
	}
	// another change (other op, or the same op of another kind) is still busy
	if _, err := s.Apply(Change{Kind: "join", Op: bytes.Repeat([]byte{2}, 32), Reboot: true, Mutate: addKey("y")}); !errors.Is(err, ErrBusy) {
		t.Fatalf("another change while pending: %v", err)
	}
	if _, err := s.Apply(Change{Kind: "settings", Op: opX, Reboot: true, Mutate: addKey("y")}); !errors.Is(err, ErrBusy) {
		t.Fatalf("the same op of another kind while pending: %v", err)
	}
	s.Stop()
	// a later boot: the result is the report's; the same request is a retry
	r.boot = bootB
	s = r.open()
	rep, err := s.Apply(Change{Kind: "join", Op: opX, Reboot: true, Mutate: addKey("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIZ z")})
	if err != nil || rep.Dup || rep.Gen <= first.Gen {
		t.Fatalf("retry after the reboot: %+v %v", rep, err)
	}
	s.Stop()
}

func TestC9NoDedupeWithoutReboot(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	s := r.open()
	op := bytes.Repeat([]byte{3}, 32)
	a, err := s.Apply(Change{Kind: "owner", Op: op, Mutate: addKey(keyTwo)})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Apply(Change{Kind: "owner", Op: op, Mutate: addKey("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIX x")})
	if err != nil || b.Dup || b.Gen != a.Gen+1 {
		t.Fatalf("second commit: %+v %v", b, err)
	}
	// a change that does not reboot, with the op of the change waiting for its reboot: busy, never answered from it
	if _, err := s.Apply(Change{Kind: "owner", Op: op, Reboot: true, Mutate: addKey("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIY y")}); err != nil {
		t.Fatal(err)
	}
	if rep, err := s.Apply(Change{Kind: "owner", Op: op, Mutate: addKey("z")}); !errors.Is(err, ErrBusy) || rep.Dup {
		t.Fatalf("a no-reboot change while pending: %+v %v", rep, err)
	}
	s.Stop()
}

func TestCloseFinalOnlyWhenCommitted(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner, keyTwo)
	s := r.open()
	final := func(a *rstore.Auth) { a.EMCON = true }
	persisted, err := s.Close(Close{Kind: "ssh", Arg: []byte(keyTwo), Final: final}, func() error { return nil })
	if err != nil || !persisted || !r.disk().EMCON {
		t.Fatalf("persisted %v err %v EMCON %v", persisted, err, r.disk().EMCON)
	}
	// read-only p5: the close holds (unpersisted), its Final step does not run and never reaches R later
	r2 := newRig(t)
	r2.seed(keyOwner, keyTwo)
	s2 := r2.open()
	r2.ro = true
	if p, err := s2.Close(Close{Kind: "ssh", Arg: []byte(keyTwo), Final: final}, func() error { return nil }); err != nil || p {
		t.Fatalf("read-only close: %v %v", p, err)
	}
	if b, _ := os.ReadFile(filepath.Join(r2.run, "unpersisted.cbor")); len(b) > 0 && bytes.Contains(b, []byte("emcon")) {
		t.Fatal("the Final step went into unpersisted.cbor")
	}
	r2.ro = false
	if _, err := s2.Apply(Change{Kind: "owner", Mutate: addKey("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIX x")}); err != nil {
		t.Fatal(err)
	}
	if d := r2.disk(); has(d, keyTwo) || d.EMCON {
		t.Fatalf("after the later commit: keys %v EMCON %v", d.SSHKeys, d.EMCON)
	}
}
