package converge

// #255 runtime apply (docs/design/255-radio-owner-design-v3.md §5.2 A1–A9, §5.3) — the transaction that applies a
// committed generation without a reboot: the boot's own steps run again, and the verdict is loosened only at its tail,
// after it has verified from stored values what it is about to publish. Every failure leaves the gate closed
// (`converged` absent) for the reboot the Store has armed. Also §5.3's two refusals: SetVerdict while `converged` is
// absent, and a second Boot in a boot that already has a verdict.
// Trace (255-radio-owner-trace.md): D5–D10, the unit halves of NT-b / NT-c, C-rows of verdict / converged / seal.
// Written before the code.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"batman-prov/rstore"
)

var rtOp = []byte("0123456789abcdef0123456789abcdef")

// workCopy is a stage 1 that gives valid and fills work with a generation whose last_op is lo.
func workCopy(t *testing.T, gen uint64, lo *rstore.LastOp) func(context.Context, string, string) (rstore.Verdict, error) {
	return func(_ context.Context, _, work string) (rstore.Verdict, error) {
		a := &rstore.Auth{Record: []byte{0xa0}, Root: "!", LastOp: lo}
		c := &rstore.Cfg{Country: "US", Channel: "42"}
		ab, err := a.Encode()
		if err != nil {
			t.Error(err)
		}
		cb, err := c.Encode()
		if err != nil {
			t.Error(err)
		}
		for n, b := range map[string][]byte{"auth.cbor": ab, "cfg.cbor": cb, "gen": []byte("1\n")} {
			if err := os.WriteFile(filepath.Join(work, n), b, 0o600); err != nil {
				t.Error(err)
			}
		}
		return rstore.Verdict{Code: rstore.Valid, Gen: gen}, nil
	}
}

func pendingOp() *rstore.LastOp {
	return &rstore.LastOp{Op: rtOp, Kind: "claim", Result: "pending", Gen: 2, CommitBootID: bid}
}

type rtRig struct {
	t    *testing.T
	rd   string
	r    *rec
	e    Env
	rt   Runtime
	hash string
	// what the radio step of a test changes: read by the fakes when they are called, not when Apply was called
	verifyErr, stagedErr error
	verifyDo             func()
	files                map[string]string // what the F1 lock wrote
}

// newRT boots a node to start (f1: factory-pending then stage 2's f1; valid: a claimed generation) and wires a
// runtime transaction whose every step succeeds.
func newRT(t *testing.T, start string) *rtRig {
	t.Helper()
	g := &rtRig{t: t, rd: rundir(t), r: &rec{}, hash: "aa11"}
	first := fixed(rstore.Verdict{Code: rstore.FactoryPending})
	if start == rstore.Valid {
		first = workCopy(t, 1, nil)
	}
	g.e = verifiedEnv(t, g.rd, g.r, first)
	g.e.WirelessHash = func() (string, error) { return g.hash, nil }
	record := g.e.Verify
	g.e.Verify = func(v rstore.Verdict) error {
		record(v)
		if g.verifyDo != nil {
			g.verifyDo()
		}
		return g.verifyErr
	}
	if _, err := Boot(g.e); err != nil {
		t.Fatal(err)
	}
	if start == F1 {
		if err := SetVerdict(g.e, rstore.Verdict{Code: F1}); err != nil {
			t.Fatal(err)
		}
	}
	if c, _ := ReadSettled(g.rd, bid); c != start {
		t.Fatalf("start verdict %s, want %s", c, start)
	}
	g.r.calls = nil
	g.e.Stage1 = func(ctx context.Context, root, work string) (rstore.Verdict, error) {
		g.r.calls = append(g.r.calls, "stage1")
		return workCopy(t, 2, pendingOp())(ctx, root, work)
	}
	step := func(name string) func() error {
		return func() error { g.r.calls = append(g.r.calls, name); return nil }
	}
	g.rt = Runtime{
		Op:       rtOp,
		Settle:   step("settle"),
		Identity: step("identity"),
		Lock: func() (func(), error) {
			g.r.calls = append(g.r.calls, "lock")
			return func() { g.r.calls = append(g.r.calls, "unlock") }, nil
		},
		Staged:    func() error { g.r.calls = append(g.r.calls, "staged"); return g.stagedErr },
		LockFiles: step("lockfiles"),
		Radio:     step("radio"),
		Extend:    func() bool { g.r.calls = append(g.r.calls, "extend"); return true },
	}
	return g
}

