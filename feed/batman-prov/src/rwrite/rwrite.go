// Package rwrite is the helper's write core for R (docs/design/255-sl3-write-side.md §3 C1–C7, §5 step 1): the one
// writer of R. It holds R in memory (persisted, read under helper.flock), overlays the closes that could not be
// written (RUNDIR unpersisted.cbor, C3) to give the effective state every decision uses, commits with a
// compare-and-swap on HEAD (C2), refuses what C5 / C7 refuse, and schedules the reboot of a change that needs one
// (C6). What a verb does to R is the caller's (Change.Mutate, Env.ApplyClose); this package never parses a request.
package rwrite

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"batman-prov/cbor"
	"batman-prov/rstore"
)

var (
	// ErrBusy: C7 — an OTA trial boot (everything), OTA armed or a change waiting for its reboot (opens / changes).
	ErrBusy = errors.New("rwrite: busy")
	// ErrStorage: C5 — p5 cannot be written; nothing was done.
	ErrStorage = errors.New("rwrite: p5 cannot be written")
	// ErrPlan: C4 — the boot plan of the new R does not compute; nothing was committed.
	ErrPlan = errors.New("rwrite: the new R does not plan")
)

const (
	unpersistedName = "unpersisted.cbor"
	unpersistedVer  = 1
	retryAfter      = 10 * time.Second // C6: one retry of a failed reboot
	rebootTimeout   = 60 * time.Second // I10: still running this long after the reboot was started = it failed
)

// Close is one close (SL-3 §4: removal of a key or an owner, leave, silence, root reset …), applied by Env.ApplyClose.
type Close struct {
	Kind string
	Arg  []byte
	// Final runs only on a generation this close commits now — never kept in unpersisted.cbor, never replayed by
	// Env.ApplyClose: a step that is no close and carries a fresh secret (owner.remove rotates the advertising key, I9).
	Final func(a *rstore.Auth)
}

// Env is everything outside this package; the helper gives the real ones, tests give fakes.
type Env struct {
	Root, RunDir string
	Lock         func() (func(), error) // helper.flock
	MountRO      func() (func(), error) // p5 read-only at Root (nil: already there)
	MountRW      func() (func(), error) // p5 read-write at Root; an error = p5 cannot be written (C5)
	BootID       func() string
	Trial        func() bool // this is an OTA trial boot
	OTAArmed     func() bool // tryboot armed or an OTA in progress
	ApplyClose   func(a *rstore.Auth, c Close) error
	Reboot       func() error  // batman-slot reboot committed
	RebootDelay  time.Duration // §5 step 1: the reply leaves first (0: at once)
	After        func(time.Duration) <-chan time.Time
	Commit       func(root, base string, a *rstore.Auth, c *rstore.Cfg) (uint64, error) // nil: rstore.Commit
	Logf         func(format string, a ...any)
}

// Change is one open / change (SL-3 §4).
type Change struct {
	Kind       string // last_op kind
	Op         []byte // last_op op (C9)
	SignerHash []byte
	Reboot     bool                                                                   // takes effect at the next boot (§5)
	Mutate     func(a *rstore.Auth, c *rstore.Cfg) (*rstore.Auth, *rstore.Cfg, error) // on copies of the effective state
	Plan       func(a *rstore.Auth, c *rstore.Cfg) error                              // C4 (nil: none)
	Identity   string                                                                 // the claim: /v2/identity/node_id when absent
	Delay      time.Duration                                                          // the reboot's delay (0: Env.RebootDelay); network.switch: 20 s
}

// Reply of a committed change.
type Reply struct {
	Gen      uint64
	Reboot   bool
	RebootIn time.Duration // reboot_in_s of the reply
	Dup      bool          // C9: the same change already waits for its reboot; nothing was done again
	ApplyMax time.Duration // set by the caller when the change is applied in this boot: apply_max_s of the reply
}

