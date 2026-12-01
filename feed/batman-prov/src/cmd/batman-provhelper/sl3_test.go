package main

// SL-3 §5 step 3 — the S89 report on the helper side. The ok condition (I2): this boot settled valid AND the
// generation S11 applied (RUNDIR r/gen, left by stage 1 on valid) is HEAD's — never the boot id in `converged` —
// AND, for a claim, the gated services the gate allows are running. A boot that settled anything else, or applied an
// older generation, is failed(converge). The watch polls for up to 120 s, then commits the result once; a p5 that
// cannot be written leaves last_op pending and records storage-ro in RUNDIR. Trace N46 (helper half), I2. Written
// before the code.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"batman-prov/rstore"
	"batman-prov/rwrite"
)

func TestSL3Judge(t *testing.T) {
	for _, c := range []struct {
		name, kind, code string
		work, head       uint64
		workErr          error
		svc              bool
		want             string
	}{
		{"applied", "claim", "valid", 3, 3, nil, true, "ok"},
		{"converge failed: locked down", "claim", "f5", 3, 3, nil, true, "failed(converge)"},
		{"older generation applied", "claim", "valid", 2, 3, nil, true, "failed(converge)"},
		{"no working copy", "claim", "valid", 0, 3, errors.New("no r/gen"), true, "failed(converge)"},
		{"services down", "claim", "valid", 3, 3, nil, false, "failed(services)"},
		{"a kind S3 has no rule for", "join", "valid", 3, 3, nil, true, "failed(unchecked)"},
	} {
		if got := sl3Judge(c.kind, c.code, c.work, c.head, c.workErr, c.svc); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestSL3WorkGen(t *testing.T) {
	d := t.TempDir()
	if _, err := workGen(d); err == nil {
		t.Fatal("no r/gen read as a generation")
	}
	os.MkdirAll(filepath.Join(d, "r"), 0o700)
	os.WriteFile(filepath.Join(d, "r", "gen"), []byte("7\n"), 0o600)
	if g, err := workGen(d); err != nil || g != 7 {
		t.Fatal(g, err)
	}
	os.WriteFile(filepath.Join(d, "r", "gen"), []byte("x\n"), 0o600)
	if _, err := workGen(d); err == nil {
		t.Fatal("a malformed r/gen read")
	}
}

type fakeReporter struct {
	lo      *rstore.LastOp
	results []string
	err     error
}

func (f *fakeReporter) Awaiting() (*rstore.LastOp, bool) { return f.lo, f.lo != nil }
func (f *fakeReporter) Report(op []byte, res string) error {
	f.results = append(f.results, res)
	return f.err
}

func TestSL3ReportWatch(t *testing.T) {
	lo := &rstore.LastOp{Op: []byte{1}, Kind: "claim", Result: "pending", Gen: 3}
	// ok on the third look: reported ok once, after two sleeps
	f := &fakeReporter{lo: lo}
	looks, slept := 0, time.Duration(0)
	run := t.TempDir()
	sl3Report(sl3ReportDeps{rep: f, judge: func(*rstore.LastOp) string {
		looks++
		if looks < 3 {
			return "failed(services)"
		}
		return "ok"
	}, sleep: func(d time.Duration) { slept += d }, rundir: run, boot: "b1", log: func(string, ...any) {}})
	if len(f.results) != 1 || f.results[0] != "ok" || slept != 10*time.Second {
		t.Fatalf("results %v slept %s", f.results, slept)
	}
	// never ok: the last answer after 120 s
	f = &fakeReporter{lo: lo}
	slept = 0
	sl3Report(sl3ReportDeps{rep: f, judge: func(*rstore.LastOp) string { return "failed(converge)" },
		sleep: func(d time.Duration) { slept += d }, rundir: run, boot: "b1", log: func(string, ...any) {}})
	if len(f.results) != 1 || f.results[0] != "failed(converge)" || slept != 120*time.Second {
		t.Fatalf("results %v slept %s", f.results, slept)
	}
	// nothing awaited (N14): no judge, no report
	f = &fakeReporter{}
	sl3Report(sl3ReportDeps{rep: f, judge: func(*rstore.LastOp) string { t.Fatal("judged"); return "" },
		sleep: func(time.Duration) {}, rundir: run, boot: "b1", log: func(string, ...any) {}})
	if len(f.results) != 0 {
		t.Fatal(f.results)
	}
	// p5 read-only: storage-ro in RUNDIR, 0600
	f = &fakeReporter{lo: lo, err: rwrite.ErrStorage}
	sl3Report(sl3ReportDeps{rep: f, judge: func(*rstore.LastOp) string { return "ok" },
		sleep: func(time.Duration) {}, rundir: run, boot: "b1", log: func(string, ...any) {}})
	b, err := os.ReadFile(filepath.Join(run, "sl3-report"))
	st, _ := os.Stat(filepath.Join(run, "sl3-report"))
	if err != nil || !strings.Contains(string(b), "b1 claim ok storage-ro") || st.Mode().Perm() != 0o600 {
		t.Fatalf("record %q %v", b, err)
	}
}
