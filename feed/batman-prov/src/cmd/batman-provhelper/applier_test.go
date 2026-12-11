package main

// #255 runtime apply on the helper (docs/design/255-radio-owner-design-v3.md §5.2, §5.5): the applier — the start
// delay, the transaction, then services, the judge and the report — and the start-up step that orders the reboot of a
// change this boot committed when the helper comes back without an identity. Whatever the applier meets, the node ends
// either reported and disarmed, or on its way to the reboot.
// Trace (255-radio-owner-trace.md): D11–D13, E3, E5 (the branch without a Store), the unit halves of NT-l, NT-m, NT-p.
// Written before the code.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"batman-prov/converge"
	"batman-prov/rstore"
	"batman-prov/rwrite"
)

var apOp = []byte("0123456789abcdef0123456789abcdef")

type apRig struct {
	t        *testing.T
	calls    []string
	now      time.Time
	out      converge.Outcome
	extendOK bool
	judgeRes []string // one per call; the last repeats
	judgeDur time.Duration
	reportRC error
	rundir   string
	logs     []string
	panicIn  string
}

func newAp(t *testing.T) *apRig {
	return &apRig{t: t, now: time.Unix(1000, 0), out: converge.Published, extendOK: true, judgeRes: []string{"ok"},
		rundir: t.TempDir()}
}

func (r *apRig) call(s string) {
	r.calls = append(r.calls, s)
	if r.panicIn != "" && strings.HasPrefix(s, r.panicIn) {
		panic("boom in " + s)
	}
}

func (r *apRig) deps() applierDeps {
	return applierDeps{
		verdict: func() string { return "f1" },
		apply: func(op []byte, extend func() bool) converge.Outcome {
			r.call("apply")
			if string(op) != string(apOp) {
				r.t.Error("apply got another op")
			}
			if r.out == converge.Published || r.out == converge.Fired {
				if extend() != r.extendOK {
					r.t.Error("extend's answer was not passed through")
				}
			}
			return r.out
		},
		extend: func(op []byte, d time.Duration) bool {
			r.call("extend:" + d.String())
			return r.extendOK
		},
		rebootNow: func(op []byte) bool { r.call("rebootnow"); return true },
		report: func(op []byte, res string) error {
			r.call("report:" + res)
			return r.reportRC
		},
		services: func(v0 string) { r.call("services:" + v0) },
		judge: func(kind string) string {
			r.call("judge")
			r.now = r.now.Add(r.judgeDur)
			res := r.judgeRes[0]
			if len(r.judgeRes) > 1 {
				r.judgeRes = r.judgeRes[1:]
			}
			return res
		},
		refresh: func() { r.call("refresh") },
		done:    func() { r.call("done") },
		sleep:   func(d time.Duration) { r.call("sleep:" + d.String()); r.now = r.now.Add(d) },
		now:     func() time.Time { return r.now },
		rundir:  r.rundir,
		boot:    "boot-a",
		log:     func(f string, a ...any) { r.logs = append(r.logs, f) },
	}
}

func (r *apRig) got() string { return strings.Join(r.calls, " ") }

