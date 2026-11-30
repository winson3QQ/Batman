package node

// #255 (docs/design/255-state-layout.md §5.2, §11; trace §1 F1 / F5, §7 "F1 / F5 時網路上的人拿不到存取"): with the
// #255 verdict wired in (R2Verdict, RUNDIR verdict of this boot), the helper refuses a claim until stage 2 has decided
// F1, refuses every state change while factory-pending or F5 ("F5 不接受推送"), and allows only claim.verify on F1.
// Read-only verbs still answer. Without R2Verdict (pre-#255 wiring) nothing changes. Written before the code.

import (
	"testing"

	"batman-prov/cbor"
	"batman-prov/provstore"
)

func TestR2PendingAndF5RefuseClaim(t *testing.T) {
	for _, code := range []string{"factory-pending", "f5", "", "garbage"} {
		r := newRig(t, provstore.Unclaimed)
		r.n.R2Verdict = func() string { return code }
		if c, _ := r.claim(); c != EState {
			t.Fatalf("%q: claim code %d (want EState)", code, c)
		}
		if c, _ := r.call("info.state", cbor.M()); c != OK {
			t.Fatalf("%q: read-only verb refused", code)
		}
		if rec, _, _ := provstore.LoadOverlay(r.n.P); rec.State != provstore.Unclaimed || len(r.sys.persisted) != 0 {
			t.Fatalf("%q: something was persisted", code)
		}
	}
}

func TestR2F1AllowsClaimOnly(t *testing.T) {
	r := newRig(t, provstore.Unclaimed)
	r.n.R2Verdict = func() string { return "f1" }
	if c, _ := r.claim(); c != OK {
		t.Fatalf("claim on F1: code %d", c)
	}
	// after the claim the node is not re-converged yet (still F1 this boot): no other state change
	if c := r.sshSet(); c != EState {
		t.Fatalf("ssh_keys.set on F1: code %d (want EState)", c)
	}
	r.n.R2Verdict = func() string { return "valid" }
	if c := r.sshSet(); c != OK {
		t.Fatalf("ssh_keys.set on valid: code %d", c)
	}
}

func TestR2NilKeepsOldBehaviour(t *testing.T) {
	r := newRig(t, provstore.Unclaimed)
	if c, _ := r.claim(); c != OK {
		t.Fatalf("claim without R2Verdict: code %d", c)
	}
}
