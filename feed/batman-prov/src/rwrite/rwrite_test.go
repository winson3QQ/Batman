package rwrite

// SL-3 (docs/design/255-sl3-write-side.md) §3 C1–C7 — the helper's write core. Trace §9: N50 (helper dies after the
// commit, before the reboot), N52 (read-only p5 × close × respawn), N53 offline half (OTA trial × close = EBusy),
// N68 (the scheduled reboot fails), N69 (read-only p5 × open = EStorage, no pending), checklist I1 (overlay order),
// I4 (error after the commit point), I9 (a broken unpersisted.cbor), I10 (reboot timeout). Written before the code.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"batman-prov/rstore"
)

const bootA = "0b6c1c9e-1f3a-4c55-9d8e-2a7b3c4d5e6f"
const bootB = "1b6c1c9e-1f3a-4c55-9d8e-2a7b3c4d5e6f"

var keyOwner = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOwner owner@phone"
var keyTwo = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITwo two@phone"

type rig struct {
	t        *testing.T
	root     string
	run      string
	ro       bool // p5 cannot be mounted read-write
	trial    bool
	armed    bool
	boot     string
	reboots  atomic.Int32
	rcMu     sync.Mutex
	rebootRC []error // one per call; empty = success
	ticks    chan time.Time
	commit   func(root, base string, a *rstore.Auth, c *rstore.Cfg) (uint64, error)
	mu       sync.Mutex
	rw       atomic.Int32 // read-write mounts asked for (N14: a boot with nothing to report asks for none)
}

