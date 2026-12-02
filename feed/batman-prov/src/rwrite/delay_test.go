package rwrite

// §5 step 1: the reply of a change that reboots carries reboot_in_s, and the reboot waits that long, so the reply (the
// claim's password among it) leaves the node before it goes down. Written before the code.

import (
	"testing"
	"time"
)

func TestRebootWaitsForTheReply(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	env := r.env()
	env.RebootDelay = 5 * time.Second
	s, err := Open(env)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	rep, err := s.Apply(ch("claim", true, addKey(keyTwo)))
	if err != nil || rep.RebootIn != 5*time.Second {
		t.Fatal(rep, err)
	}
	time.Sleep(50 * time.Millisecond)
	if n := r.reboots.Load(); n != 0 {
		t.Fatalf("rebooted before the delay: %d", n)
	}
	r.ticks <- time.Now() // the delay ends
	deadline := time.Now().Add(2 * time.Second)
	for r.reboots.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := r.reboots.Load(); n != 1 {
		t.Fatalf("reboots %d after the delay", n)
	}
}
