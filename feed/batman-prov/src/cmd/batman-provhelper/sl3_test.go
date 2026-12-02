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

// S4 (found on 47ee, build 50: silence.exit reported failed(unchecked) on a boot whose radios came back) — §5's ok
// condition per kind: join / silence-exit of a member = the HaLow radio up on the configured mesh (meshjoin_radio_up),
// neighbours (joinwatch JOINED this boot) only decide ok or isolated; silence-exit of a non-member and settings =
// every radio R enables is up. An unknown kind is never ok.
func TestSL3Judge(t *testing.T) {
	all := bootFacts{servicesOK: true, meshUp: true, joined: true, radiosUp: true}
	for _, c := range []struct {
		name, kind, code string
		work, head       uint64
		workErr          error
		f                func(f *bootFacts)
		want             string
	}{
		{"applied", "claim", "valid", 3, 3, nil, nil, "ok"},
		{"converge failed: locked down", "claim", "f5", 3, 3, nil, nil, "failed(converge)"},
		{"older generation applied", "claim", "valid", 2, 3, nil, nil, "failed(converge)"},
		{"no working copy", "claim", "valid", 0, 3, errors.New("no r/gen"), nil, "failed(converge)"},
		{"services down", "claim", "valid", 3, 3, nil, func(f *bootFacts) { f.servicesOK = false }, "failed(services)"},
		{"join: in the mesh", "join", "valid", 3, 3, nil, func(f *bootFacts) { f.member = true }, "ok"},
		{"join: radio up, no neighbour", "join", "valid", 3, 3, nil, func(f *bootFacts) { f.member, f.joined = true, false }, "isolated"},
		{"join: radio not on the mesh", "join", "valid", 3, 3, nil, func(f *bootFacts) { f.member, f.meshUp = true, false }, "failed(radio)"},
		{"join: converge failed", "join", "f5", 3, 3, nil, func(f *bootFacts) { f.member = true }, "failed(converge)"},
		{"silence-exit, member, isolated", "silence-exit", "valid", 3, 3, nil, func(f *bootFacts) { f.member, f.joined = true, false }, "isolated"},
		{"silence-exit, not a member, radios up", "silence-exit", "valid", 3, 3, nil, func(f *bootFacts) { f.meshUp = false }, "ok"},
		{"silence-exit, not a member, a radio down", "silence-exit", "valid", 3, 3, nil, func(f *bootFacts) { f.radiosUp = false }, "failed(radio)"},
		{"settings: radios up", "settings", "valid", 3, 3, nil, nil, "ok"},
		{"settings: a radio down", "settings", "valid", 3, 3, nil, func(f *bootFacts) { f.radiosUp = false }, "failed(radio)"},
		{"switch: in the mesh", "switch", "valid", 3, 3, nil, func(f *bootFacts) { f.member = true }, "ok"},
		{"switch: no neighbour on the new key", "switch", "valid", 3, 3, nil, func(f *bootFacts) { f.member, f.joined = true, false }, "isolated"},
		{"switch: radio not on the mesh", "switch", "valid", 3, 3, nil, func(f *bootFacts) { f.member, f.meshUp = true, false }, "failed(radio)"},
		{"switch while silenced", "switch", "valid", 3, 3, nil, func(f *bootFacts) {
			f.member, f.silent, f.meshUp, f.joined, f.radiosUp = true, true, false, false, false
		}, "ok(silent)"},
		{"switch while silenced, converge failed", "switch", "f5", 3, 3, nil, func(f *bootFacts) { f.member, f.silent = true, true }, "failed(converge)"},
		{"a kind with no rule", "owner", "valid", 3, 3, nil, nil, "failed(unchecked)"},
	} {
		f := all
		if c.f != nil {
			c.f(&f)
		}
		if got := sl3Judge(c.kind, c.code, c.work, c.head, c.workErr, f); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// radiosUp reads `ubus call network.wireless status`: every radio not disabled must be up; nothing enabled = up
// (silenced, or a non-member whose only radio is the mesh one); an answer that cannot be parsed is not up.
func TestRadiosUp(t *testing.T) {
	for _, c := range []struct {
		js   string
		want bool
	}{
		{`{"radio0":{"up":true,"disabled":false},"radio1":{"up":false,"disabled":true}}`, true},
		{`{"radio0":{"up":false,"disabled":false},"radio1":{"up":false,"disabled":true}}`, false},
		{`{"radio0":{"up":false,"disabled":true},"radio1":{"up":false,"disabled":true}}`, true},
		{`not json`, false},
		{``, false},
	} {
		if got := radiosUp([]byte(c.js)); got != c.want {
			t.Errorf("%s: %v", c.js, got)
		}
	}
}

func TestJoinwatchJoined(t *testing.T) {
	d := t.TempDir()
	if joinwatchJoined(d) {
		t.Fatal("no state file read as joined")
	}
	os.WriteFile(filepath.Join(d, "joinwatch.state"), []byte("NOT_JOINED 60 radio-up\n"), 0o600)
	if joinwatchJoined(d) {
		t.Fatal("NOT_JOINED read as joined")
	}
	os.WriteFile(filepath.Join(d, "joinwatch.state"), []byte("JOINED 75 plinks=1 batman=1\n"), 0o600)
	if !joinwatchJoined(d) {
		t.Fatal("JOINED not read")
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
