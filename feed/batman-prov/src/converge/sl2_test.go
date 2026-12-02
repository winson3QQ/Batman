package converge

// SL-2 re-freeze 2026-12-01 (design §6.1, trace §8): S11 applies once, reads back (re-plan empty) and only then writes
// RUNDIR/wireless-verified "<boot_id> <sha256 of /etc/config/wireless>\n", before `converged`. The wireless plan is
// the one of the FINAL verdict (a failed valid apply → f5 internal → the locked plan is applied and verified). The
// file hash is taken before and after the read-back; different → not written (TOCTOU). Stage 1 timeouts / crashes
// are retried inside S11, at most twice more; a stage-1 verdict (unreadable, broken …) is not retried.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"batman-prov/rstore"
)

func verifiedEnv(t *testing.T, rd string, r *rec, s1 func(context.Context, string, string) (rstore.Verdict, error)) Env {
	e := env(t, rd, r, s1)
	e.Verify = func(v rstore.Verdict) error { r.calls = append(r.calls, "verify:"+v.Code+":"+v.Reason); return nil }
	e.WirelessHash = func() (string, error) { return "aa11", nil }
	return e
}

func TestBootWritesWirelessVerifiedBeforeConverged(t *testing.T) {
	rd, r := rundir(t), &rec{}
	e := verifiedEnv(t, rd, r, fixed(rstore.Verdict{Code: rstore.Valid, Gen: 4}))
	e.Verify = func(v rstore.Verdict) error {
		if _, err := os.Lstat(filepath.Join(rd, "converged")); err == nil {
			t.Error("converged written before the read-back")
		}
		return nil
	}
	if _, err := Boot(e); err != nil {
		t.Fatal(err)
	}
	if got := readf(t, filepath.Join(rd, "wireless-verified")); got != bid+" aa11\n" {
		t.Fatalf("wireless-verified = %q", got)
	}
}

func TestBootNoWirelessVerifiedWhenReadBackFails(t *testing.T) {
	rd, r := rundir(t), &rec{}
	e := verifiedEnv(t, rd, r, fixed(rstore.Verdict{Code: rstore.Valid, Gen: 4}))
	e.Verify = func(v rstore.Verdict) error { return errors.New("plan not empty") }
	v, _ := Boot(e)
	if v.Code != rstore.F5 || v.Reason != ReasonInternal {
		t.Fatalf("verdict %+v, want f5 internal", v)
	}
	if _, err := os.Lstat(filepath.Join(rd, "wireless-verified")); err == nil {
		t.Fatal("wireless-verified written although no read-back passed")
	}
}

// A non-wireless failure of a valid apply ends f5 internal; the wireless then gets the LOCKED plan, verified as such.
func TestBootFinalVerdictPlanIsVerified(t *testing.T) {
	rd, r := rundir(t), &rec{}
	e := verifiedEnv(t, rd, r, fixed(rstore.Verdict{Code: rstore.Valid, Gen: 4}))
	e.Keys = func(v rstore.Verdict) error {
		r.calls = append(r.calls, "keys:"+v.Code+":"+v.Reason)
		if v.Code == rstore.Valid {
			return errors.New("files: authorized_keys")
		}
		return nil
	}
	if _, err := Boot(e); err != nil {
		t.Fatal(err)
	}
	want := []string{"keys:valid:", "keys:f5:internal", "verify:f5:internal"}
	got := r.calls[len(r.calls)-3:]
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("calls tail %v, want %v (all: %v)", got, want, r.calls)
		}
	}
	if _, err := os.Lstat(filepath.Join(rd, "wireless-verified")); err != nil {
		t.Fatal("locked plan verified but wireless-verified missing")
	}
}

func TestBootHashChangedDuringReadBackNotVerified(t *testing.T) {
	rd, r := rundir(t), &rec{}
	e := verifiedEnv(t, rd, r, fixed(rstore.Verdict{Code: rstore.Valid, Gen: 4}))
	n := 0
	e.WirelessHash = func() (string, error) { n++; return []string{"aa11", "bb22"}[min(n-1, 1)], nil }
	Boot(e)
	if _, err := os.Lstat(filepath.Join(rd, "wireless-verified")); err == nil {
		t.Fatal("wireless-verified written although the file changed during the read-back")
	}
}

func TestBootRetriesTransientStage1(t *testing.T) {
	rd, r := rundir(t), &rec{}
	n := 0
	e := verifiedEnv(t, rd, r, func(context.Context, string, string) (rstore.Verdict, error) {
		n++
		if n < 3 {
			return rstore.Verdict{}, context.DeadlineExceeded
		}
		return rstore.Verdict{Code: rstore.FactoryPending}, nil
	})
	v, err := Boot(e)
	if err != nil || v.Code != rstore.FactoryPending || n != 3 {
		t.Fatalf("got %+v err=%v after %d stage-1 runs, want factory-pending after 3", v, err, n)
	}
}

func TestBootTransientStage1Bounded(t *testing.T) {
	rd, r := rundir(t), &rec{}
	n := 0
	e := verifiedEnv(t, rd, r, func(context.Context, string, string) (rstore.Verdict, error) {
		n++
		return rstore.Verdict{}, context.DeadlineExceeded
	})
	v, _ := Boot(e)
	if v.Code != rstore.F5 || v.Reason != ReasonInternal || n != 3 {
		t.Fatalf("got %+v after %d runs, want f5 internal after 3", v, n)
	}
}

func TestBootPersistentStage1NotRetried(t *testing.T) {
	rd, r := rundir(t), &rec{}
	n := 0
	e := verifiedEnv(t, rd, r, func(context.Context, string, string) (rstore.Verdict, error) {
		n++
		return rstore.Verdict{Code: rstore.F5, Reason: rstore.ReasonUnreadable}, nil
	})
	Boot(e)
	if n != 1 {
		t.Fatalf("stage 1 ran %d times for a stage-1 verdict, want 1", n)
	}
}
