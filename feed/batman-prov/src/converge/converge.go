// Package converge is the S11 boot step `batconverge` and the helper's re-converge (docs/design/255-state-layout.md
// §6): read R through the stage-1 verdict, write RUNDIR `verdict`, apply the carried keys, and write `converged` last.
// The gate (rom batman_gate) reads `converged` and `verdict`; anything missing, stale or malformed is treated as f5.
//
// Contracts (design §12):
//
//	RUNDIR/verdict    "v1 <boot_id> <code> [<reason>]\n", code ∈ valid factory-pending f1 f5; reason only (and
//	                  always) with f5. Written by the helper only (this package), read by the gate, batman-slot,
//	                  autocommit, halow-status.
//	RUNDIR/converged  "<boot_id>\n"; written last; absent while a re-converge changes keys.
//
// Stage 1 runs in a child process with a time limit: a crash or a hang of the reader becomes `f5 internal`, never a
// boot without a verdict (design §4, §6.1). Writes are tmp → fsync → rename inside RUNDIR, which must be a private
// directory of ours (same rule as rundir.sh batman_rundir): otherwise nothing is written and the gate stays closed.
package converge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"batman-prov/rstore"
)

// Verdict codes written by stage 2 only (stage 1 never decides F1).
const F1 = "f1"

// Reasons added by converge (rstore has the stage-1 ones).
const (
	ReasonInternal     = "internal"      // the reader crashed or timed out, or the keys could not be applied
	ReasonBypass       = "bypass"        // batman_bypass=1 or /boot/BATMAN-BYPASS: R is neither read nor written this boot
	ReasonMissing      = "no-verdict"    // reader side: no verdict file
	ReasonStale        = "stale"         // reader side: the verdict is from another boot
	ReasonMalformed    = "malformed"     // reader side: not the v1 format
	ReasonNotConverged = "not-converged" // reader side: converged is not this boot's (keys may be changing)
)

// DefaultTimeout bounds stage 1 (design §4: rcS has no timeout of its own).
const DefaultTimeout = 60 * time.Second

// Env is everything converge touches; the helper wires the node, tests inject fakes.
type Env struct {
	RunDir  string
	BootID  func() string
	Mount   func(dir string) error // p5 read-only (journal replay, errors=remount-ro) at dir
	Unmount func(dir string) error
	Stage1  func(ctx context.Context, root, work string) (rstore.Verdict, error) // in a child; fills work on valid
	Keys    func(v rstore.Verdict) error                                         // carried keys for v (§6.3)
	// Bypass: true = a bypass boot (batman_bypass=1 on the cmdline, or /boot/BATMAN-BYPASS, #405 §2.8); an error = the
	// marker cannot be read (/boot not a vfat mount point, a stat error other than ENOENT), which is neither "bypass" nor
	// "no bypass": f5 internal, R not read. nil = no bypass.
	Bypass func() (bool, error)
	Log    func(format string, a ...any)
	// Services makes the running services follow v after a re-converge or a retry (design §6.1); nil = none. Not
	// called by Boot: at S11 rcS starts the services afterwards, each through the gate. keysOK is false when the
	// keys of v were not applied (a failed lock-down): uci may still hold what a failed valid apply committed, so the
	// wireless must go down, not be reloaded (security re-review r3 B MINOR-5).
	Services func(v rstore.Verdict, keysOK bool)
	Timeout  time.Duration
	// Verify is the read-back of the carried keys of v (SL-2 §6.1): re-plan, nil = nothing left to write. nil field =
	// no read-back (tests of the older behaviour only).
	Verify func(v rstore.Verdict) error
	// WirelessHash is the sha256 (hex) of /etc/config/wireless, recorded in RUNDIR/wireless-verified (SL-2 §6.1).
	WirelessHash func() (string, error)
}

func internal() rstore.Verdict { return rstore.Verdict{Code: rstore.F5, Reason: ReasonInternal} }

// ErrVerdictExists: this boot already has a verdict — S11 ran. A second Boot (a manual `batman-provhelper --converge`)
// would be a second writer of the verdict; it is refused and writes nothing (#255 runtime apply, design v3 §5.3).
var ErrVerdictExists = errors.New("converge: this boot already has a verdict")

