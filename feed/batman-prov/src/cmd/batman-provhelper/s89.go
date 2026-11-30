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
	case code == rstore.F5 && reason == converge.ReasonInternal:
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

func nodeS89(rundir string) s89Deps {
	env := converge.Env{
		RunDir: rundir, BootID: bootID, Mount: converge.MountP5(converge.P5Dev), Unmount: converge.UnmountP5,
		Stage1: converge.ChildStage1(helperBin), Keys: nodeKeys(rundir).apply, Bypass: cmdlineBypass, Log: logf,
		Timeout: converge.DefaultTimeout,
	}
	exists := func(p string) func() bool { return func() bool { _, err := os.Lstat(p); return err == nil } }
	return s89Deps{
		verdict:      func() (string, string) { return converge.ReadVerdict(rundir, bootID()) },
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

// runS89 runs until the step is done; a round every 60 s (design §5.2 / §6.1).
func runS89(rundir string) {
	d := nodeS89(rundir)
	for !s89Step(d) {
		time.Sleep(60 * time.Second)
	}
}
