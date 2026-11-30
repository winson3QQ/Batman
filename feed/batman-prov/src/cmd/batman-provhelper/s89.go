package main

// The S89 helper's #255 duties (docs/design/255-state-layout.md §5.2, §6.1, §6.2): stage 2 while factory-pending,
// the 60-second retry of a failed converge, and starting the payload guardians a new-overlay boot left down.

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
	provState    func() ([]byte, error)
	reconverge   func(rstore.Verdict) error
	retry        func() (rstore.Verdict, error)
	guardians    func(code string) []string
	start        func(name string) error
	log          func(string, ...any)
}

// s89Step does one round; done = nothing more to do this boot.
func s89Step(d s89Deps) bool {
	code, reason := d.verdict()
	switch {
	// design §6.1: a failed converge is retried every 60 s — f5 internal, and a converge that wrote no usable verdict
	// this boot (code review #455 F2)
	case code == rstore.F5 && (reason == converge.ReasonInternal || reason == converge.ReasonMissing ||
		reason == converge.ReasonStale || reason == converge.ReasonMalformed || reason == converge.ReasonNotConverged):
		v, err := d.retry()
		d.log("converge retry: %s %s %v", v.Code, v.Reason, err)
		return false
	case code == rstore.FactoryPending:
		dec := stage2.Decide(stage2.Inputs{Code: code, ResetPending: d.resetPending(), P6Mounted: d.p6Mounted(),
			Crit: d.crit(), ProvState: d.provState})
		var v rstore.Verdict
		switch dec.Kind {
		case stage2.F1:
			v = rstore.Verdict{Code: converge.F1}
		case stage2.F5:
			v = rstore.Verdict{Code: rstore.F5, Reason: dec.Reason}
		default:
			return false // pending: look again in 60 s
		}
		if err := d.reconverge(v); err != nil {
			d.log("stage 2 -> %s %s: re-converge failed: %v", v.Code, v.Reason, err)
			return false
		}
		d.log("stage 2 -> %s %s", v.Code, v.Reason)
		return false // the next round sees the new verdict
	case code == rstore.Valid || code == rstore.F7:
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

// nodeS89Env is the converge env of the S89 re-converge / retry (Services: the running services follow, §6.1).
func nodeS89Env(rundir string) converge.Env {
	return converge.Env{
		RunDir: rundir, BootID: bootID, Mount: converge.MountP5(converge.P5Dev), Unmount: converge.UnmountP5,
		Stage1: converge.ChildStage1(helperBin), Keys: nodeKeys(rundir).apply, Bypass: cmdlineBypass, Services: nodeServices, Log: logf,
		Timeout: converge.DefaultTimeout,
	}
}

// settledCode is what acts on the verdict reads: this boot's settled verdict code (converge.ReadSettled).
func settledCode(rundir string) func() string {
	return func() string { c, _ := converge.ReadSettled(rundir, bootID()); return c }
}

// bootFinishAllowed: the v1 wireless transaction replay (docs/design/254-wireless-txn.md §3) writes wireless secrets;
// it runs only where the settled #255 verdict carries the wireless (valid: from R; f7: the v1.6 wireless kept), never
// on a locked node — converge owns the wireless secrets there (security re-review #455 A M2).
func bootFinishAllowed(code string) bool { return code == rstore.Valid || code == rstore.F7 }

func nodeS89(rundir string) s89Deps {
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
		provState:  func() ([]byte, error) { return os.ReadFile("/opt/batdata/state/prov-state") },
		reconverge: func(v rstore.Verdict) error { return converge.Reconverge(env, v) },
		retry:      func() (rstore.Verdict, error) { return converge.Retry(env) },
		guardians: func(code string) []string {
			return stage2.GuardiansToStart("/", rundir, code, func(n string) bool {
				return exec.Command("/etc/init.d/"+n, "running").Run() == nil
			})
		},
		start: func(n string) error { return exec.Command("/etc/init.d/"+n, "start").Run() },
		log:   logf,
	}
}

// applyServices makes each gated service follow the gate's answer for the current verdict (design §6.1; security
// review #455 S4 / S6): refused -> stop; allowed and enabled -> start (procd: a no-op when running); allowed but not
// enabled -> left alone. The gate (gate.sh) is the one table. The wireless is reloaded first: the re-converge changed
// uci only (security re-review #455 B MINOR-6).
func applyServices(names []string, allowed, enabled func(string) bool, run func(name, action string), reloadWifi func()) {
	reloadWifi()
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
	for _, n := range []string{"dropbear", "uhttpd", "rpcd", "openmanetd", "dockerd"} {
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

func nodeServices(v rstore.Verdict) {
	applyServices(gatedServices(),
		func(n string) bool {
			return exec.Command("/bin/sh", "-c", ". /usr/lib/batman/gate.sh && batman_gate \"$1\"", "gate", n).Run() == nil
		},
		func(n string) bool { m, _ := filepath.Glob("/etc/rc.d/S[0-9][0-9]" + n); return len(m) > 0 },
		func(n, a string) {
			err := exec.Command("/etc/init.d/"+n, a).Run()
			logf("verdict %s: %s %s (%v)", v.Code, a, n, err)
		},
		func() {
			err := exec.Command("/sbin/wifi", "reload").Run()
			logf("verdict %s: wifi reload (%v)", v.Code, err)
		})
}

// runS89 runs until the step is done; a round every 60 s (design §5.2 / §6.1).
func runS89(rundir string) {
	d := nodeS89(rundir)
	for !s89Step(d) {
		time.Sleep(60 * time.Second)
	}
}
