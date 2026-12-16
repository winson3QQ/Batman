package node

// #255 batch 1 (47ee 2026-12-14; review of dd0ca151, finding 1): what status key 10 and the root channel's Facts say
// about a last_op failed(reboot). In the boot that wrote it, it is S5 / S5′ (the node needs a reboot): key 10 says
// failed(reboot), which the App reads as 「請將節點斷電重開」. In the next boot, until the S89 report is written
// (up to 120 s of judging), the change is being reported like a pending one: key 10 says pending — otherwise the App
// tells the owner to cut the power of a node that has just been power-cycled — and Facts counts it as waiting (no
// maintenance / OTA in between). After the report, the result is said as it is.

import (
	"testing"

	"batman-prov/cbor"
	"batman-prov/rstore"
)

func key10Result(t *testing.T, m cbor.Map) string {
	t.Helper()
	v, ok := m.Get(10)
	if !ok {
		t.Fatal("no key 10")
	}
	lo, _ := v.(cbor.Map)
	r, _ := lo.Get(1)
	s, _ := r.(string)
	return s
}

func TestFailedRebootAsSeenAcrossTheReboot(t *testing.T) {
	r, s := rRigClaimed(t)
	op := []byte("settings-op-settings-op-settings")
	base, a, c, _ := s.head(t)
	a.LastOp = &rstore.LastOp{Op: op, Kind: "settings", Result: "failed(reboot)", Gen: 2, CommitBootID: s.boot}
	if _, err := rstore.Commit(s.root, base, a, c); err != nil {
		t.Fatal(err)
	}
	s.reopen(t, r) // the boot that wrote it (a helper restart in it)
	if got := key10Result(t, r.n.sl3Status(true)); got != "failed(reboot)" {
		t.Fatalf("the boot that wrote it: key 10 %q", got)
	}
	if p, _, _ := s.store.Facts(); p {
		t.Fatal("the boot that wrote it: Facts says a report is waiting")
	}
	s.rebooted(t, r)
	if got := key10Result(t, r.n.sl3Status(true)); got != "pending" {
		t.Fatalf("the next boot, before its report: key 10 %q (want pending)", got)
	}
	if got := key10Result(t, r.n.sl3Status(false)); got != "pending" {
		t.Fatalf("the next boot, a member's view: key 10 %q (want pending)", got)
	}
	if p, _, _ := s.store.Facts(); !p {
		t.Fatal("the next boot, before its report: Facts does not count it as waiting")
	}
	if err := s.store.Report(op, "isolated"); err != nil {
		t.Fatal(err)
	}
	if got := key10Result(t, r.n.sl3Status(true)); got != "isolated" {
		t.Fatalf("after the report: key 10 %q", got)
	}
	if p, _, _ := s.store.Facts(); p {
		t.Fatal("after the report: Facts still says waiting")
	}
}
