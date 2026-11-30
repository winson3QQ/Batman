package stage2

// Trace (docs/design/255-state-layout-trace.md): §1 "F1 未認領", §2 "出廠不可信" (N21), "p6 壞" (N27 / N36), §5
// "reset-progress" (N7: stage 2 does not run while T8 / TF finishes), `batman-storage.crit` (N36), §6 "helper 是
// prov-state 唯一寫入者" (read side). Design §5.2 table. prov-state format from boot.go writeProvState and 99zz:
// "<boot_id> <writer> <last_known_state> <verdict> <members_n> <mesh_expect>" (47ee 2026-11-30: 6 fields, helper).
// Written before the code (TDD, owner 2026-11-30).

import (
	"errors"
	"io/fs"
	"syscall"
	"testing"
)

func in(code string) Inputs {
	return Inputs{Code: code, P6Mounted: true, ProvState: func() ([]byte, error) { return nil, fs.ErrNotExist }}
}

func ps(line string) func() ([]byte, error) {
	return func() ([]byte, error) { return []byte(line), nil }
}

func TestNotPendingIsNotStage2(t *testing.T) {
	for _, c := range []string{"valid", "f1", "f5", "f7"} {
		if d := Decide(in(c)); d.Kind != NotApplicable {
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
		{"p6 mounted, no prov-state (new card / after the p6 wipe)", func(i *Inputs) {}, F1, ""},
		{"unclaimed", func(i *Inputs) { i.ProvState = ps("b helper unclaimed unclaimed - 0\n") }, F1, ""},
		{"unclaimed written by 99zz", func(i *Inputs) { i.ProvState = ps("b 99zz unclaimed unclaimed - 0\n") }, F1, ""},
		{"claimed (p5 rolled back alone)", func(i *Inputs) { i.ProvState = ps("b helper claimed claimed - 0\n") }, F5, ReasonUntrusted},
		{"member", func(i *Inputs) { i.ProvState = ps("b helper member member 3 1\n") }, F5, ReasonUntrusted},
		{"unknown last state (-)", func(i *Inputs) { i.ProvState = ps("b helper - unknown(rc-1) - 0\n") }, F5, ReasonUntrusted},
		{"legacy (dropped in v2.0)", func(i *Inputs) { i.ProvState = ps("b helper legacy legacy - 0\n") }, F5, ReasonUntrusted},
		{"empty file", func(i *Inputs) { i.ProvState = ps("") }, F5, ReasonUntrusted},
		{"too few fields", func(i *Inputs) { i.ProvState = ps("b helper unclaimed\n") }, F5, ReasonUntrusted},
		{"two lines", func(i *Inputs) { i.ProvState = ps("b helper unclaimed unclaimed - 0\nb helper claimed claimed - 0\n") }, F5, ReasonUntrusted},
		{"six fields over two lines (torn write)", func(i *Inputs) { i.ProvState = ps("b helper unclaimed\nunclaimed - 0\n") }, F5, ReasonUntrusted},
		{"unknown writer", func(i *Inputs) { i.ProvState = ps("b app unclaimed unclaimed - 0\n") }, F5, ReasonUntrusted},
		{"read error", func(i *Inputs) {
			i.ProvState = func() ([]byte, error) { return nil, &fs.PathError{Op: "read", Err: syscall.EIO} }
		}, F5, ReasonUntrusted},
		{"p6 not mounted", func(i *Inputs) { i.P6Mounted = false }, Pending, ""},
		{"p6 not mounted even with claimed on record", func(i *Inputs) { i.P6Mounted = false; i.ProvState = ps("b helper claimed claimed - 0\n") }, Pending, ""},
		{"p6 cannot be repaired (crit)", func(i *Inputs) { i.P6Mounted = false; i.Crit = true }, F5, ReasonP6Broken},
		{"T8 / TF finishing (reset-pending)", func(i *Inputs) { i.ResetPending = true; i.ProvState = ps("b helper claimed claimed - 0\n") }, Pending, ""},
		{"reset-pending wins over crit", func(i *Inputs) { i.ResetPending = true; i.Crit = true }, Pending, ""},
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

// prov-state is not read when it cannot matter (pending inputs), and never when the verdict is not factory-pending.
func TestProvStateReadOnlyWhenNeeded(t *testing.T) {
	read := 0
	i := in("valid")
	i.ProvState = func() ([]byte, error) { read++; return nil, errors.New("x") }
	Decide(i)
	i.Code = "factory-pending"
	i.ResetPending = true
	Decide(i)
	if read != 0 {
		t.Fatalf("prov-state read %d times", read)
	}
}
