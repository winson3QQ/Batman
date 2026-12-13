//go:build test405

package converge

// #405 design v3 §2.8, trace docs/design/405-trace.md §9 rows B2/B3 (converge side) and D10: Env.Bypass becomes
// func() (bool, error); an error is "the bypass marker cannot be read", which is neither bypass nor no bypass: f5
// internal, R not read (no mount, no stage 1), the locked keys applied, no working copy. Written before the code: on
// a tree where Env.Bypass is func() bool this file does not compile (the negative control). Run only through
// tests/405/bypass-405.sh (-tags test405). The untagged TestBootBypass moves to the new signature with the code.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"batman-prov/rstore"
)

func TestBootBypass405(t *testing.T) {
	noStage1 := func(t *testing.T) func(context.Context, string, string) (rstore.Verdict, error) {
		return func(context.Context, string, string) (rstore.Verdict, error) {
			t.Errorf("stage 1 ran although the bypass check did not say no")
			return rstore.Verdict{Code: rstore.Valid}, nil
		}
	}
	cases := []struct {
		name   string
		bypass func() (bool, error)
		reason string
		calls  string
	}{
		{"marker unreadable → f5 internal", func() (bool, error) { return false, errors.New("/boot is not a vfat mount point") }, ReasonInternal, "keys:f5:internal"},
		{"error wins over on=true", func() (bool, error) { return true, errors.New("stat: too many levels of symbolic links") }, ReasonInternal, "keys:f5:internal"},
		{"bypass → f5 bypass", func() (bool, error) { return true, nil }, ReasonBypass, "keys:f5:bypass"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rd, r := rundir(t), &rec{}
			if err := os.MkdirAll(filepath.Join(rd, WorkDir), 0o700); err != nil { // a working copy from before
				t.Fatal(err)
			}
			e := env(t, rd, r, noStage1(t))
			e.Bypass = tc.bypass
			v, err := Boot(e)
			if err != nil || v.Code != rstore.F5 || v.Reason != tc.reason {
				t.Fatalf("%+v %v, want f5 %s", v, err, tc.reason)
			}
			if got := strings.Join(r.calls, ","); got != tc.calls {
				t.Fatalf("calls %v, want %s (no mount)", r.calls, tc.calls)
			}
			if got := readf(t, filepath.Join(rd, "verdict")); got != "v1 "+bid+" f5 "+tc.reason+"\n" {
				t.Fatalf("verdict %q", got)
			}
			if _, err := os.Lstat(filepath.Join(rd, WorkDir)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("working copy left: %v", err)
			}
		})
	}
	// (false, nil): a normal boot, stage 1 runs
	r := &rec{}
	e := env(t, rundir(t), r, fixed(rstore.Verdict{Code: rstore.FactoryPending}))
	e.Bypass = func() (bool, error) { return false, nil }
	if v, _ := Boot(e); v.Code != rstore.FactoryPending {
		t.Fatalf("no bypass: %+v", v)
	}
}
