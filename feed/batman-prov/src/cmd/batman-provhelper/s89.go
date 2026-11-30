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
	case retried(code, reason):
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

// retried: the verdicts S89 retries (a converge that failed or wrote no usable verdict this boot).
func retried(code, reason string) bool {
	return code == rstore.F5 && (reason == converge.ReasonInternal || reason == converge.ReasonMissing ||
		reason == converge.ReasonStale || reason == converge.ReasonMalformed || reason == converge.ReasonNotConverged)
}

// The S89 round interval: 60 s; a retry that leaves the verdict a retried one again doubles it, up to an hour, and any
// other round brings it back to 60 s (security re-review r3 A m4: a cause that does not go away — two root lines in
// the shadow file, a stale radio name — must not rewrite the overlay every minute, #104).
const (
	s89MinWait = 60 * time.Second
	s89MaxWait = time.Hour
)

func s89Next(prev time.Duration, retriedFailed bool) time.Duration {
	if !retriedFailed || prev < s89MinWait {
		return s89MinWait
	}
	if prev >= s89MaxWait/2 {
		return s89MaxWait
	}
	return 2 * prev
}

// runS89Loop runs rounds until one is done.
func runS89Loop(d s89Deps, sleep func(time.Duration)) {
	var wait time.Duration
	for {
		c, r := d.verdict()
		if s89Step(d) {
			return
		}
		c2, r2 := d.verdict()
		wait = s89Next(wait, retried(c, r) && retried(c2, r2))
		sleep(wait)
	}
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

// wifiAction: reload makes the wireless follow the carried keys just written; after a failed lock-down they were not
// written, and uci may hold what a failed valid apply committed: down (security re-review r3 B MINOR-5).
func wifiAction(keysOK bool) string {
	if keysOK {
		return "reload"
	}
	return "down"
}

func nodeServices(v rstore.Verdict, keysOK bool) {
	applyServices(gatedServices(), gateAllows,
		func(n string) bool { m, _ := filepath.Glob("/etc/rc.d/S[0-9][0-9]" + n); return len(m) > 0 },
		func(n, a string) {
			err := exec.Command("/etc/init.d/"+n, a).Run()
			logf("verdict %s: %s %s (%v)", v.Code, a, n, err)
		},
		func() {
			a := wifiAction(keysOK)
			err := exec.Command("/sbin/wifi", a).Run()
			logf("verdict %s: wifi %s (%v)", v.Code, a, err)
		})
}

// runS89 runs until the step is done; a round every 60 s, longer while a retry keeps failing (design §5.2 / §6.1).
func runS89(rundir string) {
	runS89Loop(nodeS89(rundir), time.Sleep)
}
