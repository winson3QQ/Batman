package node

import (
	"testing"
	"time"

	"batman-prov/cbor"
	"batman-prov/provstore"
)

// Security re-review r3 (#455 B MAJOR-1 / A m3): the v1 wireless transaction replay (finish) writes the mesh secret
// and opens the radio. On a node whose settled #255 verdict locks the wireless (f1, factory-pending, f5, unreadable)
// converge alone owns the wireless secrets, so NO caller of finish replays it: not the verb path (claim.verify is let
// through on f1), not the boot Finish, not its retries. .txn is kept (design §9: the v1 transaction is PR 3's to move).
func TestFinishRefusedOnLockedVerdict(t *testing.T) {
	for _, code := range []string{"f1", "factory-pending", "f5", ""} {
		t.Run("verb/"+code, func(t *testing.T) {
			r, _ := memberRig(t)
			r.crashTxn2("sae-v2-pass", "m2", "36")
			r.n.R2Verdict = func() string { return code }
			sk, sv := len(r.sys.setkeys), len(r.sys.saveTxns)
			r.call("claim.verify", cbor.M())
			if len(r.sys.setkeys) != sk || len(r.sys.saveTxns) != sv || r.sys.forgets != 0 || !provstore.TxnPresent(r.n.P) {
				t.Fatalf("claim.verify on %q replayed the v1 transaction: setkeys +%d saves +%d forgets %d txn=%v wl=%s",
					code, len(r.sys.setkeys)-sk, len(r.sys.saveTxns)-sv, r.sys.forgets, provstore.TxnPresent(r.n.P), r.wl())
			}
		})
		t.Run("boot/"+code, func(t *testing.T) {
			r, _ := memberRig(t)
			r.crashTxn2("sae-v2-pass", "m2", "36")
			r.n.R2Verdict = func() string { return code }
			sk := len(r.sys.setkeys)
			retried := false
			r.n.retrySleep = func(time.Duration) { retried = true }
			r.n.BootFinish(func() {})
			r.n.mu.Lock() // BootFinish holds the mutex until its finish ends
			r.n.mu.Unlock()
			if len(r.sys.setkeys) != sk || r.sys.forgets != 0 || !provstore.TxnPresent(r.n.P) {
				t.Fatalf("boot Finish on %q: setkeys +%d forgets %d txn=%v", code, len(r.sys.setkeys)-sk, r.sys.forgets, provstore.TxnPresent(r.n.P))
			}
			time.Sleep(20 * time.Millisecond)
			r.n.mu.Lock()
			defer r.n.mu.Unlock()
			if retried {
				t.Fatalf("boot Finish on %q scheduled a retry: a locked verdict is not cured by waiting", code)
			}
		})
	}
	// SL-2 re-freeze 2026-12-01 (design §6.1, r8 A M3): on a #255 helper no verdict replays the v1 wireless
	// transaction — valid included (S11 alone writes the wireless; the .txn is SL-3's to move into R)
	t.Run("valid too", func(t *testing.T) {
		r, _ := memberRig(t)
		r.crashTxn2("sae-v2-pass", "m2", "36")
		r.n.R2Verdict = func() string { return "valid" }
		sk := len(r.sys.setkeys)
		r.n.BootFinish(func() {})
		r.n.mu.Lock()
		r.n.mu.Unlock()
		if len(r.sys.setkeys) != sk || !provstore.TxnPresent(r.n.P) {
			t.Fatalf("boot Finish on valid replayed: setkeys +%d txn=%v", len(r.sys.setkeys)-sk, provstore.TxnPresent(r.n.P))
		}
	})
}

// The verdict is read on EVERY try: a boot retry after the node was locked (valid -> f5 by a re-converge) replays
// nothing.
func TestBootRetryRereadsVerdict(t *testing.T) {
	r, _ := memberRig(t)
	r.crashTxn2("sae-v2-pass", "m2", "36")
	code := "valid"
	r.n.R2Verdict = func() string { return code }
	r.n.retrySleep = func(time.Duration) { code = "f5" }
	sk := len(r.sys.setkeys)
	r.n.bootRetry()
	if len(r.sys.setkeys) != sk || !provstore.TxnPresent(r.n.P) {
		t.Fatalf("boot retry after the lock: setkeys +%d txn=%v", len(r.sys.setkeys)-sk, provstore.TxnPresent(r.n.P))
	}
}