func (g *rtRig) has(name string) bool {
	_, err := os.Lstat(filepath.Join(g.rd, name))
	return err == nil
}

func (g *rtRig) verdict() string {
	c, r := ReadVerdict(g.rd, bid)
	return strings.TrimSpace(c + " " + r)
}

func (g *rtRig) calls() string { return strings.Join(g.r.calls, " ") }

func (g *rtRig) called(name string) bool {
	for _, c := range g.r.calls {
		if c == name || strings.HasPrefix(c, name+":") {
			return true
		}
	}
	return false
}

// closed: the failure left the gate closed and the verdict where it was.
func (g *rtRig) closed(out Outcome, want Outcome, v0 string) {
	g.t.Helper()
	if out != want {
		g.t.Fatalf("outcome %s, want %s (calls: %s)", out, want, g.calls())
	}
	if g.has("converged") {
		g.t.Fatalf("%s left `converged` present", out)
	}
	if got := g.verdict(); got != v0 {
		g.t.Fatalf("%s changed the verdict: %s (was %s)", out, got, v0)
	}
	if c, why := ReadSettled(g.rd, bid); c != rstore.F5 || why != ReasonNotConverged {
		g.t.Fatalf("readers see %s %s, want f5 not-converged", c, why)
	}
	if g.called("extend") && out != Fired {
		g.t.Fatalf("%s extended the dead-man", out)
	}
}

// A1–A9 in order, from both allowed starts; what each step may see; the published state.
func TestRuntimePublishes(t *testing.T) {
	for _, start := range []string{F1, rstore.Valid} {
		t.Run(start, func(t *testing.T) {
			g := newRT(t, start)
			g.e.Keys = func(v rstore.Verdict) error {
				g.r.calls = append(g.r.calls, "keys:"+v.Code)
				if g.has("converged") || g.has(VerifiedFile) {
					t.Error("keys written while `converged` or the seal was present")
				}
				a, _, err := rstore.LoadWork(filepath.Join(g.rd, WorkDir))
				if err != nil || a.LastOp == nil || string(a.LastOp.Op) != string(rtOp) {
					t.Errorf("keys did not see the new working copy: %v", err)
				}
				return nil
			}
			g.rt.Radio = func() error {
				g.r.calls = append(g.r.calls, "radio")
				if g.has("converged") || !g.has(VerifiedFile) || g.verdict() != start {
					t.Errorf("radio step: converged %v seal %v verdict %s", g.has("converged"), g.has(VerifiedFile), g.verdict())
				}
				return nil
			}
			g.rt.Extend = func() bool {
				g.r.calls = append(g.r.calls, "extend")
				if g.has("converged") || g.verdict() != start {
					t.Error("the dead-man was extended after the verdict was published")
				}
				return true
			}
			out := Apply(g.e, g.rt)
			if out != Published {
				t.Fatalf("outcome %s (calls: %s)", out, g.calls())
			}
			want := "settle identity lock mount stage1 umount unlock staged keys:valid verify:valid: radio staged verify:valid: extend"
			if got := g.calls(); got != want {
				t.Fatalf("steps\n got %s\nwant %s", got, want)
			}
			if c, _ := ReadSettled(g.rd, bid); c != rstore.Valid {
				t.Fatalf("settled verdict %s", c)
			}
			if got := readf(t, filepath.Join(g.rd, VerifiedFile)); got != bid+" aa11\n" {
				t.Fatalf("seal %q", got)
			}
			if names := ls(g.rd); names != "converged r verdict wireless-verified" {
				t.Fatalf("RUNDIR [%s]", names)
			}
		})
	}
}

