package main

// The S89 helper step (docs/design/255-state-layout.md §5.2 stage 2, §6.1 retry of f5 internal every 60 s, §6.2
// guardian start): trace §1 F1, §2 "出廠不可信" / "p6 壞" / "內部錯誤" (N9), §5 reset-progress (N7), N21.
// Written before the code (TDD, owner 2026-11-30).

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"batman-prov/rstore"
)

type s89rec struct {
	reconv  []string
	started []string
}

func deps(code, reason string, r *s89rec) s89Deps {
	return s89Deps{
		verdict:      func() (string, string) { return code, reason },
		resetPending: func() bool { return false },
		p6Mounted:    func() bool { return true },
		crit:         func() bool { return false },
		provState:    func() ([]byte, error) { return nil, fs.ErrNotExist },
		setVerdict: func(v rstore.Verdict) error {
			r.reconv = append(r.reconv, v.Code+":"+v.Reason)
			return nil
		},
		guardians: func(c string) []string { return []string{"batman-payload-ots"} },
		start:     func(n string) error { r.started = append(r.started, n); return nil },
		log:       func(string, ...any) {},
	}
}

func TestS89PendingToF1(t *testing.T) {
	r := &s89rec{}
	if done := s89Step(deps("factory-pending", "", r)); done {
		t.Fatal("must look again after re-converging")
	}
	if strings.Join(r.reconv, ",") != "f1:" || len(r.started) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestS89PendingToF5Untrusted(t *testing.T) {
	r := &s89rec{}
	d := deps("factory-pending", "", r)
	d.provState = func() ([]byte, error) { return []byte("b helper claimed claimed - 0\n"), nil }
	s89Step(d)
	if strings.Join(r.reconv, ",") != "f5:factory-untrusted" {
		t.Fatalf("%+v", r)
	}
}

func TestS89PendingWaits(t *testing.T) {
	for name, mod := range map[string]func(*s89Deps){
		"p6 not mounted": func(d *s89Deps) { d.p6Mounted = func() bool { return false } },
		"reset pending":  func(d *s89Deps) { d.resetPending = func() bool { return true } },
	} {
		r := &s89rec{}
		d := deps("factory-pending", "", r)
		mod(&d)
		if done := s89Step(d); done || len(r.reconv) != 0 || len(r.started) != 0 {
			t.Fatalf("%s: done=%v %+v", name, done, r)
		}
	}
}

// SL-2 re-freeze 2026-12-01 (design §6.1): no runtime retry of a failed converge — the node stays locked this boot;
// joinwatch's automatic reboot (bounded) brings the next S11. Any f5, and a converge that wrote no usable verdict this
// boot, is final for S89: nothing re-applied, no guardians.
func TestS89NoRuntimeRetry(t *testing.T) {
	for _, reason := range []string{"internal", "broken", "no-verdict", "stale", "malformed", "not-converged"} {
		r := &s89rec{}
		if done := s89Step(deps("f5", reason, r)); !done || len(r.reconv) != 0 || len(r.started) != 0 {
			t.Fatalf("f5 %s: done=%v %+v", reason, done, r)
		}
	}
}

func TestS89ValidStartsGuardians(t *testing.T) {
	for _, c := range []string{"valid"} {
		r := &s89rec{}
		if done := s89Step(deps(c, "", r)); !done || strings.Join(r.started, ",") != "batman-payload-ots" {
			t.Fatalf("%s: done=%v %+v", c, done, r)
		}
	}
	// a guardian that fails to start is logged, the step still ends
	r := &s89rec{}
	d := deps("valid", "", r)
	d.start = func(string) error { return errors.New("gate refused") }
	if !s89Step(d) {
		t.Fatal("a failed guardian start must not loop forever")
	}
}

// Wiring (security re-review #455 A m2 / B MINOR-4): what the node's S89 and the node's state-change gate read is
// the SETTLED verdict — this boot's verdict without this boot's converged reads f5 not-converged — and the S89
// converge env makes the services follow (Services wired).
func TestNodeWiringReadsSettled(t *testing.T) {
	rd := t.TempDir()
	if err := os.Chmod(rd, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rd, "verdict"), []byte("v1 "+bootID()+" valid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, r := nodeS89(rd, newIdentityGate()).verdict(); c != rstore.F5 || r != "not-converged" {
		t.Fatalf("S89 reads %s %s", c, r)
	}
	if c := settledCode(rd)(); c != rstore.F5 {
		t.Fatalf("node R2Verdict reads %s", c)
	}
	if err := os.WriteFile(filepath.Join(rd, "converged"), []byte(bootID()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, _ := nodeS89(rd, newIdentityGate()).verdict(); c != rstore.Valid {
		t.Fatalf("settled S89 reads %s", c)
	}
	if c := settledCode(rd)(); c != rstore.Valid {
		t.Fatalf("settled R2Verdict reads %s", c)
	}
	if nodeS89Env(rd).Services == nil {
		t.Fatal("S89 converge env without Services: services would not follow a verdict change")
	}
}

// Security review #455 S4 / S6: the gate decides (one table, gate.sh); refused -> stop, allowed and enabled ->
// start, allowed but not enabled -> nothing. Guardians follow the same rule.
func TestApplyServices(t *testing.T) {
	var acts []string
	allowed := map[string]bool{"dropbear": true, "openmanetd": true}
	enabled := map[string]bool{"dropbear": true, "uhttpd": true, "rpcd": true, "dockerd": true, "batman-payload-ots": true}
	applyServices([]string{"dropbear", "uhttpd", "rpcd", "openmanetd", "dockerd", "batman-payload-ots"},
		func(n string) bool { return allowed[n] }, func(n string) bool { return enabled[n] },
		func(n, a string) { acts = append(acts, n+":"+a) })
	// SL-2 re-freeze 2026-12-01: the runtime never touches the wireless (no reload / down); only the gated services
	want := "dropbear:start,uhttpd:stop,rpcd:stop,dockerd:stop,batman-payload-ots:stop"
	if strings.Join(acts, ",") != want {
		t.Fatalf("got %v want %s", acts, want)
	}
}

func TestS89NothingElse(t *testing.T) {
	for _, c := range []string{"f1", "f5", "malformed"} {
		r := &s89rec{}
		if done := s89Step(deps(c, "x", r)); !done || len(r.reconv) != 0 || len(r.started) != 0 {
			t.Fatalf("%s: %+v", c, r)
		}
	}
}

// stage 2 failing to re-converge is not "done": the next tick tries again
func TestS89ReconvergeFailureRetries(t *testing.T) {
	r := &s89rec{}
	d := deps("factory-pending", "", r)
	d.setVerdict = func(rstore.Verdict) error { return errors.New("rundir") }
	if s89Step(d) {
		t.Fatal("done after a failed verdict change")
	}
}

// Security re-review r3 (#455 A m2): the services S89 starts or stops are decided by gate.sh — not by the helper. A
// gate that refuses a service makes gateAllows refuse it; a gate that cannot be read refuses everything.
func TestGateAllowsAsksTheGate(t *testing.T) {
	old := gateScript
	defer func() { gateScript = old }()
	gateScript = filepath.Join(t.TempDir(), "gate.sh")
	if err := os.WriteFile(gateScript, []byte("batman_gate() { [ \"$1\" = dropbear ]; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !gateAllows("dropbear") || gateAllows("uhttpd") {
		t.Fatalf("gate allows dropbear=%v uhttpd=%v, want true false", gateAllows("dropbear"), gateAllows("uhttpd"))
	}
	gateScript = filepath.Join(t.TempDir(), "missing.sh")
	if gateAllows("dropbear") {
		t.Fatal("an unreadable gate allowed a service")
	}
}

// Security re-review r3 (#455 B MINOR-6): the file node's live identity is read from p5 like every other p5 file —
// a symlink there is not followed.
func TestFileNodeIDSafeRead(t *testing.T) {
	root := t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "v2", "identity"), 0o700))
	outside := filepath.Join(t.TempDir(), "id")
	must(os.WriteFile(outside, []byte("someone-else\n"), 0o600))
	must(os.Symlink(outside, filepath.Join(root, "v2", "identity", "node_id")))
	if id, err := fileNodeID(root)(); err == nil {
		t.Fatalf("node_id symlink followed: %q", id)
	}
}

// The S89 loop: one round every 60 s while stage 2 waits, then done (no backoff any more: nothing is retried).
func TestS89LoopFixedInterval(t *testing.T) {
	var waits []time.Duration
	code := rstore.FactoryPending
	r := &s89rec{}
	d := deps(code, "", r)
	d.p6Mounted = func() bool { return false }
	d.verdict = func() (string, string) { return code, "" }
	runS89Loop(d, func(w time.Duration) {
		waits = append(waits, w)
		if len(waits) == 2 {
			code = rstore.Valid
		}
	})
	if len(waits) != 2 || waits[0] != time.Minute || waits[1] != time.Minute {
		t.Fatalf("waits %v", waits)
	}
}

// #255 chip backend §3.3 "判定在執行期只有一個寫者" (trace T24, T30): the helper only raises a flag; this loop turns
// it into f5 identity, once, and then stops — no later round makes it f1 again.
func TestS89AppliesIdentityFlag(t *testing.T) {
	for _, code := range []string{"f1", rstore.FactoryPending} {
		r := &s89rec{}
		d := deps(code, "", r)
		d.identityFlag = func() bool { return true }
		if done := s89Step(d); !done {
			t.Fatalf("%s: the loop goes on after the flag was applied", code)
		}
		if strings.Join(r.reconv, ",") != "f5:identity" || len(r.started) != 0 {
			t.Fatalf("%s: %+v", code, r)
		}
	}
	// a verdict that is not f1 / pending is not touched (valid -> f5 is not a move SetVerdict allows; f5 stays)
	for _, code := range []string{rstore.Valid, rstore.F5} {
		r := &s89rec{}
		d := deps(code, "identity-lost", r)
		d.identityFlag = func() bool { return true }
		if done := s89Step(d); !done || len(r.reconv) != 0 || len(r.started) != 0 {
			t.Fatalf("%s: done %v, %+v", code, done, r)
		}
	}
	// the change fails (p5 busy): tried again at the next round, never dropped
	r := &s89rec{}
	d := deps("f1", "", r)
	d.identityFlag = func() bool { return true }
	fails := 1
	d.setVerdict = func(v rstore.Verdict) error {
		if fails > 0 {
			fails--
			return errors.New("busy")
		}
		r.reconv = append(r.reconv, v.Code+":"+v.Reason)
		return nil
	}
	rounds := 0
	runS89Loop(d, func(time.Duration) { rounds++ })
	if rounds != 1 || strings.Join(r.reconv, ",") != "f5:identity" {
		t.Fatalf("rounds %d, %+v", rounds, r)
	}
	// no flag: the rules are the old ones (control)
	r = &s89rec{}
	d = deps(rstore.FactoryPending, "", r)
	d.identityFlag = func() bool { return false }
	s89Step(d)
	if strings.Join(r.reconv, ",") != "f1:" {
		t.Fatalf("without the flag: %+v", r)
	}
}

// The helper may decide after the loop has finished its own work (reading the chip takes up to a minute while stage
// 2 is done in the first round): the loop waits for the decision and still applies the flag. Negative control:
// without the wait the verdict below stays f1 on a card that belongs to another chip.
func TestS89WaitsForTheIdentityDecision(t *testing.T) {
	code := rstore.FactoryPending
	r := &s89rec{}
	d := deps(code, "", r)
	d.verdict = func() (string, string) { return code, "" }
	d.setVerdict = func(v rstore.Verdict) error {
		r.reconv = append(r.reconv, v.Code+":"+v.Reason)
		code = v.Code
		return nil
	}
	gate := newIdentityGate()
	d.identityFlag, d.identityWait = gate.flagged, gate.wait
	finished := make(chan struct{})
	go func() { runS89Loop(d, func(time.Duration) {}); close(finished) }()
	select {
	case <-finished:
		t.Fatal("the loop ended before the helper decided")
	case <-time.After(100 * time.Millisecond):
	}
	gate.flag()
	gate.done()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("the loop did not end after the decision")
	}
	if strings.Join(r.reconv, ",") != "f1:,f5:identity" {
		t.Fatalf("verdict changes %v, want f1 then f5 identity", r.reconv)
	}
	// decided without the flag (every file image, and a chip image that serves): the loop just ends
	r2 := &s89rec{}
	d2 := deps(rstore.Valid, "", r2)
	g2 := newIdentityGate()
	d2.identityFlag, d2.identityWait = g2.flagged, g2.wait
	g2.done()
	runS89Loop(d2, func(time.Duration) { t.Fatal("waited") })
	if len(r2.reconv) != 0 || len(r2.started) != 1 {
		t.Fatalf("%+v", r2)
	}
}
