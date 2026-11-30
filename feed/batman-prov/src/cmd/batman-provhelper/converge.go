package main

// `batman-provhelper --converge` (init batconverge, S11) and its child `--stage1 <root> <work>` (design §6.1).

import (
	"os"
	"path/filepath"
	"strings"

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
	files func(ckeys.Desired) (int, error)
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
	ur, err := k.uci(d)
	if err != nil {
		return err
	}
	n, err := k.files(d)
	if err != nil {
		return err
	}
	k.log("carried keys for %s: uci changed [%s], files changed %d, wireless %s, continuity kept for commit [%s]",
		v.Code, strings.Join(ur.Changed, " "), n, d.Wireless, strings.Join(ur.ContDrift, " "))
	return nil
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

// runConverge never fails the boot: every outcome is a verdict (or, with an unusable RUNDIR, no `converged`, which
// keeps the gate closed).
func runConverge(rundir string) int {
	e := converge.Env{
		RunDir:  rundir,
		BootID:  bootID,
		Mount:   converge.MountP5(converge.P5Dev),
		Unmount: converge.UnmountP5,
		Stage1:  converge.ChildStage1(helperBin),
		Keys:    nodeKeys(rundir).apply,
		Bypass:  cmdlineBypass,
		Log:     logf,
		Timeout: converge.DefaultTimeout,
	}
	v, err := converge.Boot(e)
	if err != nil {
		logf("converge: %v (gate stays closed)", err)
		return 0
	}
	logf("converge: verdict %s%s", v.Code, map[bool]string{true: " " + v.Reason, false: ""}[v.Reason != ""])
	return 0
}

// fileNodeID is the live identity of a file-identity node: R's own node_id (there is nothing else to compare with;
// a chip node compares with the chip once the chip backend ships, #255 chip PR).
func fileNodeID(root string) func() (string, error) {
	return func() (string, error) {
		b, err := os.ReadFile(filepath.Join(root, "v2", "identity", "node_id"))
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
