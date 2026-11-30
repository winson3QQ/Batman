package main

// The S89 helper step (docs/design/255-state-layout.md §5.2 stage 2, §6.1 retry of f5 internal every 60 s, §6.2
// guardian start): trace §1 F1, §2 "出廠不可信" / "p6 壞" / "內部錯誤" (N9), §5 reset-progress (N7), N21.
// Written before the code (TDD, owner 2026-11-30).

import (
	"errors"
	"io/fs"
	"strings"
	"testing"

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

// Security review #455 S4 / S6: the gate decides (one table, gate.sh); refused -> stop, allowed and enabled ->
// start, allowed but not enabled -> nothing. Guardians follow the same rule.
func TestApplyServices(t *testing.T) {
	var acts []string
	allowed := map[string]bool{"dropbear": true, "openmanetd": true}
	enabled := map[string]bool{"dropbear": true, "uhttpd": true, "rpcd": true, "dockerd": true, "batman-payload-ots": true}
	applyServices([]string{"dropbear", "uhttpd", "rpcd", "openmanetd", "dockerd", "batman-payload-ots"},
		func(n string) bool { return allowed[n] }, func(n string) bool { return enabled[n] },
		func(n, a string) { acts = append(acts, n+":"+a) })
	want := "dropbear:start,uhttpd:stop,rpcd:stop,dockerd:stop,batman-payload-ots:stop"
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