// §5.3: only f1 → valid and valid → valid. Any other start, or a boot that is not settled, changes nothing (OutF0).
func TestRuntimeRefusedStarts(t *testing.T) {
	for name, prep := range map[string]func(g *rtRig){
		"factory-pending": func(g *rtRig) { writeVerdict(g.e, rstore.Verdict{Code: rstore.FactoryPending}) },
		"f5":              func(g *rtRig) { writeVerdict(g.e, rstore.Verdict{Code: rstore.F5, Reason: "broken"}) },
		"no verdict":      func(g *rtRig) { os.Remove(filepath.Join(g.rd, "verdict")) },
		"another boot":    func(g *rtRig) { os.WriteFile(filepath.Join(g.rd, "verdict"), []byte("v1 other f1\n"), 0o600) },
		"not converged":   func(g *rtRig) { os.Remove(filepath.Join(g.rd, "converged")) },
	} {
		t.Run(name, func(t *testing.T) {
			g := newRT(t, F1)
			prep(g)
			before := ls(g.rd) + "|" + g.verdict()
			if out := Apply(g.e, g.rt); out != OutF0 {
				t.Fatalf("outcome %s", out)
			}
			if got := g.calls(); got != "" {
				t.Fatalf("steps ran: %s", got)
			}
			if after := ls(g.rd) + "|" + g.verdict(); after != before {
				t.Fatalf("RUNDIR changed: %s -> %s", before, after)
			}
		})
	}
}

// A2 / A3 fail before the window opens: OutF0, `converged` and the seal stay, nothing was read or written.
func TestRuntimeFailsBeforeTheWindow(t *testing.T) {
	for _, step := range []string{"settle", "identity"} {
		t.Run(step, func(t *testing.T) {
			g := newRT(t, rstore.Valid)
			fail := func() error { g.r.calls = append(g.r.calls, step); return errors.New("no") }
			if step == "settle" {
				g.rt.Settle = fail
			} else {
				g.rt.Identity = fail
			}
			if out := Apply(g.e, g.rt); out != OutF0 {
				t.Fatalf("outcome %s", out)
			}
			if !g.has("converged") || !g.has(VerifiedFile) || g.called("stage1") || g.called("keys") {
				t.Fatalf("the window opened: converged %v seal %v calls %s", g.has("converged"), g.has(VerifiedFile), g.calls())
			}
			if c, _ := ReadSettled(g.rd, bid); c != rstore.Valid {
				t.Fatalf("settled verdict %s", c)
			}
		})
	}
}

// A5: stage 1 runs once, under the helper's lock; anything but a valid generation that contains this op is F1 — the
// access files are locked, the old working copy stays, no key is written, the seal is gone.
func TestRuntimeStage1Failures(t *testing.T) {
	cases := map[string]func(g *rtRig){
		"identity mismatch": func(g *rtRig) { g.e.Stage1 = fixed(rstore.Verdict{Code: rstore.F5, Reason: "identity"}) },
		"crash": func(g *rtRig) {
			n := 0
			g.e.Stage1 = func(context.Context, string, string) (rstore.Verdict, error) {
				n++
				if n > 1 {
					g.t.Error("stage 1 tried again at runtime")
				}
				return rstore.Verdict{}, errors.New("signal: killed")
			}
		},
		"timeout": func(g *rtRig) {
			g.e.Timeout = 30 * time.Millisecond
			g.e.Stage1 = func(ctx context.Context, _, _ string) (rstore.Verdict, error) {
				<-ctx.Done()
				return rstore.Verdict{}, ctx.Err()
			}
		},
		"mount":       func(g *rtRig) { g.e.Mount = func(string) error { return errors.New("no card") } },
		"helper lock": func(g *rtRig) { g.rt.Lock = func() (func(), error) { return nil, errors.New("flock") } },
		"another op": func(g *rtRig) {
			lo := pendingOp()
			lo.Op = []byte("some-other-op")
			g.e.Stage1 = workCopy(g.t, 2, lo)
		},
		"op not pending": func(g *rtRig) {
			lo := pendingOp()
			lo.Result = "ok"
			g.e.Stage1 = workCopy(g.t, 2, lo)
		},
		"not valid, with a full working copy": func(g *rtRig) { // a reader that misbehaves: the verdict decides
			g.e.Stage1 = func(ctx context.Context, root, work string) (rstore.Verdict, error) {
				workCopy(g.t, 2, pendingOp())(ctx, root, work)
				return rstore.Verdict{Code: rstore.F5, Reason: "identity"}, nil
			}
		},
		"no last_op": func(g *rtRig) { g.e.Stage1 = workCopy(g.t, 2, nil) },
	}
	for name, prep := range cases {
		t.Run(name, func(t *testing.T) {
			g := newRT(t, rstore.Valid)
			old := readf(t, filepath.Join(g.rd, WorkDir, "auth.cbor"))
			prep(g)
			g.closed(Apply(g.e, g.rt), OutF1, rstore.Valid)
			if g.has(VerifiedFile) {
				t.Fatal("the seal is still there")
			}
			if !g.called("lockfiles") || g.called("keys") || g.called("radio") {
				t.Fatalf("calls: %s", g.calls())
			}
			if got := readf(t, filepath.Join(g.rd, WorkDir, "auth.cbor")); got != old {
				t.Fatal("the working copy was replaced by a generation that is not this op's valid one")
			}
			if left, _ := filepath.Glob(filepath.Join(g.rd, "r.new.*")); len(left) != 0 {
				t.Fatalf("left behind: %v", left)
			}
		})
	}
}