func (r *apRig) count(prefix string) int {
	n := 0
	for _, c := range r.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// The whole path: the start delay, the transaction (which extends the dead-man to T_JUDGE at its tail), `applying`
// cleared, services with V0, the judge, the caches, the report. No reboot is ordered.
func TestApplierPublishesAndReports(t *testing.T) {
	r := newAp(t)
	runApplier(r.deps(), "claim", apOp, 3*time.Second)
	want := "sleep:3s apply extend:3m30s done services:f1 judge refresh report:ok"
	if got := r.got(); got != want {
		t.Fatalf("steps\n got %s\nwant %s", got, want)
	}
}

func TestApplierNoStartDelay(t *testing.T) {
	r := newAp(t)
	runApplier(r.deps(), "settings", apOp, 0)
	if got := r.got(); !strings.HasPrefix(got, "apply ") {
		t.Fatalf("steps: %s", got)
	}
}

// §5.2 failures: anything but Published — `applying` is cleared, the reboot is ordered, nothing is started, judged or
// reported (the next boot reports).
func TestApplierFailureOrdersTheReboot(t *testing.T) {
	for _, out := range []converge.Outcome{converge.OutF0, converge.OutF1, converge.OutF2, converge.Fired} {
		t.Run(string(out), func(t *testing.T) {
			r := newAp(t)
			r.out, r.extendOK = out, out != converge.Fired
			runApplier(r.deps(), "claim", apOp, 0)
			got := r.got()
			if !strings.HasSuffix(got, "done rebootnow") || r.count("services") != 0 || r.count("judge") != 0 ||
				r.count("report") != 0 || r.count("refresh") != 0 {
				t.Fatalf("steps: %s", got)
			}
		})
	}
}

// A11: the judge runs every second until ok, at most 120 s of wall time (each round costs time of its own), and the
// last result is what is reported.
func TestApplierJudgeIsBoundedByWallTime(t *testing.T) {
	r := newAp(t)
	r.judgeRes, r.judgeDur = []string{"failed(radio)"}, 3*time.Second
	start := r.now
	runApplier(r.deps(), "settings", apOp, 0)
	if el := r.now.Sub(start); el < applyJudgeFor || el > applyJudgeFor+5*time.Second {
		t.Fatalf("judged for %s, want about %s", el, applyJudgeFor)
	}
	if n := r.count("judge"); n < 25 || n > 35 {
		t.Fatalf("%d judge rounds in 120 s at 4 s a round", n)
	}
	if !strings.HasSuffix(r.got(), "refresh report:failed(radio)") || r.count("rebootnow") != 0 {
		t.Fatalf("steps end: %s", r.got())
	}
	// ok ends it at once
	r = newAp(t)
	r.judgeRes = []string{"isolated", "isolated", "ok"}
	runApplier(r.deps(), "join", apOp, 0)
	if r.count("judge") != 3 || r.count("sleep:1s") != 2 || !strings.HasSuffix(r.got(), "report:ok") {
		t.Fatalf("steps: %s", r.got())
	}
}

// NT-l (unit half): the report is not written — the dead-man stays armed (no RebootNow here: the Store's timer does
// it), and storage-ro is recorded in RUNDIR as the boot path does.
func TestApplierReportNotWritten(t *testing.T) {
	r := newAp(t)
	r.reportRC = rwrite.ErrStorage
	runApplier(r.deps(), "claim", apOp, 0)
	if r.count("rebootnow") != 0 {
		t.Fatalf("steps: %s", r.got())
	}
	b, err := os.ReadFile(filepath.Join(r.rundir, "sl3-report"))
	if err != nil || string(b) != "boot-a claim ok storage-ro\n" {
		t.Fatalf("sl3-report %q %v", b, err)
	}
	// the dead-man fired first: nothing more to do
	r = newAp(t)
	r.reportRC = rwrite.ErrFired
	runApplier(r.deps(), "claim", apOp, 0)
	if r.count("rebootnow") != 0 {
		t.Fatalf("steps: %s", r.got())
	}
	if _, err := os.Lstat(filepath.Join(r.rundir, "sl3-report")); err == nil {
		t.Fatal("sl3-report written for a refused report")
	}
}

// §5.2: the whole applier is under recover — a panic anywhere clears `applying` and orders the reboot.
func TestApplierPanicOrdersTheReboot(t *testing.T) {
	for _, where := range []string{"apply", "services", "judge", "refresh", "report"} {
		t.Run(where, func(t *testing.T) {
			r := newAp(t)
			r.panicIn = where
			runApplier(r.deps(), "claim", apOp, 0)
			if r.count("done") != 1 || !strings.HasSuffix(r.got(), "rebootnow") {
				t.Fatalf("steps: %s", r.got())
			}
		})
	}
}

// ---- §5.5: the helper starts without an identity while a change of this boot waits ----------------------------------

const (
	psBootA = "0b6c1c9e-1f3a-4c55-9d8e-2a7b3c4d5e6f"
	psBootZ = "1b6c1c9e-1f3a-4c55-9d8e-2a7b3c4d5e6f"
)

func pendingHead(t *testing.T, s *startRig, lo *rstore.LastOp) {
	t.Helper()
	os.Remove(filepath.Join(s.fr.root, "v2", "reset-progress"))
	base, err := rstore.HeadBase(s.fr.root)
	if err != nil {
		t.Fatal(err)
	}
	a := &rstore.Auth{Record: []byte{0xa0}, Root: "!", LastOp: lo}
	if _, err := rstore.Commit(s.fr.root, base, a, &rstore.Cfg{Country: "US", Channel: "28"}); err != nil {
		t.Fatal(err)
	}
}

func TestPendingStartupOrdersTheReboot(t *testing.T) {
	s := newStart(t, "f5")
	defer close(s.stop)
	pendingHead(t, s, &rstore.LastOp{Op: apOp, Kind: "claim", Result: "pending", Gen: 1, CommitBootID: psBootA})
	if !pendingStartup(s.deps(), psBootA) {
		t.Fatal("not scheduled")
	}
	if got := strings.Join(s.order, ","); got != "lock,clear-leftover,mount-ro,unmount,unlock" {
		t.Fatalf("order: %s", got)
	}
	time.Sleep(30 * time.Millisecond)
	if s.reboots.Load() != 0 {
		t.Fatal("rebooted before the delay")
	}
	s.ticks <- time.Now()
	waitUntil(t, "the reboot", func() bool { return s.reboots.Load() == 1 })
}

// E5, the branch without a Store: both reboots fail — a log line, nothing written (last_op stays pending), no third.
func TestPendingStartupGivesUp(t *testing.T) {
	s := newStart(t, "f5")
	defer close(s.stop)
	pendingHead(t, s, &rstore.LastOp{Op: apOp, Kind: "claim", Result: "pending", Gen: 1, CommitBootID: psBootA})
	s.rc = []error{errors.New("rc 1"), errors.New("rc 1")}
	pendingStartup(s.deps(), psBootA)
	for i := 0; i < 3; i++ {
		s.ticks <- time.Now()
	}
	waitUntil(t, "the give-up line", func() bool { return s.logged("giving up") })
	time.Sleep(30 * time.Millisecond)
	if n := s.reboots.Load(); n != 2 {
		t.Fatalf("reboots %d (want 2)", n)
	}
	_, a, _, err := rstore.ReadHead(s.fr.root)
	if err != nil || a.LastOp == nil || a.LastOp.Result != "pending" {
		t.Fatalf("last_op %+v %v", a.LastOp, err)
	}
}

// Nothing is rebooted for a change of another boot (it is waiting for its report), a reported one, no last_op, a
// factory HEAD, or a HEAD that cannot be read.
func TestPendingStartupOnlyForThisBootsPendingChange(t *testing.T) {
	cases := map[string]func(s *startRig){
		"another boot": func(s *startRig) {
			pendingHead(t, s, &rstore.LastOp{Op: apOp, Kind: "claim", Result: "pending", Gen: 1, CommitBootID: psBootZ})
		},
		"reported": func(s *startRig) {
			pendingHead(t, s, &rstore.LastOp{Op: apOp, Kind: "claim", Result: "ok", Gen: 1, CommitBootID: psBootA})
		},
		"no last_op": func(s *startRig) { pendingHead(t, s, nil) },
		"factory":    func(s *startRig) {},
	}
	for name, prep := range cases {
		t.Run(name, func(t *testing.T) {
			s := newStart(t, "f5")
			defer close(s.stop)
			prep(s)
			if pendingStartup(s.deps(), psBootA) {
				t.Fatal("scheduled")
			}
			s.ticks <- time.Now()
			time.Sleep(30 * time.Millisecond)
			if s.reboots.Load() != 0 {
				t.Fatal("rebooted")
			}
		})
	}
	s := newStart(t, "f5")
	defer close(s.stop)
	pendingHead(t, s, &rstore.LastOp{Op: apOp, Kind: "claim", Result: "pending", Gen: 1, CommitBootID: psBootA})
	d := s.deps()
	d.mountRO = func() (func(), error) { return nil, errors.New("no card") }
	if pendingStartup(d, psBootA) {
		t.Fatal("scheduled without reading HEAD")
	}
	if !s.logged("HEAD not read") {
		t.Fatal("no log line")
	}
}
