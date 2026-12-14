package node

// #255 runtime apply, the handler (docs/design/255-radio-owner-design-v3.md §5.1 H2–H4, §3 reply key 8, §4b): an
// open / change is committed with the reboot armed as the applier's dead-man and handed to the applier; the reply says
// how long the apply may take instead of when the node reboots; while it is being applied every state-changing verb
// answers EBusy. When the helper cannot apply at runtime (H2) the verb does exactly what it does today.
// Trace (255-radio-owner-trace.md): D1–D3, C-rows of reply key 8, F-rows "× 關類". Written before the code.

import (
	"sync"
	"testing"
	"time"

	"batman-prov/cbor"
)

// armed records the waits the rigs' stores ask for (rRig / rRigClaimed: Env.After).
var armed armedLog

type armedLog struct {
	mu sync.Mutex
	d  []time.Duration
}

func (a *armedLog) note(d time.Duration) { a.mu.Lock(); a.d = append(a.d, d); a.mu.Unlock() }
func (a *armedLog) reset()               { a.mu.Lock(); a.d = nil; a.mu.Unlock() }
func (a *armedLog) has(d time.Duration) bool {
	deadline := time.Now().Add(time.Second)
	for {
		a.mu.Lock()
		for _, x := range a.d {
			if x == d {
				a.mu.Unlock()
				return true
			}
		}
		a.mu.Unlock()
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type applierCall struct {
	kind  string
	op    []byte
	delay time.Duration
}

// runtimeOn makes the node's helper able to apply at runtime and records what the applier is given.
func runtimeOn(r *rig) *[]applierCall {
	var calls []applierCall
	r.n.r.Runtime = func() bool { return true }
	r.n.r.Applier = func(kind string, op []byte, d time.Duration) {
		calls = append(calls, applierCall{kind, append([]byte(nil), op...), d})
	}
	return &calls
}

// H3 / H4 for the claim: committed pending, the reboot armed at start delay + T_WIN, the applier started with the op
// and the start delay, the reply with key 8 and without key 5.
func TestRuntimeClaim(t *testing.T) {
	armed.reset()
	r, rs := rRig(t)
	calls := runtimeOn(r)
	c, res := r.claim()
	if c != OK {
		t.Fatalf("claim code %d", c)
	}
	if _, has5 := res.Get(5); has5 {
		t.Fatal("a runtime reply carries reboot_in_s (key 5)")
	}
	if val(res, 8) != uint64(333) || val(res, 6) != uint64(150) || len(val(res, 3).(string)) != 24 {
		t.Fatalf("reply: 8=%v 6=%v", val(res, 8), val(res, 6))
	}
	op := val(res, 4).([]byte)
	if len(*calls) != 1 || (*calls)[0].kind != "claim" || string((*calls)[0].op) != string(op) || (*calls)[0].delay != 3*time.Second {
		t.Fatalf("applier calls %+v", *calls)
	}
	if !armed.has(123 * time.Second) {
		t.Fatalf("the reboot was not armed at 123 s: %v", armed.d)
	}
	if _, a, _ := rs.head(t); a == nil || a.LastOp == nil || a.LastOp.Result != "pending" || string(a.LastOp.Op) != string(op) {
		t.Fatal("last_op is not this claim, pending")
	}
	if !r.n.Applying() {
		t.Fatal("applying is not set")
	}
}

// H2: without a helper that can apply at runtime — or when it says no — the claim is today's: key 5, no key 8, no
// applier, the store's own delay.
func TestRuntimeOffIsTodaysReboot(t *testing.T) {
	for name, set := range map[string]func(r *rig, calls *int){
		"not wired": func(r *rig, calls *int) {},
		"helper says no": func(r *rig, calls *int) {
			r.n.r.Runtime = func() bool { return false }
			r.n.r.Applier = func(string, []byte, time.Duration) { *calls++ }
		},
		"no applier": func(r *rig, calls *int) { r.n.r.Runtime = func() bool { return true } },
	} {
		t.Run(name, func(t *testing.T) {
			armed.reset()
			r, rs := rRig(t)
			calls := 0
			set(r, &calls)
			c, res := r.claim()
			if c != OK {
				t.Fatalf("claim code %d", c)
			}
			if _, has8 := res.Get(8); has8 || val(res, 5) == nil || calls != 0 || r.n.Applying() {
				t.Fatalf("reply %v, applier calls %d, applying %v", res, calls, r.n.Applying())
			}
			if armed.has(123 * time.Second) {
				t.Fatal("armed with the runtime window in reboot mode")
			}
			deadline := time.Now().Add(2 * time.Second)
			for rs.reboots.Load() == 0 && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			if rs.reboots.Load() != 1 {
				t.Fatalf("reboots %d", rs.reboots.Load())
			}
		})
	}
}

// The other opens go through the one commit point: settings.
func TestRuntimeSettings(t *testing.T) {
	armed.reset()
	r, s := rRigClaimed(t)
	calls := runtimeOn(r)
	c, res := r.op("settings.set", "settings/set", cbor.M(2, "TW"), r.owner)
	if c != OK {
		t.Fatalf("settings: %d", c)
	}
	if _, has5 := res.Get(5); has5 || val(res, 8) != uint64(333) || val(res, 6) != uint64(150) {
		t.Fatalf("reply %v", res)
	}
	if len(*calls) != 1 || (*calls)[0].kind != "settings" || (*calls)[0].delay != 3*time.Second || !armed.has(123*time.Second) {
		t.Fatalf("applier calls %+v armed %v", *calls, armed.d)
	}
	if _, a, cf, _ := s.head(t); cf.Country != "TW" || a.LastOp == nil || a.LastOp.Result != "pending" {
		t.Fatalf("R: %+v %+v", cf, a.LastOp)
	}
}

// A commit that is refused starts nothing.
func TestRuntimeRefusedCommitStartsNothing(t *testing.T) {
	r, s := rRigClaimed(t)
	calls := runtimeOn(r)
	s.planErr = errString("does not plan")
	if c, _ := r.op("settings.set", "settings/set", cbor.M(2, "TW"), r.owner); c != EState {
		t.Fatalf("code %d", c)
	}
	if len(*calls) != 0 || r.n.Applying() {
		t.Fatalf("applier calls %d applying %v", len(*calls), r.n.Applying())
	}
}

type errString string

func (e errString) Error() string { return string(e) }

// §4b / H4: while a change is being applied every state-changing verb — the closes too — answers EBusy, before the
// verdict gate (the window reads as f5 there); reads go on; when the applier is done the close is taken.
func TestRuntimeApplyingRefusesStateChanges(t *testing.T) {
	r, _ := rRigClaimed(t)
	runtimeOn(r)
	if c, _ := r.op("settings.set", "settings/set", cbor.M(2, "TW"), r.owner); c != OK {
		t.Fatal("settings")
	}
	// before the window opens the verdict is still valid: the answer is already "wait"
	if c, _ := r.op("silence.enter", "silence/enter", nil, r.owner); c != EBusy {
		t.Fatalf("silence.enter before the window: %d (want EBusy %d)", c, EBusy)
	}
	r.n.R2Verdict = func() string { return "f5" } // the window: `converged` is absent
	// time.set carries a well-formed body (key 1 = ms) so that only the window can refuse it (#255 ⑦ 校時: the App
	// resends a set_time that met EBusy — 6c89 2026-12-14, code 7 twice then OK)
	for verb, body := range map[string]struct {
		typ string
		a   cbor.Map
	}{"silence.enter": {"silence/enter", nil}, "settings.set": {"settings/set", nil},
		"network.leave": {"network/leave", nil}, "time.set": {"time/set", cbor.M(1, uint64(1800000000000))}} {
		if c, _ := r.op(verb, body.typ, body.a, r.owner); c != EBusy {
			t.Fatalf("%s while applying: %d (want EBusy %d)", verb, c, EBusy)
		}
	}
	if c, _ := r.call("claim.replay", cbor.M(1, r.h)); c != EBusy {
		t.Fatalf("claim.replay while applying: %d", c)
	}
	if c, _ := r.call("info.counter", nil); c != OK {
		t.Fatalf("a read while applying: %d", c)
	}
	r.n.ApplyDone()
	r.n.R2Verdict = func() string { return "valid" }
	if r.n.Applying() {
		t.Fatal("applying after ApplyDone")
	}
	if c, _ := r.op("silence.enter", "silence/enter", nil, r.owner); c != OK {
		t.Fatalf("silence.enter after the apply: %d", c)
	}
}

// §3: apply_max_s = start delay + T_WIN + T_JUDGE; the switch keeps its 20 s.
func TestRuntimeTimes(t *testing.T) {
	for kind, want := range map[string][3]time.Duration{
		"claim":        {3 * time.Second, 123 * time.Second, 333 * time.Second},
		"settings":     {3 * time.Second, 123 * time.Second, 333 * time.Second},
		"join":         {3 * time.Second, 123 * time.Second, 333 * time.Second},
		"silence-exit": {3 * time.Second, 123 * time.Second, 333 * time.Second},
		"switch":       {20 * time.Second, 140 * time.Second, 350 * time.Second},
	} {
		own := time.Duration(0)
		if kind == "switch" {
			own = switchDelay
		}
		start, arm, max := applyTimes(own)
		if start != want[0] || arm != want[1] || max != want[2] {
			t.Fatalf("%s: start %s arm %s max %s", kind, start, arm, max)
		}
	}
}

// The helper wires the runtime apply after R is open (SetRApply), and A12's re-read reaches the settings source.
func TestRuntimeWiring(t *testing.T) {
	r, _ := rRigClaimed(t)
	started := 0
	r.n.SetRApply(func() bool { return true }, func(string, []byte, time.Duration) { started++ })
	if c, res := r.op("settings.set", "settings/set", cbor.M(2, "TW"), r.owner); c != OK || val(res, 8) == nil || started != 1 {
		t.Fatalf("settings through SetRApply: %d %v started %d", c, res, started)
	}
	reads := 0
	r.n.SetSettingsSource(func() (Settings, error) { reads++; return Settings{Country: "TW"}, nil })
	r.n.RereadCaches()
	if reads != 1 {
		t.Fatalf("the settings source was read %d times by RereadCaches", reads)
	}
}