func newRig(t *testing.T) *rig {
	t.Helper()
	root := t.TempDir()
	v2 := filepath.Join(root, "v2")
	if err := os.MkdirAll(filepath.Join(v2, "identity"), 0o700); err != nil {
		t.Fatal(err)
	}
	body := "batman-r 1\nfactory 0\n"
	if err := os.WriteFile(filepath.Join(v2, "HEAD"), []byte(body+"sum "+sum16(body)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := t.TempDir()
	os.Chmod(run, 0o700)
	return &rig{t: t, root: root, run: run, boot: bootA, ticks: make(chan time.Time, 8)}
}

func (r *rig) env() Env {
	return Env{
		Root: r.root, RunDir: r.run,
		Lock: func() (func(), error) { r.mu.Lock(); return r.mu.Unlock, nil },
		MountRW: func() (func(), error) {
			r.rw.Add(1)
			if r.ro {
				return nil, errors.New("p5 read-only")
			}
			return func() {}, nil
		},
		BootID:     func() string { return r.boot },
		Trial:      func() bool { return r.trial },
		OTAArmed:   func() bool { return r.armed },
		ApplyClose: removeKey,
		Reboot: func() error {
			r.reboots.Add(1)
			r.rcMu.Lock()
			defer r.rcMu.Unlock()
			if len(r.rebootRC) > 0 {
				e := r.rebootRC[0]
				r.rebootRC = r.rebootRC[1:]
				return e
			}
			return nil
		},
		After:  func(time.Duration) <-chan time.Time { return r.ticks },
		Commit: r.commit,
		Logf:   func(string, ...any) {},
	}
}

// removeKey: the test's close — Arg is the ssh line to remove.
func removeKey(a *rstore.Auth, c Close) error {
	if c.Kind != "ssh" {
		return fmt.Errorf("unknown close %q", c.Kind)
	}
	var keep []string
	for _, l := range a.SSHKeys {
		if l != string(c.Arg) {
			keep = append(keep, l)
		}
	}
	a.SSHKeys = keep
	return nil
}

func claimed() (*rstore.Auth, *rstore.Cfg) {
	return &rstore.Auth{Record: []byte{0xa0}, Root: "!", SSHKeys: []string{keyOwner}},
		&rstore.Cfg{Country: "US", Channel: "42"}
}

// seed commits a claimed R directly (what an earlier boot left).
func (r *rig) seed(keys ...string) {
	r.t.Helper()
	a, c := claimed()
	a.SSHKeys = keys
	b, _ := rstore.HeadBase(r.root)
	if _, err := rstore.Commit(r.root, b, a, c); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) open() *Store {
	r.t.Helper()
	s, err := Open(r.env())
	if err != nil {
		r.t.Fatal(err)
	}
	return s
}

func (r *rig) disk() *rstore.Auth {
	r.t.Helper()
	_, a, _, err := rstore.ReadHead(r.root)
	if err != nil {
		r.t.Fatal(err)
	}
	return a
}

func addKey(k string) func(a *rstore.Auth, c *rstore.Cfg) (*rstore.Auth, *rstore.Cfg, error) {
	return func(a *rstore.Auth, c *rstore.Cfg) (*rstore.Auth, *rstore.Cfg, error) {
		a.SSHKeys = append(a.SSHKeys, k)
		return a, c, nil
	}
}

func ch(kind string, reboot bool, mut func(*rstore.Auth, *rstore.Cfg) (*rstore.Auth, *rstore.Cfg, error)) Change {
	return Change{Kind: kind, Op: bytes.Repeat([]byte{7}, 32), Reboot: reboot, Mutate: mut}
}

func has(a *rstore.Auth, k string) bool {
	for _, l := range a.SSHKeys {
		if l == k {
			return true
		}
	}
	return false
}

// C3 + N52 (unit half): a close with p5 read-only takes effect in memory, is kept in RUNDIR across a helper respawn,
// and says persisted=false; R on disk is unchanged.
func TestCloseReadOnlyP5SurvivesRespawn(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner, keyTwo)
	s := r.open()
	r.ro = true
	ran := false
	persisted, err := s.Close(Close{Kind: "ssh", Arg: []byte(keyTwo)}, func() error { ran = true; return nil })
	if err != nil || persisted || !ran {
		t.Fatalf("persisted %v err %v runtime ran %v", persisted, err, ran)
	}
	if !has(r.disk(), keyTwo) {
		t.Fatal("R changed on a read-only p5")
	}
	a, _ := r.open().Effective() // the respawned helper
	if has(a, keyTwo) {
		t.Fatal("the removed key is back after a helper respawn (unpersisted.cbor not read)")
	}
	st, err := os.Stat(filepath.Join(r.run, "unpersisted.cbor"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("unpersisted.cbor: %v %v", st, err)
	}
}

// C2 + I1: a later successful commit carries the unpersisted close into R, and the verb runs on persisted ⊕
// unpersisted (adding a key does not bring the removed one back); then unpersisted.cbor is gone.
func TestOverlayOrderI1(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner, keyTwo)
	s := r.open()
	r.ro = true
	if _, err := s.Close(Close{Kind: "ssh", Arg: []byte(keyTwo)}, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	r.ro = false
	const keyThree = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIThree three@phone"
	if _, err := s.Apply(ch("ssh", false, addKey(keyThree))); err != nil {
		t.Fatal(err)
	}
	d := r.disk()
	if has(d, keyTwo) || !has(d, keyThree) || !has(d, keyOwner) {
		t.Fatalf("R keys %v: want owner + three, not two", d.SSHKeys)
	}
	if _, err := os.Stat(filepath.Join(r.run, "unpersisted.cbor")); err == nil {
		t.Fatal("unpersisted.cbor left after its close reached R")
	}
}

// C3: with p5 writable the close is committed at once and the reply says persisted=true.
func TestClosePersisted(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner, keyTwo)
	s := r.open()
	persisted, err := s.Close(Close{Kind: "ssh", Arg: []byte(keyTwo)}, func() error { return nil })
	if err != nil || !persisted || has(r.disk(), keyTwo) {
		t.Fatalf("persisted %v err %v disk %v", persisted, err, r.disk().SSHKeys)
	}
}

// C7 + N53 (offline half): during an OTA trial every change is EBusy, closes included, and the runtime part of a
// close does not run.
func TestTrialRefusesEverything(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner, keyTwo)
	r.trial = true
	s := r.open()
	ran := false
	if _, err := s.Close(Close{Kind: "ssh", Arg: []byte(keyTwo)}, func() error { ran = true; return nil }); !errors.Is(err, ErrBusy) || ran {
		t.Fatalf("close in trial: %v (runtime ran %v)", err, ran)
	}
	if _, err := s.Apply(ch("ssh", false, addKey("x"))); !errors.Is(err, ErrBusy) {
		t.Fatalf("open in trial: %v", err)
	}
}

