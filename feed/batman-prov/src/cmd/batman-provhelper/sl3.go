package main

// SL-3 on the helper (docs/design/255-sl3-write-side.md): R's write core wired to the node (helper.flock, p5
// mounted read-write only for a commit, `batman-slot reboot committed`), and the S89 report of a change committed
// in an earlier boot (§5 step 3).

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"batman-prov/ckeys"
	"batman-prov/converge"
	"batman-prov/node"
	"batman-prov/rstore"
	"batman-prov/rwrite"
)

// ---- the S89 report (§5 step 3) -------------------------------------------------------------------------------------

const (
	reportWatch = 120 * time.Second
	reportPoll  = 5 * time.Second
)

// sl3Judge is §5's ok condition. I2: the generation this boot applied is RUNDIR r/gen (written by stage 1 on valid),
// not `converged` (a boot id). Only the conditions of the kinds that exist are known; any other kind is not ok.
func sl3Judge(kind, settled string, work, head uint64, workErr error, servicesOK bool) string {
	if settled != rstore.Valid || workErr != nil || work != head {
		return "failed(converge)"
	}
	switch kind {
	case "claim":
		if !servicesOK {
			return "failed(services)"
		}
		return "ok"
	}
	return "failed(unchecked)"
}

// workGen reads RUNDIR/r/gen.
func workGen(rundir string) (uint64, error) {
	b, err := os.ReadFile(filepath.Join(rundir, converge.WorkDir, "gen"))
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSuffix(string(b), "\n"), 10, 64)
}

type reporter interface {
	Awaiting() (*rstore.LastOp, bool)
	Report(op []byte, result string) error
}

type sl3ReportDeps struct {
	rep    reporter
	judge  func(*rstore.LastOp) string
	sleep  func(time.Duration)
	rundir string
	boot   string
	log    func(string, ...any)
}

