//go:build test405

package node

// #405 design v3 §6a "batman-slot 的 rc 21 → helper 原因碼 29", trace docs/design/405-trace.md row C10 (helper side):
// rc 21 is the new exit class "a refusal that lasts until a maintainer acts" (EEPROM not on the verified list; the
// slot's outer cannot be written). The helper maps it to reason 29; every other rc keeps its mapping, and the default
// (17 / 18 / 124 / 127 / killed / anything else) stays 21. Interface shown to the #255 session (owner of node/) on
// 2026-12-13 (no objection). Run only through tests/405/reason29-405.sh (-tags test405).

import "testing"

func TestSlotReason405(t *testing.T) {
	for _, c := range []struct {
		rc     int
		reason uint64
	}{
		{21, 29},
		// unchanged
		{0, 0}, {10, 1}, {11, 12}, {12, 17}, {13, 11}, {15, 5}, {16, 2}, {19, 26}, {20, 27},
		{17, 21}, {18, 21}, {1, 21}, {22, 21}, {124, 21}, {127, 21}, {-1, 21},
	} {
		r, busy := slotReason(c.rc)
		if r != c.reason || busy {
			t.Errorf("slotReason(%d) = %d busy=%v, want %d", c.rc, r, busy, c.reason)
		}
	}
	if r, busy := slotReason(14); r != 0 || !busy {
		t.Errorf("slotReason(14) = %d busy=%v, want E_BUSY", r, busy)
	}
}

// update.check: precheck-node rc 21 answers {1: false, 2: 29} and writes no pending; rc 18 stays 21 (the same rig as
// TestUpdateCheckRefusals).
func TestUpdateCheckReason29_405(t *testing.T) {
	for _, c := range []struct {
		rc     int
		reason uint64
	}{{21, 29}, {18, 21}} {
		n, f, clk := updRig(t)
		f.rc["precheck-node"] = c.rc
		ok, reason, _, e := check(t, n, clk, relManifest(t, "plain"), "o1")
		if e != nil || ok || reason != c.reason {
			t.Errorf("precheck-node rc %d: ok=%v reason=%d err=%v, want reason %d", c.rc, ok, reason, e, c.reason)
		}
		if n.upd.validPending() != nil {
			t.Errorf("precheck-node rc %d: a refused check wrote a pending", c.rc)
		}
	}
}