// A6: a staged uci delta found before anything is written is OutF0 — no lock (its commit would flush the delta), no key.
func TestRuntimeStagedBeforeKeysIsF0(t *testing.T) {
	g := newRT(t, rstore.Valid)
	g.rt.Staged = func() error { g.r.calls = append(g.r.calls, "staged"); return errors.New("staged delta") }
	g.closed(Apply(g.e, g.rt), OutF0, rstore.Valid)
	if g.called("keys") || g.called("lockfiles") || g.called("radio") {
		t.Fatalf("calls: %s", g.calls())
	}
}

// A6 / A7: the keys fail, or the read-back does not pass — F1. The boot's lock-down loop is not used: no key is
// written for f5 (its uci commit would flush a staged delta) and no seal is written for a locked plan.
func TestRuntimeKeysAndReadBackFailures(t *testing.T) {
	cases := map[string]func(g *rtRig){
		"keys": func(g *rtRig) {
			g.e.Keys = func(v rstore.Verdict) error {
				g.r.calls = append(g.r.calls, "keys:"+v.Code)
				return errors.New("uci batch")
			}
		},
		"verify": func(g *rtRig) {
			g.e.Verify = func(v rstore.Verdict) error {
				g.r.calls = append(g.r.calls, "verify:"+v.Code)
				return errors.New("plan not empty")
			}
		},
		"hash changed": func(g *rtRig) {
			g.e.Verify = func(rstore.Verdict) error { g.hash = "bb22"; return nil }
		},
		"hash unreadable": func(g *rtRig) {
			g.e.WirelessHash = func() (string, error) { return "", errors.New("io") }
		},
		"lock of the files fails too": func(g *rtRig) {
			g.e.Verify = func(rstore.Verdict) error { return errors.New("plan not empty") }
			g.rt.LockFiles = func() error { g.r.calls = append(g.r.calls, "lockfiles"); return errors.New("ro") }
		},
	}
	for name, prep := range cases {
		t.Run(name, func(t *testing.T) {
			g := newRT(t, F1)
			prep(g)
			g.closed(Apply(g.e, g.rt), OutF1, F1)
			if g.has(VerifiedFile) {
				t.Fatal("a seal was written")
			}
			if !g.called("lockfiles") || g.called("radio") || g.called("keys:f5") || g.called("verify:f5") {
				t.Fatalf("calls: %s", g.calls())
			}
		})
	}
}

// A8: the radio step fails — OutF2: the new generation is applied and sealed, nothing is locked, the gate stays closed.
func TestRuntimeRadioFailureIsF2(t *testing.T) {
	g := newRT(t, F1)
	g.rt.Radio = func() error { g.r.calls = append(g.r.calls, "radio"); return errors.New("wifi up") }
	g.closed(Apply(g.e, g.rt), OutF2, F1)
	if !g.has(VerifiedFile) || g.called("lockfiles") {
		t.Fatalf("seal %v calls %s", g.has(VerifiedFile), g.calls())
	}
}

