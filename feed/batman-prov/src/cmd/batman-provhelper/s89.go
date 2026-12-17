package main

// The S89 helper's #255 duties (docs/design/255-state-layout.md §5.2, §6.1, §6.2): stage 2 while factory-pending and
// starting the payload guardians a new-overlay boot left down. A failed converge is not retried at runtime (SL-2
// §6.1): the node stays locked this boot and joinwatch's bounded automatic reboot brings the next S11.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"batman-prov/converge"
	"batman-prov/rstore"
	"batman-prov/stage2"
)

type s89Deps struct {
	verdict      func() (code, reason string)
	resetPending func() bool
	p6Mounted    func() bool
	crit         func() bool
	// finish: the owner reset's finisher (reset.go; docs/design/255-owner-reset.md §3.4), run before stage 2 in a
	// factory-pending round. nil = none (tests of the other rules).
	finish     func() finishResult
	setVerdict func(rstore.Verdict) error
	guardians  func(code string) []string
	start      func(name string) error
	// identityFlag: the helper found that the card's node_id is not this chip's (an unclaimed card of a chip image,
	// docs/design/255-chip-backend.md §3.3). identityWait blocks until the helper has decided and returns the flag.
	// nil = no such thing (tests of the other rules).
	identityFlag func() bool
	identityWait func() bool
	log          func(string, ...any)
}

// s89Step does one round; done = nothing more to do this boot.
func s89Step(d s89Deps) bool {
	code, _ := d.verdict()
	if d.identityFlag != nil && d.identityFlag() {
		// the one place the flag becomes a verdict: f1 (or still pending) -> f5 identity, then nothing more this
		// boot, so no later round turns it back into f1. Any other verdict is left as it is.
		if code != rstore.FactoryPending && code != converge.F1 {
			return true
		}
		v := rstore.Verdict{Code: rstore.F5, Reason: rstore.ReasonIdentity}
		if err := d.setVerdict(v); err != nil {
			d.log("identity flag -> %s %s: verdict change failed: %v", v.Code, v.Reason, err)
			return false
		}
		d.log("identity flag -> %s %s (the card's node_id is not this chip's)", v.Code, v.Reason)
		return true
	}
	switch {
	case code == rstore.FactoryPending:
		// a reset to finish comes first; a round that cannot finish it ends here, without a verdict (the one
		// exception is crit, which the finisher reports as finCrit: stage 2 then says f5 p6-broken)
		if d.finish != nil && d.finish() == finWait {
			return false
		}
		dec := stage2.Decide(stage2.Inputs{Code: code, ResetPending: d.resetPending(), P6Mounted: d.p6Mounted(),
			Crit: d.crit()})
		var v rstore.Verdict
		switch dec.Kind {
		case stage2.F1:
			v = rstore.Verdict{Code: converge.F1}
		case stage2.F5:
			v = rstore.Verdict{Code: rstore.F5, Reason: dec.Reason}
		default:
			return false // pending: look again in 60 s
		}
		if err := d.setVerdict(v); err != nil {
			d.log("stage 2 -> %s %s: verdict change failed: %v", v.Code, v.Reason, err)
			return false
		}
		d.log("stage 2 -> %s %s", v.Code, v.Reason)
		return false // the next round sees the new verdict
	case code == rstore.Valid:
		for _, g := range d.guardians(code) {
			if err := d.start(g); err != nil {
				d.log("guardian %s not started: %v", g, err)
			} else {
				d.log("guardian %s started", g)
			}
		}
		return true
	}
	return true
}

// s89Wait: one round a minute while stage 2 waits (p6 not mounted, reset finishing).
const s89Wait = 60 * time.Second

// runS89Loop runs rounds until one is done. The helper may decide about the identity after that (reading the chip
// takes up to a minute): the loop then waits for the decision and, when the flag is up, runs again to apply it.
func runS89Loop(d s89Deps, sleep func(time.Duration)) {
	for !s89Step(d) {
		sleep(s89Wait)
	}
	if d.identityWait != nil && d.identityWait() {
		for !s89Step(d) {
			sleep(s89Wait)
		}
	}
}

