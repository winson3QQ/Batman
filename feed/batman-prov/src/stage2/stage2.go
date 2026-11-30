// Package stage2 is the S89 side-evidence decision for a factory-pending node (docs/design/255-state-layout.md §5.2):
// p6's prov-state can only make the verdict stricter. It runs only while the verdict is factory-pending and no
// T8 / TF is finishing; it never reads R.
package stage2

import (
	"errors"
	"io/fs"
	"strings"
)

// Kind is the outcome.
type Kind int

const (
	NotApplicable Kind = iota // the verdict is not factory-pending: stage 2 does not run
	Pending                   // keep factory-pending (locked, claim refused, no slot switch); try again in 60 s
	F1                        // open for a claim
	F5                        // frozen
)

func (k Kind) String() string { return [...]string{"n/a", "pending", "f1", "f5"}[k] }

// F5 reasons of stage 2.
const (
	ReasonUntrusted = "factory-untrusted"
	ReasonP6Broken  = "p6-broken"
)

// Inputs are read by the caller: Code from RUNDIR verdict, ResetPending from RUNDIR reset-pending, P6Mounted from
// /proc/mounts, Crit from RUNDIR batman-storage.crit, ProvState reads /opt/batdata/state/prov-state.
type Inputs struct {
	Code         string
	ResetPending bool
	P6Mounted    bool
	Crit         bool
	ProvState    func() ([]byte, error)
}

// Decision is the result; Reason only with F5.
type Decision struct {
	Kind   Kind
	Reason string
}

// Decide applies the design §5.2 table.
func Decide(in Inputs) Decision {
	if in.Code != "factory-pending" {
		return Decision{Kind: NotApplicable}
	}
	if in.ResetPending {
		return Decision{Kind: Pending}
	}
	if in.Crit {
		return Decision{Kind: F5, Reason: ReasonP6Broken}
	}
	if !in.P6Mounted {
		return Decision{Kind: Pending}
	}
	b, err := in.ProvState()
	if errors.Is(err, fs.ErrNotExist) {
		return Decision{Kind: F1}
	}
	untrusted := Decision{Kind: F5, Reason: ReasonUntrusted}
	if err != nil || !strings.HasSuffix(string(b), "\n") || strings.Count(string(b), "\n") != 1 {
		return untrusted
	}
	f := strings.Fields(string(b))
	if len(f) != 6 || (f[1] != "helper" && f[1] != "99zz") {
		return untrusted
	}
	if f[2] == "unclaimed" {
		return Decision{Kind: F1}
	}
	return untrusted // claimed / member (p5 rolled back alone), "-", legacy, anything else
}