// A9 (§5.3 (a)–(f)): before publishing, the tail verifies from stored values, not from what the steps returned.
// Each case changes one stored value during the radio step.
func TestRuntimeTailVerifiesStoredValues(t *testing.T) {
	cases := map[string]func(g *rtRig){
		"(a) the verdict changed": func(g *rtRig) { writeVerdict(g.e, rstore.Verdict{Code: rstore.F5, Reason: "broken"}) },
		"(b) converged is back":   func(g *rtRig) { writeAtomic(g.rd, "converged", bid+"\n") },
		"(c) the seal is gone":    func(g *rtRig) { os.Remove(filepath.Join(g.rd, VerifiedFile)) },
		"(c) the seal is another boot's": func(g *rtRig) {
			writeAtomic(g.rd, VerifiedFile, "other aa11\n")
		},
		"(c) the wireless file changed after the seal": func(g *rtRig) { g.hash = "cc33" },
		"(d) the working copy is another op's": func(g *rtRig) {
			lo := pendingOp()
			lo.Op = []byte("some-other-op")
			workCopy(g.t, 3, lo)(context.Background(), "", filepath.Join(g.rd, WorkDir))
		},
		"(d) the working copy is gone": func(g *rtRig) { os.RemoveAll(filepath.Join(g.rd, WorkDir)) },
		"(e) a delta was staged":       func(g *rtRig) { g.stagedErr = errors.New("staged delta") },
		"(f) the plan is not empty (a locked plan was sealed)": func(g *rtRig) {
			g.verifyErr = errors.New("plan not empty")
		},
		"the wireless file changes during the re-verify": func(g *rtRig) {
			g.verifyDo = func() { g.hash = "dd44" }
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			g := newRT(t, F1)
			g.rt.Radio = func() error { change(g); return nil }
			out := Apply(g.e, g.rt)
			if out != OutF2 {
				t.Fatalf("outcome %s", out)
			}
			if c, _ := ReadSettled(g.rd, bid); c == rstore.Valid {
				t.Fatal("valid was published")
			}
			if c, _ := ReadVerdict(g.rd, bid); c == rstore.Valid {
				t.Fatal("the verdict file says valid")
			}
			if g.called("extend") {
				t.Fatal("the dead-man was extended before the re-verify passed")
			}
			if g.called("lockfiles") {
				t.Fatal("OutF2 locked the access files")
			}
		})
	}
}

// A9 (2): the dead-man already fired — the applier stops there and publishes nothing.
func TestRuntimeFiredPublishesNothing(t *testing.T) {
	g := newRT(t, F1)
	g.rt.Extend = func() bool { g.r.calls = append(g.r.calls, "extend"); return false }
	g.closed(Apply(g.e, g.rt), Fired, F1)
}

// §5.2: a panic in a step is a failure of that step, not a helper without its applier.
func TestRuntimePanicIsAFailure(t *testing.T) {
	g := newRT(t, F1)
	g.rt.Radio = func() error { panic("boom") }
	g.closed(Apply(g.e, g.rt), OutF2, F1)
	g = newRT(t, F1)
	g.e.Keys = func(rstore.Verdict) error { panic("boom") }
	g.closed(Apply(g.e, g.rt), OutF1, F1)
	if !g.called("lockfiles") {
		t.Fatal("the access files were not locked after a panic in A6")
	}
}

// §5.3: SetVerdict (the one that only tightens) refuses while `converged` is absent and writes nothing — in the
// window or after a failure it would otherwise put "f5 + settled" on a node whose keys are already the new valid ones.
// Negative control: today it reads f5, allows f5 → f5 and writes `converged` back.
func TestSetVerdictRefusedWhileNotConverged(t *testing.T) {
	g := newRT(t, F1)
	g.rt.Radio = func() error { return errors.New("wifi up") }
	g.closed(Apply(g.e, g.rt), OutF2, F1)
	ran := false
	g.e.Services = func(rstore.Verdict, bool) { ran = true }
	for _, v := range []rstore.Verdict{{Code: rstore.F5, Reason: "factory-untrusted"}, {Code: F1}} {
		if err := SetVerdict(g.e, v); err == nil {
			t.Fatalf("SetVerdict %s accepted while `converged` is absent", v.Code)
		}
	}
	if g.has("converged") || g.verdict() != F1 || ran {
		t.Fatalf("converged %v verdict %s services %v", g.has("converged"), g.verdict(), ran)
	}
}