// nodeS89Env is the converge env of the S89 verdict change (Services: the running services follow, §6.1).
func nodeS89Env(rundir string) converge.Env {
	return converge.Env{
		RunDir: rundir, BootID: bootID, Mount: converge.MountP5(converge.P5Dev), Unmount: converge.UnmountP5,
		Stage1: converge.ChildStage1(helperBin, nil), Keys: nodeKeys(rundir).apply, Bypass: bootBypass, Services: nodeServices, Log: logf,
		Timeout: converge.DefaultTimeout,
	}
}

// settledCode is what acts on the verdict reads: this boot's settled verdict code (converge.ReadSettled).
func settledCode(rundir string) func() string {
	return func() string { c, _ := converge.ReadSettled(rundir, bootID()); return c }
}

func nodeS89(rundir string, gate *identityGate) s89Deps {
	env := nodeS89Env(rundir)
	exists := func(p string) func() bool { return func() bool { _, err := os.Lstat(p); return err == nil } }
	return s89Deps{
		verdict:      func() (string, string) { return converge.ReadSettled(rundir, bootID()) },
		resetPending: exists(filepath.Join(rundir, converge.ResetPendingFile)),
		p6Mounted: func() bool {
			b, _ := os.ReadFile("/proc/mounts")
			return strings.Contains(string(b), " /opt/batdata ")
		},
		crit:       exists(filepath.Join(rundir, "batman-storage.crit")),
		finish:     func() finishResult { return resetFinish(nodeResetFinish(rundir)) },
		setVerdict: func(v rstore.Verdict) error { return converge.SetVerdict(env, v) },
		guardians: func(code string) []string {
			return stage2.GuardiansToStart("/", rundir, code, func(n string) bool {
				return exec.Command("/etc/init.d/"+n, "running").Run() == nil
			})
		},
		start:        func(n string) error { return exec.Command("/etc/init.d/"+n, "start").Run() },
		identityFlag: gate.flagged,
		identityWait: gate.wait,
		log:          logf,
	}
}

// applyServices makes each gated service follow the gate's answer for the current verdict (design §6.1; security
// review #455 S4 / S6): refused -> stop; allowed and enabled -> start (procd: a no-op when running); allowed but not
// enabled -> left alone. The gate (gate.sh) is the one table. The wireless is not touched: a runtime verdict change
// writes no keys (SL-2 §6.1).
func applyServices(names []string, allowed, enabled func(string) bool, run func(name, action string)) {
	for _, n := range names {
		switch {
		case !allowed(n):
			run(n, "stop")
		case enabled(n):
			run(n, "start")
		}
	}
}

// gatedServices lists the gated services installed on the node (the core ones and every payload guardian).
func gatedServices() []string {
	var out []string
	for _, n := range []string{"dropbear", "uhttpd", "rpcd", "ttyd", "tailscale", "dpp-handler", "openmanetd", "dockerd"} {
		if _, err := os.Stat("/etc/init.d/" + n); err == nil {
			out = append(out, n)
		}
	}
	g, _ := filepath.Glob("/etc/init.d/batman-payload-*")
	for _, p := range g {
		out = append(out, filepath.Base(p))
	}
	return out
}

// gateScript is the one gate table (design §6.1); a variable for the tests only.
var gateScript = "/usr/lib/batman/gate.sh"

// gateAllows asks the gate about service n (rc 0 = allowed); any failure to ask is a refusal.
func gateAllows(n string) bool {
	return exec.Command("/bin/sh", "-c", ". \"$1\" && batman_gate \"$2\"", "gate", gateScript, n).Run() == nil
}

func nodeServices(v rstore.Verdict, _ bool) {
	applyServices(gatedServices(), gateAllows,
		func(n string) bool { m, _ := filepath.Glob("/etc/rc.d/S[0-9][0-9]" + n); return len(m) > 0 },
		func(n, a string) {
			err := exec.Command("/etc/init.d/"+n, a).Run()
			logf("verdict %s: %s %s (%v)", v.Code, a, n, err)
		})
}

// runS89 runs until the step is done; a round every 60 s (design §5.2).
func runS89(rundir string, gate *identityGate) {
	runS89Loop(nodeS89(rundir, gate), time.Sleep)
}
