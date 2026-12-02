package node

// #255 (docs/design/255-state-layout.md §5.2, §11; trace §1 F1 / F5, §7 "F1 / F5 時網路上的人拿不到存取"): with the
// #255 verdict wired in (R2Verdict, RUNDIR verdict of this boot), the helper refuses a claim until stage 2 has decided
// F1, refuses every state change while factory-pending or F5 ("F5 不接受推送"), and allows only claim.verify on F1.
// Read-only verbs still answer. Without R2Verdict (pre-#255 wiring) nothing changes. Written before the code.

import (
	"testing"

	"batman-prov/cbor"
)

func TestR2PendingAndF5RefuseClaim(t *testing.T) {
	for _, code := range []string{"factory-pending", "f5", "", "garbage"} {
		r, rs := rRig(t)
		r.n.R2Verdict = func() string { return code }
		if c, _ := r.claim(); c != EState {
			t.Fatalf("%q: claim code %d (want EState)", code, c)
		}
		if c, _ := r.call("info.state", cbor.M()); c != OK {
			t.Fatalf("%q: read-only verb refused", code)
		}
		if h, _, _ := rs.head(t); h != "factory 0" {
			t.Fatalf("%q: R written (HEAD %q)", code, h)
		}
	}
}
