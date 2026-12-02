package rwrite

// SL-3 §6 point 2: network.switch reboots after switch_delay_s (a node constant, 20 s), not the store's default
// delay; the reply's reboot_in_s says the same. Written before the code.

import (
	"sync"
	"testing"
	"time"
)

func TestChangeDelayOverridesTheDefault(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	env := r.env()
	env.RebootDelay = 5 * time.Second
	var mu sync.Mutex
	var asked []time.Duration
	env.After = func(d time.Duration) <-chan time.Time {
		mu.Lock()
		asked = append(asked, d)
		mu.Unlock()
		return r.ticks
	}
	s, err := Open(env)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	c := ch("switch", true, addKey(keyTwo))
	c.Delay = 20 * time.Second
	rep, err := s.Apply(c)
	if err != nil || rep.RebootIn != 20*time.Second {
		t.Fatal(rep, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := len(asked)
		mu.Unlock()
		if n > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) == 0 || asked[0] != 20*time.Second {
		t.Fatalf("the reboot waited %v, want 20s first", asked)
	}
}
