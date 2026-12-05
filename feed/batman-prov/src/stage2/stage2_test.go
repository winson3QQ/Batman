package stage2

// Trace (docs/design/255-state-layout-trace.md): §1 "F1 未認領", "p6 壞" (N27 / N36), §5 "reset-progress" (N7: stage 2
// does not open the node while a reset finishes), `batman-storage.crit` (N36). Changed by #255 ⑦ (docs/design/
// 255-owner-reset.md §3.4, §3.5; trace 255-owner-reset-trace.md R32, R35): crit comes before reset-pending, and p6's
// prov-state is not an input any more — whatever it says, the node opens.

import (
	"reflect"
	"testing"
)

func in(code string) Inputs { return Inputs{Code: code, P6Mounted: true} }

func TestNotPendingIsNotStage2(t *testing.T) {
	for _, c := range []string{"valid", "f1", "f5"} {
		i := in(c)
		i.Crit, i.ResetPending = true, true
		if d := Decide(i); d.Kind != NotApplicable {
			t.Errorf("%s: %+v", c, d)
		}
	}
}

func TestTable(t *testing.T) {
	cases := []struct {
		name string
		mod  func(*Inputs)
		kind Kind
		why  string
	}{
		{"p6 mounted", func(i *Inputs) {}, F1, ""},
		{"p6 not mounted", func(i *Inputs) { i.P6Mounted = false }, Pending, ""},
		{"p6 cannot be repaired (crit)", func(i *Inputs) { i.P6Mounted = false; i.Crit = true }, F5, ReasonP6Broken},
		{"crit with p6 mounted all the same", func(i *Inputs) { i.Crit = true }, F5, ReasonP6Broken},
		{"a reset is finishing (reset-pending)", func(i *Inputs) { i.ResetPending = true }, Pending, ""},
		{"a reset is finishing, p6 not mounted", func(i *Inputs) { i.ResetPending = true; i.P6Mounted = false }, Pending, ""},
		// R32: the order used to be the other way round (reset-pending won: a node with a broken p6 waited for ever)
		{"crit wins over reset-pending", func(i *Inputs) { i.ResetPending = true; i.Crit = true }, F5, ReasonP6Broken},
		{"crit wins over reset-pending, p6 not mounted", func(i *Inputs) { i.ResetPending = true; i.Crit = true; i.P6Mounted = false }, F5, ReasonP6Broken},
	}
	for _, c := range cases {
		i := in("factory-pending")
		c.mod(&i)
		d := Decide(i)
		if d.Kind != c.kind || d.Reason != c.why {
			t.Errorf("%s: got %+v, want %v %q", c.name, d, c.kind, c.why)
		}
	}
}

// R35: stage 2 has no witness input. The decision is a function of four facts and nothing else — a p6 prov-state
// saying claimed / member, a broken one or none cannot change it, because nothing reads it. (Before this change a
// card whose p6 said claimed or member, or whose line was malformed, was f5 factory-untrusted; the helper-level test
// is TestS89WitnessIsNotRead.)
func TestNoWitnessInput(t *testing.T) {
	var names []string
	ty := reflect.TypeOf(Inputs{})
	for i := 0; i < ty.NumField(); i++ {
		names = append(names, ty.Field(i).Name)
	}
	if !reflect.DeepEqual(names, []string{"Code", "ResetPending", "P6Mounted", "Crit"}) {
		t.Fatalf("stage 2 inputs: %v (a new input needs a row in 255-owner-reset-trace.md)", names)
	}
	if d := Decide(in("factory-pending")); d.Kind != F1 || d.Reason != "" {
		t.Fatalf("factory-pending with p6 mounted: %+v", d)
	}
}