// §5.3: SetVerdict takes the verdict lock — it cannot write in the middle of a transaction.
func TestSetVerdictWaitsForTheTransaction(t *testing.T) {
	g := newRT(t, F1)
	res := make(chan error, 1)
	g.rt.Radio = func() error {
		go func() { res <- SetVerdict(g.e, rstore.Verdict{Code: rstore.F5, Reason: "factory-untrusted"}) }()
		select {
		case err := <-res:
			t.Errorf("SetVerdict returned inside the window: %v", err)
		case <-time.After(100 * time.Millisecond):
		}
		return nil
	}
	if out := Apply(g.e, g.rt); out != Published {
		t.Fatalf("outcome %s", out)
	}
	select {
	case err := <-res:
		if err == nil {
			t.Fatal("valid -> f5 accepted after the publish")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SetVerdict never returned")
	}
	if c, _ := ReadSettled(g.rd, bid); c != rstore.Valid {
		t.Fatalf("settled verdict %s", c)
	}
}

// §5.3: a second Boot in a boot that already has a verdict (a manual `batman-provhelper --converge`) is refused and
// writes nothing. Negative control: today it runs the whole boot again — a second writer of the verdict.
func TestBootRefusedWhenThisBootHasAVerdict(t *testing.T) {
	g := newRT(t, rstore.Valid)
	before := ls(g.rd) + "|" + g.verdict() + "|" + readf(t, filepath.Join(g.rd, VerifiedFile))
	g.e.Stage1 = fixed(rstore.Verdict{Code: rstore.F5, Reason: "identity-lost"})
	if _, err := Boot(g.e); !errors.Is(err, ErrVerdictExists) {
		t.Fatalf("second Boot: %v", err)
	}
	if got := g.calls(); got != "" {
		t.Fatalf("steps ran: %s", got)
	}
	if after := ls(g.rd) + "|" + g.verdict() + "|" + readf(t, filepath.Join(g.rd, VerifiedFile)); after != before {
		t.Fatalf("RUNDIR changed: %s -> %s", before, after)
	}
	// a verdict of another boot (a tmpfs that survived, a clock of files left by a crash) does not block S11
	g2 := newRT(t, rstore.Valid)
	os.WriteFile(filepath.Join(g2.rd, "verdict"), []byte("v1 other valid\n"), 0o600)
	if v, err := Boot(g2.e); err != nil || v.Code != rstore.Valid {
		t.Fatalf("Boot over a stale verdict: %v %v", v, err)
	}
}

// A5: the runtime stage 1 is the boot's child with two differences — the live identity the running helper read from
// its chip is handed over (the child cannot open a chip the daemon holds), and the child dies with its parent.
func TestRuntimeStage1Command(t *testing.T) {
	c := stage1Cmd(context.Background(), "/usr/bin/batman-provhelper", "/mnt/p5", "/run/w", "0123456789abcdef01")
	want := "/usr/bin/batman-provhelper --stage1 /mnt/p5 /run/w --live-id 0123456789abcdef01"
	if got := strings.Join(c.Args, " "); got != want {
		t.Fatalf("args %q", got)
	}
	if c.SysProcAttr == nil || c.SysProcAttr.Pdeathsig != syscall.SIGTERM {
		t.Fatal("the child does not die with its parent")
	}
	if len(c.Env) != 1 || !strings.HasPrefix(c.Env[0], "PATH=") {
		t.Fatalf("env %v", c.Env)
	}
	// a file image: no live id to hand over — the child reads R's own
	c = stage1Cmd(context.Background(), "/usr/bin/batman-provhelper", "/mnt/p5", "/run/w", "")
	if got := strings.Join(c.Args, " "); got != "/usr/bin/batman-provhelper --stage1 /mnt/p5 /run/w" {
		t.Fatalf("args %q", got)
	}
}
