package main

// The applier of a change that takes effect without a reboot (#255, docs/design/255-radio-owner-design-v3.md §5.2):
// one goroutine per committed change. It runs the runtime transaction (converge.Apply), and after a publish the
// services, the judge and the report; every other way out orders the reboot the Store armed at the commit. It owns no
// timer and no verdict: the Store has the dead-man, converge has the verdict.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"batman-prov/converge"
	"batman-prov/rstore"
	"batman-prov/rwrite"
)

const (
	applyWindow    = 120 * time.Second // T_WIN: from the commit to the publish
	applyJudge     = 210 * time.Second // T_JUDGE: from the publish to the report
	applyJudgeFor  = 120 * time.Second // A11: wall time
	applyJudgePoll = time.Second
)

type applierDeps struct {
	verdict   func() string                                        // V0: this boot's raw verdict code
	apply     func(op []byte, extend func() bool) converge.Outcome // A1–A9
	extend    func(op []byte, d time.Duration) bool                // Store.Extend
	rebootNow func(op []byte) bool                                 // Store.RebootNow
	report    func(op []byte, result string) error                 // Store.Report
	services  func(v0 string)                                      // A10 (bounded by itself)
	judge     func(kind string) string                             // A11, one round
	refresh   func()                                               // A12: the settings / status caches
	done      func()                                               // `applying` is cleared
	sleep     func(time.Duration)
	now       func() time.Time
	rundir    string
	boot      string
	log       func(string, ...any)
}

// runApplier is the applier of one change (kind, op), started by the handler after the commit.
func runApplier(d applierDeps, kind string, op []byte, startDelay time.Duration) {
	cleared := false
	clear := func() {
		if !cleared {
			cleared = true
			d.done()
		}
	}
	defer func() {
		if p := recover(); p != nil {
			d.log("apply %s: panic: %v: rebooting", kind, p)
			clear()
			d.rebootNow(op)
		}
	}()
	if startDelay > 0 {
		d.sleep(startDelay) // I12: the reply leaves first
	}
	v0 := d.verdict()
	out := d.apply(op, func() bool { return d.extend(op, applyJudge) })
	clear()
	if out != converge.Published {
		d.log("apply %s: %s: rebooting (the next boot applies and reports it)", kind, out)
		d.rebootNow(op)
		return
	}
	d.log("apply %s: published without a reboot", kind)
	d.services(v0)
	var res string
	for end := d.now().Add(applyJudgeFor); ; {
		if res = d.judge(kind); res == "ok" || !d.now().Before(end) {
			break
		}
		d.sleep(applyJudgePoll)
	}
	d.refresh()
	err := d.report(op, res)
	switch {
	case err == nil:
		d.log("apply %s: reported %s", kind, res)
	case errors.Is(err, rwrite.ErrStorage): // the dead-man stays armed: the reboot, then the next boot reports
		d.log("apply %s: %s not written (storage-ro): %v", kind, res, err)
		line := fmt.Sprintf("%s %s %s storage-ro\n", d.boot, kind, res)
		f, ferr := os.OpenFile(filepath.Join(d.rundir, "sl3-report"), os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
		if ferr == nil {
			f.WriteString(line)
			f.Close()
		}
	default:
		d.log("apply %s: report %s: %v", kind, res, err)
	}
}

// pendingStartup is §5.5: the helper starts, has no usable identity and is about to serve nothing — but HEAD says
// this boot committed a change that still waits (the helper died inside the window: a chip image reads the verdict as
// f5 while `converged` is absent and refuses its identity, so rwrite.Open, which orders this reboot on the other
// branch, is never reached). The reboot is ordered with C6's policy; there is no Store here, so two failures are a
// log line and last_op stays pending. Under helper.flock, p5 read-only, no identity needed (as resetStartup).
func pendingStartup(d resetStartDeps, bootID string) (scheduled bool) {
	unlock, err := d.lock()
	if err != nil {
		d.log("pending start-up: lock: %v", err)
		return false
	}
	lo, err := func() (*rstore.LastOp, error) {
		defer unlock()
		if err := d.clearLeftover(); err != nil {
			d.log("pending start-up: a p5 mount left by an earlier helper was not cleared: %v", err)
		}
		un, err := d.mountRO()
		if err != nil {
			return nil, err
		}
		defer un()
		_, a, _, err := rstore.ReadHead(d.root)
		if err != nil || a == nil {
			return nil, err
		}
		return a.LastOp, nil
	}()
	if err != nil {
		d.log("pending start-up: HEAD not read (%v): nothing done", err)
		return false
	}
	if lo == nil || lo.Result != "pending" || lo.CommitBootID != bootID {
		return false
	}
	d.log("a %s committed this boot has not been applied and the helper serves nothing: rebooting in %s", lo.Kind, d.delay)
	go func() {
		if rwrite.RebootOrFail(d.reboot, d.after, d.delay, d.stop, d.log) {
			d.log("the reboot of the %s committed this boot failed twice: giving up; the node applies it at its next boot (reboot it or cut the power)", lo.Kind)
		}
	}()
	return true
}

// nodePendingStart: pendingStartup on the node — the reset start-up's lock, mount and policy, the change's reboot.
func nodePendingStart(rundir string) resetStartDeps {
	d := nodeResetStart(rundir)
	d.reboot = func() error {
		return exec.Command("/usr/sbin/batman-slot", "reboot", "committed", "sl3 change").Run()
	}
	return d
}
