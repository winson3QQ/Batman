package rwrite

// #463 (docs/design/463-address-plan-design-v3.md §3, §5.6; trace 463-trace.md §3): the two writes that touch one
// field of auth.cont each, judged under the store's lock, so the carried commit (hostname) and the back-fill / re-pick
// (address) never undo each other. Negative control: on main 970a2e91 neither method exists; Carry writes the whole
// Cont the caller read earlier.

import (
	"testing"

	"batman-prov/rstore"
)

func TestCarryNameKeepsRsAddress(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	s := mustOpen(t, r)
	mine := &rstore.Addr{IPAddr: "10.41.72.239", DHCPStart: 32848}
	if _, err := s.SetAddr(mine, nil, nil); err != nil {
		t.Fatal(err)
	}
	if w, err := s.CarryName("team_b", nil); err != nil || !w {
		t.Fatalf("carry name: %v %v", w, err)
	}
	a, _ := s.Effective()
	if a.Cont == nil || a.Cont.Hostname != "team_b" || a.Cont.Addr == nil || *a.Cont.Addr != *mine {
		t.Fatalf("cont %+v", a.Cont)
	}
	// the same name again: nothing written
	if w, err := s.CarryName("team_b", nil); err != nil || w {
		t.Fatalf("an equal name wrote: %v %v", w, err)
	}
}

func TestSetAddrKeepsNameAndAsksFirst(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	s := mustOpen(t, r)
	if _, err := s.CarryName("team_a", nil); err != nil {
		t.Fatal(err)
	}
	a1 := &rstore.Addr{IPAddr: "10.41.72.239", DHCPStart: 32848}
	if w, err := s.SetAddr(a1, func(old *rstore.Addr) bool { return old == nil }, nil); err != nil || !w {
		t.Fatalf("set: %v %v", w, err)
	}
	got, _ := s.Effective()
	if got.Cont.Hostname != "team_a" || *got.Cont.Addr != *a1 {
		t.Fatalf("cont %+v", got.Cont)
	}
	// replace says no (an address is there now): nothing written
	g := s.HeadGen()
	a2 := &rstore.Addr{IPAddr: "10.41.5.5", DHCPStart: 32768}
	if w, err := s.SetAddr(a2, func(old *rstore.Addr) bool { return old == nil }, nil); err != nil || w || s.HeadGen() != g {
		t.Fatalf("replace=false still wrote: %v %v", w, err)
	}
	// hold() true: busy, nothing written
	if _, err := s.SetAddr(a2, nil, func() bool { return true }); err != ErrBusy {
		t.Fatalf("hold: %v, want ErrBusy", err)
	}
}