// sl3Report watches up to 120 s for the ok condition, then commits the result once. A p5 that cannot be written
// leaves last_op pending (the next boot reports again) and records storage-ro in RUNDIR.
func sl3Report(d sl3ReportDeps) {
	lo, ok := d.rep.Awaiting()
	if !ok {
		return
	}
	var res string
	for waited := time.Duration(0); ; waited += reportPoll {
		if res = d.judge(lo); res == "ok" || waited >= reportWatch {
			break
		}
		d.sleep(reportPoll)
	}
	err := d.rep.Report(lo.Op, res)
	switch {
	case err == nil:
		d.log("sl3: %s generation %d reported %s", lo.Kind, lo.Gen, res)
	case errors.Is(err, rwrite.ErrStorage):
		d.log("sl3: %s generation %d: %s not written (storage-ro): %v", lo.Kind, lo.Gen, res, err)
		line := fmt.Sprintf("%s %s %s storage-ro\n", d.boot, lo.Kind, res)
		f, ferr := os.OpenFile(filepath.Join(d.rundir, "sl3-report"), os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
		if ferr == nil {
			f.WriteString(line)
			f.Close()
		}
	default:
		d.log("sl3: %s generation %d: report %s: %v", lo.Kind, lo.Gen, res, err)
	}
}

// ---- the real environment -------------------------------------------------------------------------------------------

// helperLock is helper.flock (RUNDIR, 0600, no symlink follow) behind an in-process mutex.
type helperLock struct {
	mu   sync.Mutex
	path string
}

func (l *helperLock) lock() (func(), error) {
	l.mu.Lock()
	f, err := os.OpenFile(l.path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		l.mu.Unlock()
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		l.mu.Unlock()
		return nil, err
	}
	return func() { f.Close(); l.mu.Unlock() }, nil
}

// msNoSymFollow: MS_NOSYMFOLLOW (as converge.MountP5: p5 is attacker-controlled under physical capture).
const msNoSymFollow = 0x100

// p5Mount mounts p5 at one RUNDIR point (not p5.*: converge's leftover check owns that name), depth-counted; every
// call is under helper.flock. Read-write only for a commit (C5: a failure is "p5 cannot be written").
type p5Mount struct {
	dev, dir string
	depth    int
	rw       bool
	log      func(string, ...any)
}

func (m *p5Mount) mount(rw bool) (func(), error) {
	if m.depth > 0 {
		if rw && !m.rw {
			return nil, errors.New("p5 is mounted read-only here")
		}
		m.depth++
		return m.release, nil
	}
	if err := os.Mkdir(m.dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	flags := uintptr(syscall.MS_NOSUID | syscall.MS_NODEV | syscall.MS_NOEXEC | msNoSymFollow)
	if !rw {
		flags |= syscall.MS_RDONLY
	}
	if err := syscall.Mount(m.dev, m.dir, "ext4", flags, "errors=remount-ro"); err != nil {
		return nil, err
	}
	m.depth, m.rw = 1, rw
	return m.release, nil
}

func (m *p5Mount) release() {
	if m.depth--; m.depth > 0 {
		return
	}
	if err := syscall.Unmount(m.dir, 0); err != nil {
		m.log("sl3: p5 unmount: %v", err)
	}
}

// otaArmed: C7 — an OTA being written or an armed trial (batman-slot writes shutdown.reason when it arms).
func otaArmed(rundir string, busy func() bool) bool {
	if busy() {
		return true
	}
	b, _ := os.ReadFile(filepath.Join(rundir, "shutdown.reason"))
	return strings.HasPrefix(string(b), "sysupgrade-trial")
}

// servicesUp: every gated service the gate allows and that is enabled is running (§5 claim ok condition).
func servicesUp() bool {
	for _, n := range gatedServices() {
		if !gateAllows(n) {
			continue
		}
		if m, _ := filepath.Glob("/etc/rc.d/S[0-9][0-9]" + n); len(m) == 0 {
			continue
		}
		if exec.Command("/etc/init.d/"+n, "running").Run() != nil {
			return false
		}
	}
	return true
}

// wireR opens R (retrying every 60 s while it cannot be read: until then the node refuses R verbs), wires it into
// the node and runs the S89 report once.
func wireR(n *node.Node, rundir string, trial func() bool) {
	lk := &helperLock{path: filepath.Join(rundir, "helper.flock")}
	mnt := &p5Mount{dev: converge.P5Dev, dir: filepath.Join(rundir, "p5w"), log: logf}
	rom, err := ckeys.LoadRom("/rom")
	if err != nil {
		logf("sl3: rom: %v", err)
	}
	env := rwrite.Env{
		Root: mnt.dir, RunDir: rundir, Lock: lk.lock,
		MountRO:  func() (func(), error) { return mnt.mount(false) },
		MountRW:  func() (func(), error) { return mnt.mount(true) },
		BootID:   bootID,
		Trial:    trial,
		OTAArmed: func() bool { return otaArmed(rundir, n.OTABusy) },
		ApplyClose: func(*rstore.Auth, rwrite.Close) error {
			return errors.New("no close is on R yet") // S4
		},
		Reboot: func() error {
			return exec.Command("/usr/sbin/batman-slot", "reboot", "committed", "sl3 change").Run()
		},
		RebootDelay: 5 * time.Second,
		Logf:        logf,
	}
	n.SetR(node.RSource{
		Plan: func(a *rstore.Auth, c *rstore.Cfg) error { return ckeys.Plan(a, c, rom, ckeys.NodeUCI) },
		Seed: func() (*rstore.Cfg, []string, error) {
			c, err := ckeys.LiveNonMember(ckeys.NodeUCI)
			if err != nil {
				return nil, nil, err
			}
			var keys []string
			if rom.Bench {
				keys = append(keys, rom.LabKeys...)
			}
			return c, keys, nil
		},
	}) // no store yet: R verbs refused until it opens
	var st *rwrite.Store
	for {
		if st, err = rwrite.Open(env); err == nil {
			break
		}
		logf("sl3: R not readable (%v): R verbs refused; retrying in 60 s", err)
		time.Sleep(60 * time.Second)
	}
	n.SetRStore(st)
	logf("sl3: R open (HEAD generation %d)", st.HeadGen())
	sl3Report(sl3ReportDeps{rep: st, rundir: rundir, boot: bootID(), log: logf, sleep: time.Sleep,
		judge: func(lo *rstore.LastOp) string {
			code, _ := converge.ReadSettled(rundir, bootID())
			wg, werr := workGen(rundir)
			return sl3Judge(lo.Kind, code, wg, st.HeadGen(), werr, servicesUp())
		}})
}
