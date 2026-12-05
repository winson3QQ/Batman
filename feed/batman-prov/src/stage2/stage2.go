// Package stage2 is the S89 decision for a factory-pending node (docs/design/255-state-layout.md §5.2, changed by
// docs/design/255-owner-reset.md §3.4 / §3.5): open it for a claim (f1) once p6 is there, freeze it (f5 p6-broken)
// when p6 cannot be repaired this boot. It runs only while the verdict is factory-pending; it never reads R, and
// since the owner reset it reads no witness on p6 either (p6's prov-state was never created on a #255 card).
package stage2

// Kind is the outcome.
type Kind int

const (
	NotApplicable Kind = iota // the verdict is not factory-pending: stage 2 does not run
	Pending                   // keep factory-pending (locked, claim refused, no slot switch); try again in 60 s
	F1                        // open for a claim
	F5                        // frozen
)

func (k Kind) String() string { return [...]string{"n/a", "pending", "f1", "f5"}[k] }

// F5 reason of stage 2.
const ReasonP6Broken = "p6-broken"

// Inputs are read by the caller: Code from RUNDIR verdict, ResetPending from RUNDIR reset-pending, P6Mounted from
// /proc/mounts, Crit from RUNDIR batman-storage.crit.
type Inputs struct {
	Code         string
	ResetPending bool
	P6Mounted    bool
	Crit         bool
}

// Decision is the result; Reason only with F5.
type Decision struct {
	Kind   Kind
	Reason string
}

// Decide applies the table. crit comes before ResetPending: a reset whose finisher cannot clean p6 this boot is
// f5 p6-broken with reset-progress kept on p5, so a later boot with a working p6 finishes it (the helper's finisher
// never removes reset-progress on crit).
func Decide(in Inputs) Decision {
	if in.Code != "factory-pending" {
		return Decision{Kind: NotApplicable}
	}
	if in.Crit {
		return Decision{Kind: F5, Reason: ReasonP6Broken}
	}
	if in.ResetPending || !in.P6Mounted {
		return Decision{Kind: Pending}
	}
	return Decision{Kind: F1}
}
