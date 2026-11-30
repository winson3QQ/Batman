package main

// The S89 helper step (docs/design/255-state-layout.md §5.2 stage 2, §6.1 retry of f5 internal every 60 s, §6.2
// guardian start): trace §1 F1, §2 "出廠不可信" / "p6 壞" / "內部錯誤" (N9), §5 reset-progress (N7), N21.
// Written before the code (TDD, owner 2026-11-30).

import (
	"batman-prov/converge"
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
	retries int
	started []string
}

func deps(code, reason string, r *s89rec) s89Deps {
	return s89Deps{
		verdict:      func() (string, string) { return code, reason },
		resetPending: func() bool { return false },
		p6Mounted:    func() bool { return true },
		crit:         func() bool { return false },
		provState:    func() ([]byte, error) { return nil, fs.ErrNotExist },
		reconverge: func(v rstore.Verdict) error {
			r.reconv = append(r.reconv, v.Code+":"+v.Reason)
			return nil
		},
		retry:     func() (rstore.Verdict, error) { r.retries++; return rstore.Verdict{Code: rstore.Valid}, nil },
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

func TestS89F5InternalRetries(t *testing.T) {
	r := &s89rec{}
	if done := s89Step(deps("f5", "internal", r)); done || r.retries != 1 {
		t.Fatalf("done=%v %+v", done, r)
	}
	// any other F5 is final: no retry, no guardians
	r = &s89rec{}
	if done := s89Step(deps("f5", "broken", r)); !done || r.retries != 0 || len(r.started) != 0 {
		t.Fatalf("f5 broken: done=%v %+v", done, r)
	}
}

func TestS89ValidStartsGuardians(t *testing.T) {
	for _, c := range []string{"valid", "f7"} {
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

// Code review #455 F2 / design §6.1: a converge that wrote no verdict this boot (missing, another boot's, malformed)
// is a failed converge: retried every 60 s like f5 internal.
func TestS89RetriesWhenNoVerdict(t *testing.T) {
	for _, reason := range []string{"no-verdict", "stale", "malformed"} {
		r := &s89rec{}
		if done := s89Step(deps("f5", reason, r)); done || r.retries != 1 {
			t.Fatalf("%s: done=%v %+v", reason, done, r)
		}
	}
}

// Security re-review #455 (B MINOR-5): a verdict without this boot's converged (Boot failed after the verdict) is a
// converge that did not finish: retried like f5 internal, not a boot with every gate closed.
func TestS89RetriesWhenNotConverged(t *testing.T) {
	r := &s89rec{}
	if done := s89Step(deps("f5", "not-converged", r)); done || r.retries != 1 {
		t.Fatalf("done=%v %+v", done, r)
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
	if c, r := nodeS89(rd).verdict(); c != rstore.F5 || r != "not-converged" {
		t.Fatalf("S89 reads %s %s", c, r)
	}
	if c := settledCode(rd)(); c != rstore.F5 {
		t.Fatalf("node R2Verdict reads %s", c)
	}
	if err := os.WriteFile(filepath.Join(rd, "converged"), []byte(bootID()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, _ := nodeS89(rd).verdict(); c != rstore.Valid {
		t.Fatalf("settled S89 reads %s", c)
	}
	if c := settledCode(rd)(); c != rstore.Valid {
		t.Fatalf("settled R2Verdict reads %s", c)
	}
	if nodeS89Env(rd).Services == nil {
		t.Fatal("S89 converge env without Services: services would not follow a re-converge")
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
		func(n, a string) { acts = append(acts, n+":"+a) }, func() { acts = append(acts, "wifi:reload") })
	// security re-review #455 (B MINOR-6): the radios follow the re-converged wireless first (no hostapd left on an
	// old key, no valid node waiting for a reboot to come on the air)
	want := "wifi:reload,dropbear:start,uhttpd:stop,rpcd:stop,dockerd:stop,batman-payload-ots:stop"
	if strings.Join(acts, ",") != want {
		t.Fatalf("got %v want %s", acts, want)
	}
}

func TestS89NothingElse(t *testing.T) {
	for _, c := range []string{"f1", "f5", "malformed"} {
		r := &s89rec{}
		if done := s89Step(deps(c, "x", r)); !done || len(r.reconv) != 0 || len(r.started) != 0 || r.retries != 0 {
			t.Fatalf("%s: %+v", c, r)
		}
	}
}

// stage 2 failing to re-converge is not "done": the next tick tries again
func TestS89ReconvergeFailureRetries(t *testing.T) {
	r := &s89rec{}
	d := deps("factory-pending", "", r)
	d.reconverge = func(rstore.Verdict) error { return errors.New("uci") }
	if s89Step(d) {
		t.Fatal("done after a failed re-converge")
	}
}

// Security re-review r3 (#455 B MINOR-5): a failed lock-down takes the wireless down; otherwise it is reloaded.
func TestWifiActionAfterLockDown(t *testing.T) {
	if wifiAction(true) != "reload" || wifiAction(false) != "down" {
		t.Fatalf("wifiAction: keys applied -> %s, lock-down failed -> %s", wifiAction(true), wifiAction(false))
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

// Security re-review r3 (#455 A m4): a converge retry that keeps failing for the same lasting cause backs off (60 s
// doubling to an hour) instead of re-applying and locking down the overlay every minute; once the verdict is not a
// retried one, rounds are 60 s again.
func TestS89BacksOffAPersistentFailure(t *testing.T) {
	var waits []time.Duration
	code, reason := rstore.F5, converge.ReasonInternal
	d := s89Deps{
		verdict: func() (string, string) { return code, reason },
		retry: func() (rstore.Verdict, error) {
			return rstore.Verdict{Code: rstore.F5, Reason: converge.ReasonInternal}, nil
		},
		log:          func(string, ...any) {},
		resetPending: func() bool { return false }, p6Mounted: func() bool { return false }, crit: func() bool { return false },
		provState: func() ([]byte, error) { return nil, os.ErrNotExist },
		guardians: func(string) []string { return nil },
	}
	runS89Loop(d, func(w time.Duration) {
		waits = append(waits, w)
		switch len(waits) {
		case 9:
			code, reason = rstore.FactoryPending, "" // stage 2 pending (p6 not mounted): plain rounds
		case 11:
			code, reason = rstore.Valid, ""
		}
	})
	want := []time.Duration{60, 120, 240, 480, 960, 1920, 3600, 3600, 3600, 60, 60}
	if len(waits) != len(want) {
		t.Fatalf("waits %v", waits)
	}
	for i := range want {
		if waits[i] != want[i]*time.Second {
			t.Fatalf("waits %v, want %v (s)", waits, want)
		}
	}
}
