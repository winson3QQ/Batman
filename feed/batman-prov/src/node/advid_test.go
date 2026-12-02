package node

import (
	"bytes"
	"testing"
	"time"

	"batman-prov/cbor"
	"batman-prov/proto"
)

// #329 rotating identifier (docs/design/329-rotating-id-plan.md §9, G1 / G4): the helper's read-only verb adv.id.

func advID(t *testing.T, r *rig) []byte {
	t.Helper()
	c, res := r.call("adv.id", cbor.M())
	v, _ := res.Get(1)
	id, ok := v.([]byte)
	if c != OK || !ok || len(id) != 6 || len(res) != 1 {
		t.Fatalf("adv.id: code %d, answer %v", c, res)
	}
	return id
}

func tagOK(r *rig, key, id []byte) bool {
	return bytes.Equal(proto.AdvIDTag(proto.AdvOwner(key, r.ks.DeviceID()), id[:3]), id[3:])
}

// the existing read-only quota covers adv.id like every read-only verb (helper-wide burst 40): over it -> ERate
func TestAdvIDQuota(t *testing.T) {
	r := claimedRig(t)
	now := r.n.now()
	r.n.clock = func() time.Time { return now }
	rate := 0
	for i := 0; i < 60; i++ {
		if c, res := r.call("adv.id", cbor.M()); c == ERate && len(res) == 0 {
			rate++
		} else if c != OK {
			t.Fatalf("call %d: code %d", i, c)
		}
	}
	if rate == 0 || rate == 60 {
		t.Fatalf("%d of 60 calls in one instant were refused with ERate", rate)
	}
}

// G1: read-only — answered while a state change holds n.mu (net.apply can for minutes)
func TestAdvIDWhileMutexHeld(t *testing.T) {
	r := claimedRig(t)
	r.n.mu.Lock()
	defer r.n.mu.Unlock()
	done := make(chan int, 1)
	go func() { c, _ := r.call("adv.id", cbor.M()); done <- c }()
	select {
	case c := <-done:
		if c != OK {
			t.Fatalf("code %d", c)
		}
	case <-time.After(time.Second):
		t.Fatal("adv.id waited for the mutex")
	}
}