// C5 + N69: an open with p5 not writable is EStorage before anything is computed: no pending, no reboot.
func TestOpenReadOnlyP5IsEStorage(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	s := r.open()
	r.ro = true
	called := false
	_, err := s.Apply(ch("settings", true, func(a *rstore.Auth, c *rstore.Cfg) (*rstore.Auth, *rstore.Cfg, error) {
		called = true
		return a, c, nil
	}))
	if !errors.Is(err, ErrStorage) || called || r.reboots.Load() != 0 {
		t.Fatalf("err %v mutate called %v reboots %d", err, called, r.reboots.Load())
	}
	if a, _ := s.Effective(); a.LastOp != nil {
		t.Fatal("a pending was left")
	}
	r.ro = false
	if _, err := s.Apply(ch("settings", true, addKey(keyTwo))); err != nil {
		t.Fatalf("the next open after p5 came back: %v (pending stuck?)", err)
	}
}

// C4: a plan that does not compute is EState{plan} and R is unchanged.
func TestPlanFailureCommitsNothing(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	s := r.open()
	before, _ := rstore.HeadBase(r.root)
	c := ch("join", true, addKey(keyTwo))
	c.Plan = func(*rstore.Auth, *rstore.Cfg) error { return errors.New("a member node without a mesh interface") }
	if _, err := s.Apply(c); !errors.Is(err, ErrPlan) {
		t.Fatalf("err %v", err)
	}
	if after, _ := rstore.HeadBase(r.root); after != before || r.reboots.Load() != 0 {
		t.Fatal("committed or rebooted after a failed plan")
	}
}

// §5 step 1 + C6: an open that needs a reboot commits last_op pending (this boot's id, the next generation) and
// schedules the reboot; a second open meanwhile is EBusy, a close is not.
func TestOpenSchedulesRebootAndBlocksNext(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner, keyTwo)
	s := r.open()
	want, _ := rstore.NextGen(r.root)
	rep, err := s.Apply(ch("settings", true, addKey("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAINew new")))
	if err != nil {
		t.Fatal(err)
	}
	lo := r.disk().LastOp
	if lo == nil || lo.Result != "pending" || lo.CommitBootID != bootA || lo.Gen != want || lo.Kind != "settings" {
		t.Fatalf("last_op %+v (want pending, boot A, gen %d)", lo, want)
	}
	if rep.Gen != want || !rep.Reboot {
		t.Fatalf("reply %+v", rep)
	}
	waitFor(t, func() bool { return r.reboots.Load() == 1 })
	other := Change{Kind: "settings", Op: bytes.Repeat([]byte{8}, 32), Reboot: true, Mutate: addKey("x")} // C9: another op
	if _, err := s.Apply(other); !errors.Is(err, ErrBusy) {
		t.Fatalf("a second open before the reboot: %v", err)
	}
	if _, err := s.Close(Close{Kind: "ssh", Arg: []byte(keyTwo)}, func() error { return nil }); err != nil {
		t.Fatalf("a close before the reboot: %v", err)
	}
	s.Stop()
}

// C7: OTA armed refuses an open, not a close.
func TestOTAArmedRefusesOpen(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner, keyTwo)
	r.armed = true
	s := r.open()
	if _, err := s.Apply(ch("ssh", false, addKey("x"))); !errors.Is(err, ErrBusy) {
		t.Fatalf("open with OTA armed: %v", err)
	}
	if _, err := s.Close(Close{Kind: "ssh", Arg: []byte(keyTwo)}, func() error { return nil }); err != nil {
		t.Fatalf("close with OTA armed: %v", err)
	}
}

// N50: the helper dies after the commit, before the reboot: the respawned helper (same boot) schedules it again; a
// different boot (the reboot happened) does not.
func TestRespawnReschedulesReboot(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	r.rebootRC = []error{errHelperDied} // the first helper never gets to reboot
	s := r.open()
	if _, err := s.Apply(ch("settings", true, addKey(keyTwo))); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return r.reboots.Load() >= 1 })
	s.Stop()
	before := r.reboots.Load()
	s2 := r.open() // same boot id
	waitFor(t, func() bool { return r.reboots.Load() > before })
	s2.Stop()
	r.boot = bootB
	before = r.reboots.Load()
	s3 := r.open()
	time.Sleep(50 * time.Millisecond)
	if r.reboots.Load() != before {
		t.Fatal("rebooted again on the boot after the commit (that boot reports, it does not reboot)")
	}
	s3.Stop()
}

