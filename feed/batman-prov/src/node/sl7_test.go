package node

import "testing"

// #255 SL-7 OTA gate table (docs/design/255-sl7-slots.md §4.3) rows S7-G1 / S7-G2: an unclaimed or factory-pending
// node, and every f5 reason, is refused by ota-gate even in maintenance mode with R readable. These rows were not
// tested before (TestS6OTAGate has one f5 case). Negative control (mutation, recorded in the trace): OTAGate's verdict
// line changed to `!= "valid" && != "f1"` -> the f1 case FAILs.
func TestSL7OTAGateVerdictRows(t *testing.T) {
	r, _, _ := s6Rig(t)
	if code, _ := r.enter(r.owner); code != OK {
		t.Fatal(code)
	}
	gateOK(t, r, true, "")
	for _, v := range []string{"f1", "factory-pending", "f5", "", "valid "} {
		r.n.R2Verdict = func() string { return v }
		gateOK(t, r, false, "verdict")
	}
	r.n.R2Verdict = func() string { return "valid" }
	gateOK(t, r, true, "")
}