// Boot is the S11 step. It returns the verdict it wrote; err only when RUNDIR is unusable or a RUNDIR write failed
// (then `converged` is not written and the gate stays closed), or when this boot already has a verdict.
func Boot(e Env) (rstore.Verdict, error) {
	verdictMu.Lock()
	defer verdictMu.Unlock()
	if checkRunDir(e.RunDir) == nil {
		// a file that is missing, another boot's or not in the format is no verdict of this boot: S11 writes over it
		if c, why := ReadVerdict(e.RunDir, e.BootID()); c != rstore.F5 ||
			(why != ReasonMissing && why != ReasonStale && why != ReasonMalformed) {
			e.Log("this boot already has a verdict (%s): nothing written", c)
			return rstore.Verdict{Code: c, Reason: why}, ErrVerdictExists
		}
	}
	v, _, err := boot(e)
	return v, err
}

// boot is Boot; keysOK: the keys of the returned verdict were applied.
func boot(e Env) (rstore.Verdict, bool, error) {
	if err := ensureRunDir(e.RunDir); err != nil {
		e.Log("RUNDIR unusable, nothing written (gate stays closed): %v", err)
		return internal(), false, err
	}
	if err := os.Remove(filepath.Join(e.RunDir, VerifiedFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		e.Log("old %s: %v", VerifiedFile, err)
		return internal(), false, err
	}
	v := readR(e)
	if err := writeVerdict(e, v); err != nil {
		return internal(), false, err
	}
	keysOK := true
	if err := e.Keys(v); err != nil {
		e.Log("carried keys for %s failed: %v; locking down", v.Code, err)
		v, keysOK = lockDown(e)
		if err := writeVerdict(e, v); err != nil {
			return v, keysOK, err
		}
	}
	if keysOK {
		var ok bool
		if v, ok = readBack(e, v); !ok {
			keysOK = false
		}
		if err := writeVerdict(e, v); err != nil {
			return v, keysOK, err
		}
	}
	return v, keysOK, writeAtomic(e.RunDir, "converged", e.BootID()+"\n")
}

// VerifiedFile: RUNDIR/wireless-verified "<boot_id> <sha256 of /etc/config/wireless>\n" (SL-2 §6.1). Written only
// after the read-back of the final verdict's carried keys passed and the file did not change during it; read by the
// wireless gate (rom netifd-wireless.sh), joinwatch and autocommit. Absent = the wireless stays down this boot.
const VerifiedFile = "wireless-verified"

// readBack re-plans v (nothing left to write = verified) and records the wireless file hash. A failed read-back of a
// valid verdict locks down and verifies the locked plan once; ok is false when nothing could be verified.
func readBack(e Env, v rstore.Verdict) (rstore.Verdict, bool) {
	if e.Verify == nil || e.WirelessHash == nil {
		e.Log("no read-back wired: %s not written", VerifiedFile)
		return v, false
	}
	for attempt := 0; attempt < 2; attempt++ {
		sealed, err := verifyAndSeal(e, v)
		if sealed {
			return v, true
		}
		if err == nil {
			return v, false
		}
		if v.Code == rstore.F5 && v.Reason == ReasonInternal {
			return v, false
		}
		var ok bool
		if v, ok = lockDown(e); !ok {
			return v, false
		}
	}
	return v, false
}

// verifyAndSeal is one read-back, shared by the boot and the runtime transaction: the plan of v is empty and the
// wireless file is the same before and after — then, and only then, the seal is written. sealed=false with err=nil:
// the plan was empty but the file changed, could not be hashed, or the seal could not be written; err: the plan.
func verifyAndSeal(e Env, v rstore.Verdict) (sealed bool, err error) {
	h1, herr := e.WirelessHash()
	err = e.Verify(v)
	h2, herr2 := e.WirelessHash()
	switch {
	case err == nil && herr == nil && herr2 == nil && h1 == h2 && h1 != "":
		if werr := writeAtomic(e.RunDir, VerifiedFile, e.BootID()+" "+h1+"\n"); werr != nil {
			e.Log("%s: %v", VerifiedFile, werr)
			return false, nil
		}
		return true, nil
	case err == nil:
		e.Log("read-back of %s passed but the wireless file changed or could not be hashed: not verified", v.Code)
		return false, nil
	}
	e.Log("read-back of %s failed: %v", v.Code, err)
	return false, err
}

// lockDown applies the keys of f5 (no secrets, no keys); its own failure is logged and returned as ok=false: the
// verdict still closes the gate.
func lockDown(e Env) (rstore.Verdict, bool) {
	v := internal()
	if err := e.Keys(v); err != nil {
		e.Log("lock-down keys failed too: %v", err)
		return v, false
	}
	return v, true
}

// WorkDir is the RUNDIR working copy of the generation HEAD points at (design §6.1): present only while the verdict
// is valid; the carried keys read it (rstore.LoadWork).
const WorkDir = "r"

// readR runs stage 1 and leaves RUNDIR/r exactly when the verdict is valid.
func readR(e Env) rstore.Verdict {
	if e.Bypass != nil {
		on, err := e.Bypass()
		if err != nil {
			os.RemoveAll(filepath.Join(e.RunDir, WorkDir))
			e.Log("bypass marker unreadable: %v; R not read, node locked", err)
			return internal()
		}
		if on {
			os.RemoveAll(filepath.Join(e.RunDir, WorkDir))
			e.Log("bypass boot: R not read, node locked")
			return rstore.Verdict{Code: rstore.F5, Reason: ReasonBypass}
		}
	}
	work, err := os.MkdirTemp(e.RunDir, "r.new.")
	if err != nil {
		e.Log("work dir: %v", err)
		os.RemoveAll(filepath.Join(e.RunDir, WorkDir))
		return internal()
	}
	var v rstore.Verdict
	for try := 0; try < Stage1Tries; try++ {
		if try > 0 { // a try that timed out may have left part of a working copy: start from an empty one
			os.RemoveAll(work)
			if work, err = os.MkdirTemp(e.RunDir, "r.new."); err != nil {
				e.Log("work dir: %v", err)
				os.RemoveAll(filepath.Join(e.RunDir, WorkDir))
				return internal()
			}
		}
		var transient bool
		v, transient = readInto(e, work)
		if !transient {
			break
		}
		e.Log("stage 1 try %d of %d failed (timeout / crash)", try+1, Stage1Tries)
	}
	old := filepath.Join(e.RunDir, WorkDir)
	if err := os.RemoveAll(old); err != nil {
		e.Log("old working copy: %v", err)
		os.RemoveAll(work)
		return internal()
	}
	if v.Code != rstore.Valid {
		os.RemoveAll(work)
		return v
	}
	if err := os.Rename(work, old); err != nil {
		e.Log("working copy: %v", err)
		os.RemoveAll(work)
		return internal()
	}
	return v
}

// Stage1Tries: a stage-1 timeout or crash is tried again inside S11, at most twice more (SL-2 §6.1); a verdict the
// reader gives (unreadable, broken, too new …) is not.
const Stage1Tries = 3

// readInto mounts p5 in a private directory, runs stage 1 in the child with the time limit, and unmounts. transient:
// the child timed out or crashed (worth another try).
func readInto(e Env, work string) (rstore.Verdict, bool) {
	// a p5.* mount point stays only when its unmount failed (a stage-1 child stuck in the kernel on a failing card):
	// no second mount and child on top of it (security re-review r3 A m4) — internal, retried with the backoff
	if left, _ := filepath.Glob(filepath.Join(e.RunDir, "p5.*")); len(left) > 0 {
		e.Log("p5 still mounted at %s from an earlier stage 1: not mounted again", left[0])
		return internal(), false
	}
	mp, err := os.MkdirTemp(e.RunDir, "p5.")
	if err != nil {
		e.Log("mount point: %v", err)
		return internal(), false
	}
	if err := e.Mount(mp); err != nil {
		os.Remove(mp)
		e.Log("p5 mount failed: %v", err)
		return rstore.Verdict{Code: rstore.F5, Reason: rstore.ReasonUnreadable}, false
	}
	t := e.Timeout
	if t <= 0 {
		t = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), t)
	v, err := e.Stage1(ctx, mp, work)
	if err == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	cancel()
	if uerr := e.Unmount(mp); uerr != nil {
		e.Log("p5 unmount failed: %v", uerr) // left mounted read-only; the mount point stays
	} else {
		os.Remove(mp)
	}
	if err != nil {
		e.Log("stage 1 failed: %v", err)
		return internal(), true
	}
	return v, false
}

