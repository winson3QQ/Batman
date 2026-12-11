package converge

// The runtime transaction (#255, docs/design/255-radio-owner-design-v3.md §5.2 A1–A9, §5.3): a generation that is
// already committed to R is applied in this boot by running the boot's own steps again, and the verdict follows it.
// This is the only place where a verdict gets looser at runtime, and it does so only at its tail, after it has
// verified from stored values what it is about to publish. Every other outcome leaves `converged` absent — the gate
// closed — for the reboot the Store armed at the commit.

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"batman-prov/rstore"
)

// verdictMu: one writer of this boot's verdict at a time in a process (Boot, SetVerdict, Apply).
var verdictMu sync.Mutex

// Outcome of Apply.
type Outcome string

const (
	Published Outcome = "published" // the new verdict is written and `converged` is back
	OutF0     Outcome = "f0"        // nothing was written (the window may have opened)
	OutF1     Outcome = "f1"        // the access files are locked; no seal
	OutF2     Outcome = "f2"        // the new generation is applied and sealed; the radios are in an unknown state
	Fired     Outcome = "fired"     // the dead-man fired first: nothing was published
)

// Runtime is what the applier gives; every func is called at most as often as the steps say and carries its own time
// limit (the caller's: converge only bounds stage 1, by Env.Timeout).
type Runtime struct {
	Op        []byte                 // last_op op of the change being applied
	Settle    func() error           // A2: every radio is settled in netifd
	Identity  func() error           // A3: the live identity can be read (nil: nothing to read)
	Lock      func() (func(), error) // helper.flock, around stage 1 (A5)
	Staged    func() error           // uci's save directory is ours and holds no staged delta (nil = it is)
	LockFiles func() error           // F1: root's password field and authorized_keys as the locked plan has them
	Radio     func() error           // A8
	Extend    func() bool            // A9: Store.Extend(op, T_JUDGE)
}

// Apply runs A1–A9 and returns how far it got. It never returns with a looser verdict unless it returns Published.
// On anything else the caller orders the reboot (Store.RebootNow).
func Apply(e Env, rt Runtime) (out Outcome) {
	verdictMu.Lock()
	defer verdictMu.Unlock()
	out = OutF0 // the class of a failure of the step that is running
	defer func() {
		if p := recover(); p != nil {
			e.Log("runtime apply: panic in the %s part: %v", out, p)
			if out == OutF1 {
				lockFiles(e, rt)
			}
		}
	}()
	fail := func(class Outcome, format string, a ...any) Outcome {
		e.Log("runtime apply: %s: "+format, append([]any{class}, a...)...)
		if class == OutF1 {
			lockFiles(e, rt)
		}
		return class
	}

	// A1
	if err := checkRunDir(e.RunDir); err != nil {
		return fail(OutF0, "RUNDIR: %v", err)
	}
	v0, why := ReadSettled(e.RunDir, e.BootID())
	if v0 != F1 && v0 != rstore.Valid {
		return fail(OutF0, "not from %s %s", v0, why)
	}
	valid := rstore.Verdict{Code: rstore.Valid}
	// A2, A3
	if err := rt.Settle(); err != nil {
		return fail(OutF0, "radios not settled: %v", err)
	}
	if rt.Identity != nil {
		if err := rt.Identity(); err != nil {
			return fail(OutF0, "live identity: %v", err)
		}
	}
	// A4: the window opens (the boot's order: converged, then the seal)
	if err := os.Remove(filepath.Join(e.RunDir, "converged")); err != nil {
		return fail(OutF0, "converged: %v", err)
	}
	if err := os.Remove(filepath.Join(e.RunDir, VerifiedFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fail(OutF0, "%s: %v", VerifiedFile, err)
	}
	// A5
	out = OutF1
	if err := stage1Once(e, rt); err != nil {
		return fail(OutF1, "stage 1: %v", err)
	}
	// A6
	out = OutF0
	if err := staged(rt); err != nil {
		return fail(OutF0, "before the keys: %v", err)
	}
	out = OutF1
	if err := e.Keys(valid); err != nil {
		return fail(OutF1, "carried keys: %v", err)
	}
	// A7: one read-back; the boot's lock-down loop is not used here (it commits uci and seals a locked plan)
	if e.Verify == nil || e.WirelessHash == nil {
		return fail(OutF1, "no read-back wired")
	}
	if sealed, err := verifyAndSeal(e, valid); !sealed {
		return fail(OutF1, "read-back: %v", err)
	}
	// A8
	out = OutF2
	if err := rt.Radio(); err != nil {
		return fail(OutF2, "radio: %v", err)
	}
	// A9 (1): from stored values, not from what the steps above returned
	if err := reverify(e, rt, v0); err != nil {
		return fail(OutF2, "before publishing: %v", err)
	}
	// A9 (2)
	if !rt.Extend() {
		e.Log("runtime apply: the reboot is already ordered: nothing published")
		return Fired
	}
	// A9 (3): two RUNDIR writes, no exec
	if err := writeVerdict(e, valid); err != nil {
		return fail(OutF2, "verdict: %v", err)
	}
	if err := writeAtomic(e.RunDir, "converged", e.BootID()+"\n"); err != nil {
		return fail(OutF2, "converged: %v", err)
	}
	return Published
}

func staged(rt Runtime) error {
	if rt.Staged == nil {
		return nil
	}
	return rt.Staged()
}

func lockFiles(e Env, rt Runtime) {
	defer func() {
		if p := recover(); p != nil {
			e.Log("runtime apply: locking the access files: panic: %v", p)
		}
	}()
	if err := rt.LockFiles(); err != nil {
		e.Log("runtime apply: locking the access files failed: %v (the reboot locks down)", err)
	}
}

// stage1Once is A5: one stage 1 under the helper's lock; RUNDIR/r is replaced only by a valid generation that contains
// this op (its last_op is the op, pending).
func stage1Once(e Env, rt Runtime) error {
	unlock, err := rt.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	work, err := os.MkdirTemp(e.RunDir, "r.new.")
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(work)
		}
	}()
	v, _ := readInto(e, work) // once: a reader that timed out or crashed gives f5 internal
	if v.Code != rstore.Valid {
		return fmt.Errorf("verdict %s %s", v.Code, v.Reason)
	}
	if err := HoldsOp(work, rt.Op); err != nil {
		return err
	}
	old := filepath.Join(e.RunDir, WorkDir)
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	if err := os.Rename(work, old); err != nil {
		return err
	}
	keep = true
	return nil
}