// Store is R as the helper holds it.
type Store struct {
	env      Env
	base     string
	a        *rstore.Auth
	c        *rstore.Cfg
	unp      []Close
	degraded bool // unpersisted.cbor was broken this boot: silence only (I9)
	wasReset bool // this helper committed a factory reset (Reset): its reboot is scheduled

	stop chan struct{}
	wg   sync.WaitGroup

	armMu sync.Mutex // after env.Lock, never before it
	arm   *arm       // the reboot that is scheduled now (deadman.go)
}

// Open reads HEAD and unpersisted.cbor (C1) and, when this boot committed a change that is still waiting for its
// reboot (the helper died in between: N50), schedules that reboot again.
func Open(env Env) (*Store, error) {
	if env.Commit == nil {
		env.Commit = rstore.Commit
	}
	if env.Logf == nil {
		env.Logf = func(string, ...any) {}
	}
	if env.After == nil {
		env.After = time.After
	}
	s := &Store{env: env, stop: make(chan struct{})}
	unlock, err := env.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := s.reload(); err != nil {
		return nil, err
	}
	s.readUnpersisted()
	if s.waitingReboot() {
		env.Logf("rwrite: this boot committed a change that has not rebooted yet: rebooting again")
		s.schedule(s.a.LastOp.Op, env.RebootDelay, true) // the reply left long ago: the store delay, not the change own
	}
	return s, nil
}

// Stop ends the reboot scheduler (tests; the helper exits otherwise).
func (s *Store) Stop() {
	select {
	case <-s.stop:
	default:
		close(s.stop)
	}
	s.wg.Wait()
}

// Degraded: this boot only silences (I9).
func (s *Store) Degraded() bool { return s.degraded }

// reload: C1 — persisted from disk (a factory HEAD gives nil auth / cfg).
func (s *Store) reload() error {
	if s.env.MountRO != nil {
		un, err := s.env.MountRO()
		if err != nil {
			return err
		}
		defer un()
	}
	base, a, c, err := rstore.ReadHead(s.env.Root)
	if err != nil {
		return err
	}
	s.base, s.a, s.c = base, a, c
	return nil
}

// Effective is persisted ⊕ unpersisted (copies; the caller may change them).
func (s *Store) Effective() (*rstore.Auth, *rstore.Cfg) { return s.effective(s.unp) }

func (s *Store) effective(unp []Close) (*rstore.Auth, *rstore.Cfg) {
	a, c := cloneAuth(s.a), cloneCfg(s.c)
	if a == nil {
		return nil, c
	}
	for _, cl := range unp {
		if err := s.env.ApplyClose(a, cl); err != nil {
			s.env.Logf("rwrite: an unpersisted close no longer applies: %v", err)
		}
	}
	if s.degraded {
		a.EMCON = true
	}
	return a, c
}

// waitingReboot: last_op pending and committed this boot (§5 table, C7).
func (s *Store) waitingReboot() bool {
	a, _ := s.Effective()
	return a != nil && a.LastOp != nil && a.LastOp.Result == "pending" && a.LastOp.CommitBootID == s.env.BootID()
}

func (s *Store) commit(a *rstore.Auth, c *rstore.Cfg) (uint64, error) {
	g, err := s.env.Commit(s.env.Root, s.base, a, c)
	if err != nil && !errors.Is(err, rstore.ErrAfterCommitPoint) {
		if rerr := s.reload(); rerr != nil { // C1: never decide from a copy that may differ from disk
			s.env.Logf("rwrite: reread after a failed commit: %v", rerr)
		}
		return 0, err
	}
	if err != nil {
		s.env.Logf("rwrite: committed generation %d; %v", g, err) // I4: the new generation is HEAD
	}
	if rerr := s.reload(); rerr != nil {
		s.env.Logf("rwrite: reread after commit: %v", rerr)
	}
	return g, nil
}