var errHelperDied = errors.New("helper died (test)")

// C6 + N68 + I10: the reboot fails (an error, then again after the retry) → last_op failed(reboot), the mark is
// cleared and the next open is not EBusy. A reboot that "succeeds" but the node is still up after 60 s is the same.
func TestRebootFailure(t *testing.T) {
	for name, rc := range map[string][]error{
		"error twice":      {errors.New("rc 1"), errors.New("rc 1")},
		"no reboot in 60s": nil,
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.seed(keyOwner)
			r.rebootRC = rc
			s := r.open()
			if _, err := s.Apply(ch("settings", true, addKey(keyTwo))); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 3; i++ { // the 10 s retry wait and / or the 60 s timeout
				r.ticks <- time.Now()
			}
			waitFor(t, func() bool { lo := r.disk().LastOp; return lo != nil && lo.Result == "failed(reboot)" })
			if _, err := s.Apply(ch("ssh", false, addKey("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIN3 n3"))); err != nil {
				t.Fatalf("an open after failed(reboot): %v", err)
			}
			s.Stop()
		})
	}
}

// I4: Commit returns ErrAfterCommitPoint → the change counts as done (reply, reboot scheduled), the store rereads HEAD.
func TestErrorAfterCommitPointCarriesOn(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	r.commit = func(root, base string, a *rstore.Auth, c *rstore.Cfg) (uint64, error) {
		g, err := rstore.Commit(root, base, a, c)
		if err != nil {
			return g, err
		}
		return g, fmt.Errorf("%w: reclaim (test)", rstore.ErrAfterCommitPoint)
	}
	s := r.open()
	if _, err := s.Apply(ch("settings", true, addKey(keyTwo))); err != nil {
		t.Fatalf("err %v", err)
	}
	waitFor(t, func() bool { return r.reboots.Load() == 1 })
	if a, _ := s.Effective(); !has(a, keyTwo) {
		t.Fatal("the store does not hold the committed generation")
	}
	s.Stop()
}

// C1: a commit that fails (ErrStale: HEAD moved under us) rereads HEAD from disk; the next request works on it.
func TestStaleRereads(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner)
	s := r.open()
	r.seed(keyOwner, keyTwo) // another writer (cannot happen under helper.flock; models a stale memory copy)
	if _, err := s.Apply(ch("ssh", false, addKey("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIN4 n4"))); !errors.Is(err, rstore.ErrStale) {
		t.Fatalf("err %v", err)
	}
	if a, _ := s.Effective(); !has(a, keyTwo) {
		t.Fatal("memory not reread after a failed commit")
	}
}

// I9: a broken unpersisted.cbor → logged, removed, and this boot only enters silence (in memory: EMCON); owners and
// keys stay as R says, R is not written.
func TestBrokenUnpersisted(t *testing.T) {
	r := newRig(t)
	r.seed(keyOwner, keyTwo)
	before, _ := rstore.HeadBase(r.root)
	os.WriteFile(filepath.Join(r.run, "unpersisted.cbor"), []byte("junk"), 0o600)
	s := r.open()
	a, _ := s.Effective()
	if !a.EMCON || !has(a, keyTwo) || !s.Degraded() {
		t.Fatalf("emcon %v key two kept %v degraded %v", a.EMCON, has(a, keyTwo), s.Degraded())
	}
	if after, _ := rstore.HeadBase(r.root); after != before {
		t.Fatal("R written")
	}
	if _, err := os.Stat(filepath.Join(r.run, "unpersisted.cbor")); err == nil {
		t.Fatal("the broken file was kept")
	}
	if strings.Contains(fmt.Sprint(a.SSHKeys), "junk") {
		t.Fatal("junk read")
	}
}

func waitFor(t *testing.T, f func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if f() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func sum16(body string) string {
	h := sha256.Sum256([]byte(body))
	return hex.EncodeToString(h[:])[:16]
}