// HoldsOp: the working copy in dir is of a generation whose last_op is op, pending (§5.3 "內含這個 op": not by
// generation number — an Audit may have added one).
func HoldsOp(dir string, op []byte) error {
	a, _, err := rstore.LoadWork(dir)
	if err != nil {
		return err
	}
	if len(op) == 0 || a.LastOp == nil || a.LastOp.Result != "pending" || !bytes.Equal(a.LastOp.Op, op) {
		return errors.New("the working copy does not hold this change as pending")
	}
	return nil
}

// reverify is §5.3 (a)–(f) and the second hash.
func reverify(e Env, rt Runtime, v0 string) error {
	bid := e.BootID()
	if c, why := ReadVerdict(e.RunDir, bid); c != v0 { // (a)
		return fmt.Errorf("(a) the verdict is %s %s, was %s", c, why, v0)
	}
	if _, err := os.Lstat(filepath.Join(e.RunDir, "converged")); !errors.Is(err, fs.ErrNotExist) { // (b)
		return errors.New("(b) converged is present")
	}
	h1, err := e.WirelessHash()
	if err != nil || h1 == "" {
		return fmt.Errorf("(c) wireless hash: %v", err)
	}
	seal, err := os.ReadFile(filepath.Join(e.RunDir, VerifiedFile)) // (c)
	if err != nil || string(seal) != bid+" "+h1+"\n" {
		return errors.New("(c) the seal is not this boot's seal of the wireless file as it is now")
	}
	if err := HoldsOp(filepath.Join(e.RunDir, WorkDir), rt.Op); err != nil { // (d)
		return fmt.Errorf("(d) %v", err)
	}
	if err := staged(rt); err != nil { // (e)
		return fmt.Errorf("(e) %v", err)
	}
	if err := e.Verify(rstore.Verdict{Code: rstore.Valid}); err != nil { // (f)
		return fmt.Errorf("(f) the plan of valid is not empty: %v", err)
	}
	if h2, err := e.WirelessHash(); err != nil || h2 != h1 {
		return errors.New("the wireless file changed during the re-verify")
	}
	return nil
}
