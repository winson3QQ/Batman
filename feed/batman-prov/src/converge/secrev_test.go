package converge

import (
	"testing"

	"batman-prov/rstore"
)

// SL-2 implementation security review F9: SetVerdict writes no keys, so it may only tighten a verdict whose keys are
// already the locked ones (factory-pending, f1, f5). valid -> f5 would leave R's secrets on the air; that close is
// SL-3's (closed -> drop wireless-verified -> wifi down). Refused here.
func TestSetVerdictNotFromValid(t *testing.T) {
	rd, r := rundir(t), &rec{}
	e := env(t, rd, r, fixed(rstore.Verdict{Code: rstore.Valid, Gen: 1}))
	if _, err := Boot(e); err != nil {
		t.Fatal(err)
	}
	if err := SetVerdict(e, rstore.Verdict{Code: rstore.F5, Reason: "factory-untrusted"}); err == nil {
		t.Fatal("valid -> f5 accepted without touching the keys")
	}
}
