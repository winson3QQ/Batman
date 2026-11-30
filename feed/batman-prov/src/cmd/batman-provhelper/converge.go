package main

// `batman-provhelper --converge` (init batconverge, S11) and its child `--stage1 <root> <work>` (design §6.1).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"batman-prov/ckeys"
	"batman-prov/converge"
	"batman-prov/rstore"
)

const helperBin = "/usr/bin/batman-provhelper"

// keyAppliers composes the carried keys for one verdict; the parts are injected for the tests.
type keyAppliers struct {
	load  func() (*rstore.Auth, *rstore.Cfg, error) // the RUNDIR working copy
	rom   ckeys.Rom
	uci   func(ckeys.Desired) (ckeys.UCIResult, error)
	files func(ckeys.Desired) ([]string, error)
	log   func(string, ...any)
}

// apply: uci first (the doors: dropbear password auth off, wireless secrets), then the files (root's field last).
// The log carries key names and counts only, never a value.
func (k keyAppliers) apply(v rstore.Verdict) error {
	var a *rstore.Auth
	var c *rstore.Cfg
	if v.Code == rstore.Valid {
		var err error
		if a, c, err = k.load(); err != nil {
			return err
		}
	}
	d, err := ckeys.Compute(v.Code, a, c, k.rom)
	if err != nil {
		return err
	}
	ur, uerr := k.uci(d)
	if uerr != nil && v.Code == rstore.Valid {
		return uerr // valid stops here; converge then locks down
	}
	// on a locked verdict the files (root's field, authorized_keys) are written even when uci failed (security
	// review #455 S3): a failed lock-down must not leave the old doors open
	fc, err := k.files(d)
	if err != nil {
		return errors.Join(uerr, err) // both, in the log (security re-review r3 B MINOR-5)
	}
	if uerr != nil {
		k.log("carried keys for %s: uci failed (%v); files applied", v.Code, uerr)
		return uerr
	}
	if len(ur.Changed) > 0 || len(fc) > 0 {
		// design §6.3 漂移紀錄 / N5: names only — never a value
		k.log("drift: carried keys for %s rewritten: uci [%s] files [%s]", v.Code, strings.Join(ur.Changed, " "), strings.Join(fc, " "))
	}
	k.log("carried keys for %s applied: wireless %s; continuity kept for commit [%s]", v.Code, d.Wireless, strings.Join(ur.ContDrift, " "))
	return nil
}

func keysWithLog(rundir string, log func(string, ...any)) func(rstore.Verdict) error {
	k := nodeKeys(rundir)
	k.log = log
	return k.apply
}

func nodeKeys(rundir string) keyAppliers {
	rom, err := ckeys.LoadRom("/rom")
	if err != nil {
		logf("rom: %v", err)
	}
	return keyAppliers{
		load: func() (*rstore.Auth, *rstore.Cfg, error) {
			return rstore.LoadWork(filepath.Join(rundir, converge.WorkDir))
		},
		rom:   rom,
		uci:   func(d ckeys.Desired) (ckeys.UCIResult, error) { return ckeys.ApplyUCI(ckeys.NodeUCI, d) },
		files: ckeys.Node.Apply,
		log:   logf,
	}
}

// fileLogger appends each line to path (0600, never through a symlink) and, when kmsg is not nil, to the kernel
// log: converge runs at S11, before logd, so syslog is not there yet (design §6.3: the S11 record is in RUNDIR).
func fileLogger(path string, kmsg func(string)) func(string, ...any) {
	return func(format string, a ...any) {
		line := fmt.Sprintf(format, a...)
		if f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0o600); err == nil {
			f.WriteString(line + "\n")
			f.Close()
		}
		if kmsg != nil {
			kmsg(line)
		}
	}
}

func kmsgWrite(line string) {
	if f, err := os.OpenFile("/dev/kmsg", os.O_WRONLY, 0); err == nil {
		f.WriteString("batconverge: " + line + "\n")
		f.Close()
	}
}

// runConverge never fails the boot: every outcome is a verdict (or, with an unusable RUNDIR, no `converged`, which
// keeps the gate closed).
func runConverge(rundir string) int {
	log := fileLogger(filepath.Join(rundir, "converge.log"), kmsgWrite)
	e := converge.Env{
		RunDir:  rundir,
		BootID:  bootID,
		Mount:   converge.MountP5(converge.P5Dev),
		Unmount: converge.UnmountP5,
		Stage1:  converge.ChildStage1(helperBin),
		Keys:    keysWithLog(rundir, log),
		Bypass:  cmdlineBypass,
		Log:     log,
		Timeout: converge.DefaultTimeout,
	}
	v, err := converge.Boot(e)
	if err != nil {
		log("converge: %v (gate stays closed)", err)
		return 0
	}
	log("converge: verdict %s%s", v.Code, map[bool]string{true: " " + v.Reason, false: ""}[v.Reason != ""])
	return 0
}

// fileNodeID is the live identity of a file-identity node: R's own node_id (there is nothing else to compare with;
// a chip node compares with the chip once the chip backend ships, #255 chip PR).
func fileNodeID(root string) func() (string, error) {
	return func() (string, error) {
		b, err := rstore.ReadFile(filepath.Join(root, "v2", "identity", "node_id")) // safe read (r3 B MINOR-6)
		return strings.TrimSpace(string(b)), err
	}
}

// cmdlineBypass: batman_bypass=1 on the kernel command line (the same flag 96 and batman-config-save honour).
func cmdlineBypass() bool {
	b, _ := os.ReadFile("/proc/cmdline")
	for _, w := range strings.Fields(string(b)) {
		if w == "batman_bypass=1" {
			return true
		}
	}
	return false
}

func runStage1(args []string) int {
	if len(args) != 2 {
		return 2
	}
	return converge.Stage1Child(args[0], args[1], fileNodeID(args[0]), os.Stdout)
}
