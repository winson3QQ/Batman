package node

import (
	"strings"
	"testing"

	"batman-prov/cbor"
)

// #405 tidy-lock (docs/design/405-tidy-lock-design-v5.md §4.5, trace table §15 row T-H1). Once boot-tidy waits for the
// lock it changes the other slot AFTER the helper's start-up read of both slots, so the helper's slot cache can be stale
// for the rest of the boot. The design accepts that and states its one effect: update.status row 9 (reason 22) shows 0
// until the cache is refreshed. These tests pin that statement: (1) the effect and its end, (2) ble-ok is not affected,
// (3) every slot-changing decision re-reads the slot first. They describe today's code and pass on main a3956c42; a
// later change that drops a re-read makes (3) fail.

var tidyBootinfoOK = "verified=-\nbad=0\nbootcfg=" + key8Format405 + "\n--\n"
var tidyBootinfoBad = "verified=-\nbad=1\nbootcfg=" + key8Format405 + "\n--\n"

func bootinfoCalls(f *fakeUpd) int {
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, "bootinfo") {
			n++
		}
	}
	return n
}

// T-H1 ①: the cache read at helper start keeps showing the slot healthy after boot-tidy disabled it; a check refreshes it
func TestTidyLockStaleCacheShowsOnlyRow9(t *testing.T) {
	w := newWorkRig(t, defaultPayload())
	u := w.n.upd
	u.updMu.Lock()
	u.writeUL(&updateLast{Sha: w.sumSha, FromSlot: "A", FromVersion: w.f.ver, ToSlot: "B", ToVersion: testRel})
	u.updMu.Unlock()
	w.f.out["bootinfo"] = tidyBootinfoOK
	w.n.UpdateTick() // the helper's start-up tick reads both slots
	if ph, r := phaseOf(t, w.n); ph != 0 || r != 0 {
		t.Fatalf("before boot-tidy: %d/%d (want 0/0)", ph, r)
	}
	before := bootinfoCalls(w.f)
	w.f.out["bootinfo"] = tidyBootinfoBad // boot-tidy disables slot B after the helper read it
	w.n.UpdateTick()
	if got := bootinfoCalls(w.f); got != before {
		t.Fatalf("the tick re-read a cached slot (%d bootinfo calls, was %d): the design's statement no longer holds", got, before)
	}
	if ph, r := phaseOf(t, w.n); ph != 0 || r != 0 {
		t.Fatalf("stale cache: %d/%d (want 0/0, the stated effect)", ph, r)
	}
	if _, _, _, e := check(t, w.n, w.clk, w.mf, string(ownerID(w.owner))); e != nil {
		t.Fatalf("update.check: %v", e)
	}
	if ph, r := phaseOf(t, w.n); ph != 0 || r != 22 {
		t.Fatalf("after update.check refreshed the target: %d/%d (want 0/22)", ph, r)
	}
}

// T-H1 ②: ble-ok's boot-config check does not change when boot-tidy disables a slot (it never touches CONFIG.TXT)
func TestTidyLockBootConfigUnaffected(t *testing.T) {
	w := newWorkRig(t, defaultPayload())
	w.f.out["bootinfo"] = tidyBootinfoOK
	w.n.UpdateTick()
	ok0 := w.n.BootConfigSectionsOK()
	w.f.out["bootinfo"] = tidyBootinfoBad
	w.n.UpdateTick()
	if ok1 := w.n.BootConfigSectionsOK(); ok1 != ok0 || !ok0 {
		t.Fatalf("BootConfigSectionsOK %v -> %v (want true both times)", ok0, ok1)
	}
}

// T-H1 ③: an apply re-reads the target slot and refuses a slot that boot-tidy disabled, whatever the cache says
func TestTidyLockApplyRereadsTarget(t *testing.T) {
	w := newWorkRig(t, defaultPayload())
	w.checkAndUpload(t)
	w.prepare(t)
	w.waitWorker(t)
	w.f.out["bootinfo"] = tidyBootinfoBad
	if _, e := w.n.updateApply(w.owner, wire(t, cbor.M(1, w.sumSha))); e == nil || e.Code != EReject {
		t.Fatalf("apply onto a slot disabled after the cache was filled: %v (want E_REJECT)", e)
	}
	for _, c := range w.f.calls {
		if strings.HasPrefix(c, "arm") {
			t.Fatal("armed a slot that boot-tidy had disabled")
		}
	}
}