// Apply is an open / change: C7, C5, C4, then the commit (with last_op pending when it reboots) and C6.
func (s *Store) Apply(ch Change) (Reply, error) {
	unlock, err := s.env.Lock()
	if err != nil {
		return Reply{}, err
	}
	defer unlock()
	if s.env.Trial() || s.env.OTAArmed() {
		return Reply{}, ErrBusy
	}
	if s.waitingReboot() {
		// C9: the same request (kind and op) again while its first copy waits for the reboot — answered from that
		// copy. The caller decides only after the request is authorized; a change that does not reboot never gets here.
		a, _ := s.Effective()
		if lo := a.LastOp; ch.Reboot && len(ch.Op) > 0 && lo.Kind == ch.Kind && bytes.Equal(lo.Op, ch.Op) {
			return Reply{Gen: lo.Gen, Reboot: true, Dup: true}, nil
		}
		return Reply{}, ErrBusy
	}
	un, err := s.env.MountRW()
	if err != nil {
		return Reply{}, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	defer un()
	a, c := s.Effective()
	a, c, err = ch.Mutate(a, c)
	if err != nil {
		return Reply{}, err
	}
	if a == nil || c == nil {
		return Reply{}, errors.New("rwrite: a change must leave a generation")
	}
	n, err := rstore.NextGen(s.env.Root)
	if err != nil {
		return Reply{}, err
	}
	if ch.Reboot {
		a.LastOp = &rstore.LastOp{Op: ch.Op, Kind: ch.Kind, Result: "pending", Gen: n, SignerHash: ch.SignerHash,
			CommitBootID: s.env.BootID()}
	}
	if ch.Plan != nil {
		if err := ch.Plan(a, c); err != nil {
			return Reply{}, fmt.Errorf("%w: %v", ErrPlan, err)
		}
	}
	if ch.Identity != "" {
		if err := rstore.EnsureIdentity(s.env.Root, ch.Identity); err != nil {
			return Reply{}, err
		}
	}
	g, err := s.commit(a, c)
	if err != nil {
		return Reply{}, err
	}
	s.clearUnpersisted() // C2: their closes are in this generation
	delay := s.env.RebootDelay
	if ch.Delay > 0 {
		delay = ch.Delay
	}
	if ch.Reboot {
		s.schedule(ch.Op, delay, false)
	}
	rep := Reply{Gen: g, Reboot: ch.Reboot}
	if ch.Reboot {
		rep.RebootIn = delay
	}
	return rep, nil
}

// Reset is the owner factory reset's commit (docs/design/255-owner-reset.md §3.3): the same lock, the same refusals
// and the same reboot schedule as Apply — C7 (an OTA trial, OTA armed, a change waiting for its reboot), C5 (p5 cannot
// be written) — then reset-progress and HEAD "gen N" -> "factory N" (rstore.ResetCommit: the single commit point).
// After it the store holds no generation: every read answers as an unclaimed node, and the closes that were held
// unpersisted are dropped with the owner they belonged to. What the request must satisfy (the owner's signature, not
// a member, not silenced) is the caller's.
func (s *Store) Reset() (Reply, error) {
	unlock, err := s.env.Lock()
	if err != nil {
		return Reply{}, err
	}
	defer unlock()
	if s.env.Trial() || s.env.OTAArmed() || s.waitingReboot() {
		return Reply{}, ErrBusy
	}
	if s.a == nil {
		return Reply{}, errors.New("rwrite: R holds no claimed generation")
	}
	un, err := s.env.MountRW()
	if err != nil {
		return Reply{}, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	defer un()
	lg, err := rstore.ResetCommit(s.env.Root, s.base, s.env.BootID())
	if err != nil && !errors.Is(err, rstore.ErrAfterCommitPoint) {
		if rerr := s.reload(); rerr != nil { // C1
			s.env.Logf("rwrite: reread after a failed reset: %v", rerr)
		}
		return Reply{}, err
	}
	if err != nil {
		s.env.Logf("rwrite: factory reset committed (last generation %d); %v", lg, err)
	}
	if rerr := s.reload(); rerr != nil {
		s.env.Logf("rwrite: reread after the reset: %v", rerr)
		s.base, s.a, s.c = fmt.Sprintf("factory %d", lg), nil, nil // what HEAD says now
	}
	s.clearUnpersisted()
	s.wasReset = true
	s.schedule(nil, s.env.RebootDelay, true)
	return Reply{Reboot: true, RebootIn: s.env.RebootDelay}, nil
}

// FactoryHead: R holds no generation (a factory HEAD). As Effective, read without the lock.
func (s *Store) FactoryHead() bool { return s.a == nil && strings.HasPrefix(s.base, "factory ") }

// Dup is C9: the same change (kind, op) already waits for its reboot — the caller answers from it instead of
// checking the request against a state that already has it. Asked only after the request is authorized.
func (s *Store) Dup(kind string, op []byte) (Reply, bool) {
	unlock, err := s.env.Lock()
	if err != nil {
		return Reply{}, false
	}
	defer unlock()
	if len(op) == 0 || !s.waitingReboot() {
		return Reply{}, false
	}
	a, _ := s.Effective()
	if lo := a.LastOp; lo.Kind == kind && bytes.Equal(lo.Op, op) {
		return Reply{Gen: lo.Gen, Reboot: true, Dup: true}, true
	}
	return Reply{}, false
}

// Pending: closes are held in unpersisted.cbor (C3) — not in R yet.
func (s *Store) Pending() bool {
	unlock, err := s.env.Lock()
	if err != nil {
		return false
	}
	defer unlock()
	return len(s.unp) > 0
}

// Flush is C2 for a retried close that has nothing new to do: the closes held unpersisted are committed now when p5
// can be written. It reports whether R has them (true when nothing was held).
func (s *Store) Flush() (bool, error) {
	unlock, err := s.env.Lock()
	if err != nil {
		return false, err
	}
	defer unlock()
	if s.env.Trial() {
		return false, ErrBusy
	}
	if len(s.unp) == 0 || s.a == nil {
		return true, nil
	}
	un, err := s.env.MountRW()
	if err != nil {
		return false, nil
	}
	defer un()
	a, c := s.effective(s.unp)
	if _, err := s.commit(a, c); err != nil {
		s.env.Logf("rwrite: unpersisted closes not committed (%v)", err)
		return false, nil
	}
	s.clearUnpersisted()
	return true, nil
}

// Busy is C7 for an open: an OTA trial, OTA armed, or a change waiting for its reboot — asked before the caller's own
// state checks, so a request that only has to wait is told to retry rather than refused for a state not yet applied.
func (s *Store) Busy() bool {
	unlock, err := s.env.Lock()
	if err != nil {
		return false // Apply takes the lock again and fails there
	}
	defer unlock()
	return s.env.Trial() || s.env.OTAArmed() || s.waitingReboot()
}

// Close is a close: refused only during an OTA trial (C7); runtime() first, then R — committed when p5 can be
// written, else kept in unpersisted.cbor until a later commit or the next reboot (C3). It reports whether R has it.
func (s *Store) Close(cl Close, runtime func() error) (bool, error) {
	unlock, err := s.env.Lock()
	if err != nil {
		return false, err
	}
	defer unlock()
	if s.env.Trial() {
		return false, ErrBusy
	}
	rerr := runtime()
	unp := append(append([]Close(nil), s.unp...), cl)
	if s.a == nil { // factory: nothing in R to close
		return true, rerr
	}
	if un, err := s.env.MountRW(); err == nil {
		a, c := s.effective(unp)
		if cl.Final != nil {
			cl.Final(a)
		}
		_, cerr := s.commit(a, c)
		un()
		if cerr == nil {
			s.clearUnpersisted()
			return true, rerr
		}
		s.env.Logf("rwrite: close not committed (%v): kept unpersisted", cerr)
	}
	s.unp = unp
	if err := s.writeUnpersisted(); err != nil {
		s.env.Logf("rwrite: unpersisted.cbor: %v (the close holds until the helper restarts)", err)
	}
	return false, rerr
}

// schedule: C6 — reboot; on an error retry once after 10 s; a reboot that returns but leaves us running for 60 s
// failed too (I10). A failure is last_op failed(reboot) and clears the wait (the change is in R; any later boot
// applies it). The wait before the reboot is the dead-man of deadman.go: ordered = nobody may move or disarm it.
func (s *Store) schedule(op []byte, delay time.Duration, ordered bool) {
	a := &arm{op: op, d: delay, fired: ordered, kick: make(chan struct{}, 1), cancel: make(chan struct{})}
	s.armMu.Lock()
	s.arm = a
	s.armMu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if s.await(a) && RebootOrFail(s.env.Reboot, s.env.After, 0, s.stop, s.env.Logf) {
			s.rebootFailed(op)
		}
	}()
}

// RebootOrFail is C6's reboot policy, shared with the helper's start-up (a factory reset whose helper died before the
// reboot: docs/design/255-owner-reset.md §3.3): wait delay, reboot; on an error wait 10 s and try once more; a reboot
// that returns without an error but leaves the caller running for 60 s failed too (I10). It returns true when the
// reboot failed, false when stop closed first. It does not return when the reboot works.
func RebootOrFail(reboot func() error, after func(time.Duration) <-chan time.Time, delay time.Duration,
	stop <-chan struct{}, logf func(string, ...any)) bool {
	wait := func(d time.Duration) bool {
		select {
		case <-after(d):
			return true
		case <-stop:
			return false
		}
	}
	if delay > 0 && !wait(delay) {
		return false
	}
	err := reboot()
	if err != nil {
		logf("rwrite: reboot: %v; retrying in %s", err, retryAfter)
		if !wait(retryAfter) {
			return false
		}
		err = reboot()
	}
	if err == nil && !wait(rebootTimeout) {
		return false
	}
	return true
}

func (s *Store) rebootFailed(op []byte) {
	unlock, err := s.env.Lock()
	if err != nil {
		return
	}
	defer unlock()
	a, c := s.Effective()
	if a == nil && s.wasReset {
		// docs/design/255-owner-reset.md §3.3: nothing in R records it (there is no generation). The node stays as it
		// is — unclaimed on the air, refusing a claim — until someone reboots it or cuts the power.
		s.env.Logf("rwrite: the reboot after the factory reset failed twice: giving up; the node finishes the reset at its next boot (reboot it or cut the power)")
		return
	}
	if a == nil || a.LastOp == nil || a.LastOp.Result != "pending" || string(a.LastOp.Op) != string(op) {
		return
	}
	s.env.Logf("rwrite: the scheduled reboot failed: last_op failed(reboot)")
	a.LastOp.Result = "failed(reboot)"
	un, err := s.env.MountRW()
	if err != nil {
		s.env.Logf("rwrite: failed(reboot) not written: %v", err)
		return
	}
	defer un()
	if _, err := s.commit(a, c); err == nil {
		s.clearUnpersisted()
	}
}

// unpersisted.cbor (C3, I9): {1: version, 2: [{1: kind, 2: arg}...]}, root 0600 in the 0700 RUNDIR, tmp → fsync →
// rename. No secret but a root hash goes in here (the closes' arguments).
func (s *Store) readUnpersisted() {
	p := filepath.Join(s.env.RunDir, unpersistedName)
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if unp, ok := decodeUnpersisted(b, err); ok {
		s.unp = unp
		return
	}
	s.env.Logf("rwrite: %s is broken: removed; this boot only silences (I9)", unpersistedName)
	os.Remove(p)
	s.degraded = true
}

func decodeUnpersisted(b []byte, err error) ([]Close, bool) {
	if err != nil || len(b) > 65536 {
		return nil, false
	}
	x, err := cbor.Decode(b)
	if err != nil {
		return nil, false
	}
	m, ok := x.(cbor.Map)
	if !ok || len(m) != 2 {
		return nil, false
	}
	if v, _ := m.Get(1); v != uint64(unpersistedVer) {
		return nil, false
	}
	l, _ := m.Get(2)
	items, ok := l.([]any)
	if !ok {
		return nil, false
	}
	var out []Close
	for _, it := range items {
		e, ok := it.(cbor.Map)
		if !ok || len(e) != 2 {
			return nil, false
		}
		k, _ := e.Get(1)
		a, _ := e.Get(2)
		kind, ok1 := k.(string)
		arg, ok2 := a.([]byte)
		if !ok1 || !ok2 {
			return nil, false
		}
		out = append(out, Close{Kind: kind, Arg: arg})
	}
	return out, true
}

func (s *Store) writeUnpersisted() error {
	var items []any
	for _, c := range s.unp {
		items = append(items, cbor.M(1, c.Kind, 2, c.Arg))
	}
	if items == nil {
		items = []any{}
	}
	b, err := cbor.Encode(cbor.M(1, uint64(unpersistedVer), 2, items))
	if err != nil {
		return err
	}
	p := filepath.Join(s.env.RunDir, unpersistedName)
	tmp := p + ".tmp"
	os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, p)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

func (s *Store) clearUnpersisted() {
	s.unp = nil
	if err := os.Remove(filepath.Join(s.env.RunDir, unpersistedName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.env.Logf("rwrite: remove %s: %v", unpersistedName, err)
	}
}

func cloneAuth(a *rstore.Auth) *rstore.Auth {
	if a == nil {
		return nil
	}
	b, err := a.Encode()
	if err != nil {
		panic(fmt.Sprintf("rwrite: persisted auth does not encode: %v", err)) // decoded from R: cannot happen
	}
	n, err := rstore.DecodeAuth(b)
	if err != nil {
		panic(fmt.Sprintf("rwrite: persisted auth does not decode: %v", err))
	}
	return n
}

func cloneCfg(c *rstore.Cfg) *rstore.Cfg {
	if c == nil {
		return nil
	}
	n := *c
	if c.AP != nil {
		ap := *c.AP
		n.AP = &ap
	}
	return &n
}

// Audit commits the maintenance-mode audit (SL-3 §10, auth.last_maint) on top of the effective state. It is not an
// open: S11 applies nothing of it, so an armed OTA (update.apply commits {exit, ota-reboot} after its arm) and a change
// waiting for its reboot do not refuse it; an OTA trial does (I-4). The closes held unpersisted go in too (C2).
func (s *Store) Audit(m *rstore.LastMaint) error {
	unlock, err := s.env.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if s.env.Trial() {
		return ErrBusy
	}
	if s.a == nil {
		return errors.New("rwrite: R holds no claimed generation")
	}
	un, err := s.env.MountRW()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrStorage, err)
	}
	defer un()
	a, c := s.effective(s.unp)
	cp := *m
	a.LastMaint = &cp
	if _, err := s.commit(a, c); err != nil {
		return err
	}
	s.clearUnpersisted()
	return nil
}