// ResetPendingFile is the RUNDIR fact for the S89 stage 2 (design §5.2): present = T8 / TF is finishing, wait.
const ResetPendingFile = "reset-pending"

func writeVerdict(e Env, v rstore.Verdict) error {
	mk := filepath.Join(e.RunDir, ResetPendingFile)
	if v.Code == rstore.FactoryPending && v.ResetPending {
		if err := writeAtomic(e.RunDir, ResetPendingFile, ""); err != nil {
			return err
		}
	} else if err := os.Remove(mk); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	line := "v1 " + e.BootID() + " " + v.Code
	if v.Code == rstore.F5 {
		line += " " + v.Reason
	}
	return writeAtomic(e.RunDir, "verdict", line+"\n")
}

// writeAtomic: tmp (0600, O_EXCL in RUNDIR) → fsync → rename.
func writeAtomic(dir, name, body string) error {
	f, err := os.CreateTemp(dir, "."+name+".tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			os.Remove(tmp)
		}
	}()
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.WriteString(body); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		return err
	}
	ok = true
	return nil
}

// ensureRunDir is rundir.sh batman_rundir: the tmpfs is empty on every boot and nothing before S11 creates RUNDIR, so
// create it (0700) — only under a parent that passes the same checks — then verify it (code review #455 F1).
func ensureRunDir(rd string) error {
	if _, err := os.Lstat(rd); errors.Is(err, fs.ErrNotExist) {
		if err := checkParent(rd); err != nil {
			return err
		}
		if err := os.Mkdir(rd, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return checkRunDir(rd)
}

// checkRunDir is rundir.sh batman_rundir in Go: RUNDIR and its parent are ours and not symlinks; the parent is not
// group / other writable; RUNDIR is exactly 0700.
func checkRunDir(rd string) error {
	if err := checkParent(rd); err != nil {
		return err
	}
	st, err := ownedDir(rd)
	if err != nil {
		return err
	}
	if st.Mode().Perm() != 0o700 {
		return fmt.Errorf("%s mode %v, want 0700", rd, st.Mode().Perm())
	}
	return nil
}

// ownedDir: p is a directory (not a symlink) owned by our euid.
func ownedDir(p string) (fs.FileInfo, error) {
	st, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if st.Mode()&fs.ModeSymlink != 0 || !st.IsDir() {
		return nil, fmt.Errorf("%s is not a directory (or is a symlink)", p)
	}
	if s, ok := st.Sys().(*syscall.Stat_t); !ok || int(s.Uid) != os.Geteuid() {
		return nil, fmt.Errorf("%s is not owned by us", p)
	}
	return st, nil
}

// checkParent: RUNDIR's parent is ours, not a symlink, not group / other writable.
func checkParent(rd string) error {
	pst, err := ownedDir(filepath.Dir(rd))
	if err != nil {
		return err
	}
	if pst.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("parent of %s is group/other-writable", rd)
	}
	return nil
}

var codes = map[string]bool{rstore.Valid: true, rstore.FactoryPending: true, F1: true, rstore.F5: true}

func reasonOK(r string) bool {
	if r == "" || r == "-" {
		return false
	}
	for _, c := range r {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// ReadVerdict is the reader side of the contract: code and reason, or f5 with why the file could not be trusted.
func ReadVerdict(rundir, bootID string) (code, reason string) {
	p := filepath.Join(rundir, "verdict")
	st, err := os.Lstat(p)
	if err != nil {
		return rstore.F5, ReasonMissing
	}
	if !st.Mode().IsRegular() {
		return rstore.F5, ReasonMalformed
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return rstore.F5, ReasonMissing
	}
	if !bytes.HasSuffix(b, []byte("\n")) || bytes.Count(b, []byte("\n")) != 1 {
		return rstore.F5, ReasonMalformed
	}
	f := strings.Split(strings.TrimSuffix(string(b), "\n"), " ")
	if len(f) < 3 || f[0] != "v1" || !codes[f[2]] {
		return rstore.F5, ReasonMalformed
	}
	switch {
	case f[2] == rstore.F5 && (len(f) != 4 || !reasonOK(f[3])):
		return rstore.F5, ReasonMalformed
	case f[2] != rstore.F5 && len(f) != 3:
		return rstore.F5, ReasonMalformed
	}
	if f[1] != bootID {
		return rstore.F5, ReasonStale
	}
	if f[2] == rstore.F5 {
		return f[2], f[3]
	}
	return f[2], ""
}

// settleHook runs between ReadSettled's first verdict read and its converged read (tests only; nil on a node).
var settleHook func()

// ReadSettled is ReadVerdict for readers that act on the verdict (node state changes, S89, the OTA gate): it also
// requires this boot's `converged`, so the window in which Boot / Reconverge change keys reads as f5 (security
// review #455 S5). Verdict, converged, verdict again: a whole re-converge between the reads changes the verdict and
// reads as f5 too (security re-review #455 B MINOR-5).
func ReadSettled(rundir, bootID string) (code, reason string) {
	code, reason = ReadVerdict(rundir, bootID)
	if code == rstore.F5 {
		return code, reason
	}
	if settleHook != nil {
		settleHook()
	}
	c, err := os.ReadFile(filepath.Join(rundir, "converged"))
	if err != nil || string(c) != bootID+"\n" {
		return rstore.F5, ReasonNotConverged
	}
	if c2, r2 := ReadVerdict(rundir, bootID); c2 != code || r2 != reason {
		return rstore.F5, ReasonNotConverged
	}
	return code, reason
}

// FormatChildLine is what the stage-1 child prints:
// "<code> <reason|-> <gen> <last_gen> 0 <reset-pending 0|1>\n" (the 0 was the v1.6 conversion's resume flag, dropped
// 2026-12-01; the field stays so parent and child keep one format).
func FormatChildLine(v rstore.Verdict) string {
	r := v.Reason
	if r == "" {
		r = "-"
	}
	rp := 0
	if v.ResetPending {
		rp = 1
	}
	return fmt.Sprintf("%s %s %d %d 0 %d\n", v.Code, r, v.Gen, v.LastGen, rp)
}

// ParseChildLine is the parent side; anything but exactly one well-formed line is an error.
func ParseChildLine(s string) (rstore.Verdict, error) {
	bad := fmt.Errorf("stage-1 child output %q", s)
	if !strings.HasSuffix(s, "\n") || strings.Count(s, "\n") != 1 {
		return rstore.Verdict{}, bad
	}
	f := strings.Split(strings.TrimSuffix(s, "\n"), " ")
	if len(f) != 6 || !codes[f[0]] || f[0] == F1 {
		return rstore.Verdict{}, bad
	}
	v := rstore.Verdict{Code: f[0]}
	if f[0] == rstore.F5 {
		if !reasonOK(f[1]) {
			return rstore.Verdict{}, bad
		}
		v.Reason = f[1]
	} else if f[1] != "-" {
		return rstore.Verdict{}, bad
	}
	var err error
	if v.Gen, err = strconv.ParseUint(f[2], 10, 64); err != nil {
		return rstore.Verdict{}, bad
	}
	if v.LastGen, err = strconv.ParseUint(f[3], 10, 64); err != nil {
		return rstore.Verdict{}, bad
	}
	if f[4] != "0" {
		return rstore.Verdict{}, bad
	}
	switch f[5] {
	case "0":
	case "1":
		v.ResetPending = true
	default:
		return rstore.Verdict{}, bad
	}
	return v, nil
}

// runChild runs the child built by mk under ctx and parses its one line. A non-zero exit, a signal, the deadline or
// any other output is an error.
func runChild(ctx context.Context, mk func(ctx context.Context, root string) *exec.Cmd, root string) (rstore.Verdict, error) {
	cmd := mk(ctx, root)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return rstore.Verdict{}, ctx.Err()
	}
	if err != nil {
		return rstore.Verdict{}, err
	}
	return ParseChildLine(string(out))
}

// ChildStage1 returns the Env.Stage1 that re-runs bin as `<bin> --stage1 <root> <work>` with an empty environment.
// log, when not nil, gets what the child wrote to stderr, one call per line, after the child has ended: at S11 the
// child has no syslog yet (logd starts at S12), so its own lines — "chip: identity read at try N", which H1's T12
// counts — reach its stderr and nothing else, and before 2026-12-17 nobody read that (#255 H1). nil drops it, as
// before (S89 and the runtime: syslog is up and the child logs there itself).
func ChildStage1(bin string, log func(string, ...any)) func(ctx context.Context, root, work string) (rstore.Verdict, error) {
	return func(ctx context.Context, root, work string) (rstore.Verdict, error) {
		return runChildLog(ctx, func(ctx context.Context, root string) *exec.Cmd {
			c := exec.CommandContext(ctx, bin, "--stage1", root, work)
			c.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
			return c
		}, root, log)
	}
}

// stage1ErrMax bounds what the parent keeps of the child's stderr: the lines a child writes are few and short; a
// child that writes more (a crash trace) is cut, and the cut is logged.
const stage1ErrMax = 4096

// runChildLog is runChild with the child's stderr sent to log ("stage1: <line>") once the child has ended.
func runChildLog(ctx context.Context, mk func(ctx context.Context, root string) *exec.Cmd, root string, log func(string, ...any)) (rstore.Verdict, error) {
	if log == nil {
		return runChild(ctx, mk, root)
	}
	eb := &cappedBuf{max: stage1ErrMax}
	v, err := runChild(ctx, func(ctx context.Context, root string) *exec.Cmd {
		c := mk(ctx, root)
		c.Stderr = eb
		return c
	}, root)
	for _, l := range strings.Split(eb.b.String(), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			log("stage1: %s", l)
		}
	}
	if eb.cut {
		log("stage1: stderr cut at %d bytes", stage1ErrMax)
	}
	return v, err
}

// cappedBuf keeps the first max bytes written to it and notes that more came.
type cappedBuf struct {
	b   bytes.Buffer
	max int
	cut bool
}

func (c *cappedBuf) Write(p []byte) (int, error) {
	if room := c.max - c.b.Len(); room < len(p) {
		if room > 0 {
			c.b.Write(p[:room])
		}
		c.cut = true
		return len(p), nil
	}
	return c.b.Write(p)
}

// RuntimeStage1 is the Env.Stage1 of the runtime transaction (#255, design v3 §5.2 A5): the same child, told the live
// identity when live gives one (a chip image: the running helper holds the chip, so it reads the id and hands it over;
// "" = the child finds it itself, as at boot), and killed when the helper dies.
func RuntimeStage1(bin string, live func() string) func(ctx context.Context, root, work string) (rstore.Verdict, error) {
	return func(ctx context.Context, root, work string) (rstore.Verdict, error) {
		return runChild(ctx, func(ctx context.Context, root string) *exec.Cmd {
			return stage1Cmd(ctx, bin, root, work, live())
		}, root)
	}
}

func stage1Cmd(ctx context.Context, bin, root, work, liveID string) *exec.Cmd {
	args := []string{"--stage1", root, work}
	if liveID != "" {
		args = append(args, "--live-id", liveID)
	}
	c := exec.CommandContext(ctx, bin, args...)
	c.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	c.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	return c
}

// SetVerdict is the only runtime verdict change (SL-2 §6.1, stage 2): factory-pending -> f1, or any -> f5. The keys of
// pending / f1 / f5 are the same (ckeys desired.go), so nothing is written but the verdict: remove converged ->
// verdict -> converged -> the services follow. wireless-verified is left alone. Anything else is refused: at runtime
// a verdict only gets stricter; opening is a commit to R and a reboot (SL-3) or the runtime transaction (Apply).
// While `converged` is absent (the transaction's window, or what its failure left for the reboot) it is refused and
// writes nothing: it would read f5, allow f5 -> f5 and put `converged` back over keys that may already be the new
// valid ones (#255 runtime apply, design v3 §5.3).
func SetVerdict(e Env, v rstore.Verdict) error {
	verdictMu.Lock()
	defer verdictMu.Unlock()
	if err := checkRunDir(e.RunDir); err != nil {
		return err
	}
	cur, why := ReadSettled(e.RunDir, e.BootID())
	if cur == rstore.F5 && why == ReasonNotConverged {
		return fmt.Errorf("converge: runtime verdict %s refused: this boot is not converged (keys may be changing)", v.Code)
	}
	switch {
	// f5 only from a verdict whose keys are already the locked ones: valid -> f5 would leave R's secrets on the air
	// (that close is SL-3's: closed, drop wireless-verified, wifi down)
	case v.Code == rstore.F5 && (cur == rstore.FactoryPending || cur == F1 || cur == rstore.F5):
	case v.Code == F1 && cur == rstore.FactoryPending:
	default:
		return fmt.Errorf("converge: runtime verdict %s from %s refused (verdicts only get stricter)", v.Code, cur)
	}
	if err := os.Remove(filepath.Join(e.RunDir, "converged")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := writeVerdict(e, v); err != nil {
		return err
	}
	if err := writeAtomic(e.RunDir, "converged", e.BootID()+"\n"); err != nil {
		return err
	}
	if e.Services != nil {
		e.Services(v, true)
	}
	return nil
}