// Facts is the root channel's read of R (ota-gate, SL-3 §9): a change waiting for its report (last_op pending, any
// boot; or failed(reboot) written in an earlier boot: owed) and emcon, of the effective state, under the store's lock (never under the node's mutex, I7).
func (s *Store) Facts() (pending, emcon bool, err error) {
	unlock, err := s.env.Lock()
	if err != nil {
		return false, false, err
	}
	defer unlock()
	a, _ := s.effective(s.unp)
	if a == nil {
		return false, false, errors.New("rwrite: R holds no claimed generation")
	}
	return owed(a.LastOp, s.env.BootID()), a.EMCON, nil
}

// SilenceFacts is status key 16's read (#255 silence design v3 §3.1): want = the effective EMCON (a degraded boot
// forces it); unsaved = want, while the generation R holds does not say so (held in unpersisted.cbor, or forced by a
// degraded boot) — such a silence is gone after a reboot. Another held close alone is not an unsaved silence.
func (s *Store) SilenceFacts() (want, unsaved bool, err error) {
	unlock, err := s.env.Lock()
	if err != nil {
		return false, false, err
	}
	defer unlock()
	a, _ := s.effective(s.unp)
	if a == nil {
		return false, false, errors.New("rwrite: R holds no claimed generation")
	}
	return a.EMCON, a.EMCON && (s.a == nil || !s.a.EMCON), nil
}

// Snapshot is the read-only verbs' read of R (info.*, adv.id, status.get; SL-3 S7 — they read the v1 overlay record
// before): the effective auth under the store's lock, never under the node's mutex. nil = no claimed generation
// (a factory HEAD: an unclaimed node).
func (s *Store) Snapshot() (*rstore.Auth, error) {
	unlock, err := s.env.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	a, _ := s.effective(s.unp)
	return a, nil
}
