package node

// SL-3 (docs/design/255-sl3-write-side.md): on a #255 helper R is the state. The helper's record is the effective
// state of R (rwrite: HEAD ⊕ unpersisted closes, C1), and a verb that changes it commits a generation through rwrite
// instead of writing the v1 record (S3: claim.verify; S4: every other state-changing verb, sl3verbs.go). A verb not
// on R is refused on an R helper (a v1 write would be undone by the next S11 — a change the owner was told happened).

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net"
	"time"

	"batman-prov/cbor"
	"batman-prov/ckeys"
	"batman-prov/provstore"
	"batman-prov/rstore"
	"batman-prov/rwrite"
)

// RSource wires R into the node (nil = the v1 path).
type RSource struct {
	Store *rwrite.Store
	// Plan is C4: the boot plan S11 would make of the new generation (ckeys.Plan against the live uci).
	Plan func(a *rstore.Auth, c *rstore.Cfg) error
	// Seed gives what a claim puts in the first generation that no request carries: cfg (the non-member country and
	// channel the node runs now, SL-3 §2) and the ssh keys (the rom's lab keys on a bench rom, none on a production
	// rom — valid applies exactly R's keys).
	Seed func() (*rstore.Cfg, []string, error)
	// HostKeys makes the node's SSH host keys for a claim (S8 §3): all of them or an error. nil = not wired: the
	// claim is refused (never a claimed node without keys).
	HostKeys func() ([]rstore.HostKey, error)
	// S4 runtime parts (§4, §7, I12); nil = none.
	Access          func(root string, keys []string) error // root's shadow field and authorized_keys, exactly
	EndRootSessions func() (int, error)                    // end every root dropbear session (pidfd)
	RadioDown       func(all bool) error                   // all: every radio (silence); else the HaLow mesh radio (leave)
	AfterReply      func(f func())                         // I12: f runs once the reply has left (nil: after 3 s)
	// #255 radio silence (design 255-silence-design-v3 §3.2, §5.1): the close steps of silence.enter; nil = not wired.
	// RadioClosed(true, why) writes RUNDIR/closed and drops the wireless seal, so that no radio setup passes the
	// wireless gate again this boot; RadioClosed(false, "") drops RUNDIR/closed (silence.exit). OnAir reports whether
	// the kernel may still have a wireless interface up — true also when the kernel cannot be read. LinksDown sets
	// every wireless interface that is up down (the read-back's second try).
	RadioClosed func(on bool, why string) error
	OnAir       func() bool
	// #463 (docs/design/463-address-plan-design-v3.md): eth0's MAC (the claim derives the node's address from it);
	// the IPv4 addresses the kernel has on br-ahwlan (status key 17). nil = not wired.
	EthMAC   func() (net.HardwareAddr, error)
	KernAddr func() ([]string, error)
	LinksDown   func() error
	// #255 runtime apply (docs/design/255-radio-owner-design-v3.md §5.1): Runtime is H2 — the helper can apply a change
	// in this boot (its uci save directory is its own and holds no staged delta, this is not a degraded boot); Applier
	// starts the applier of a committed change (kind, op) after startDelay and calls Node.ApplyDone when the change is
	// published or has failed. Either nil, or Runtime false: an open reboots as before.
	Runtime func() bool
	Applier func(kind string, op []byte, startDelay time.Duration)
	// S6 (§10): batman-slot power-ok (nil: no check), uptime (s) and this boot's id for maintenance mode (nil: refused)
	PowerOK func() error
	Uptime  func() uint64
	Boot    func() string
	// #174 time.set (timeset.go); nil = the verb answers E_UNSUPPORTED
	Time *TimeOps
}

// SetR makes R the node's state (#255 helper). src.Store may be nil until R can be read (SetRStore): the R verbs are
// refused meanwhile — the node never falls back to the v1 path.
func (n *Node) SetR(src RSource) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.r = &src
	n.gateR.Store(n.r)
	n.gateStore.Store(src.Store)
}

// SetRStore gives the node its opened store.
func (n *Node) SetRStore(st *rwrite.Store) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.r != nil {
		n.r.Store = st
		n.gateStore.Store(st)
	}
}

// SetRApply wires the runtime apply (#255): H2's answer and the applier's start. Without it every open reboots.
func (n *Node) SetRApply(runtime func() bool, applier func(kind string, op []byte, startDelay time.Duration)) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.r != nil {
		n.r.Runtime, n.r.Applier = runtime, applier
	}
}

// OTABusy: an OTA is being written or uploaded (C7's "OTA in progress").
func (n *Node) OTABusy() bool { return n.otaBusy() }

// expectedDown: §5 step 1 — the app shows the node as rebooting this long.
const expectedDown = 150 * time.Second

// state-changing verbs on R (S3 claim.verify, S4 the rest)
var rVerbs = map[string]bool{"claim.verify": true, "claim.replay": true, "net.apply": true, "network.leave": true,
	"owner.add": true, "owner.remove": true, "settings.set": true, "root_password.reset": true, "ssh_keys.set": true,
	"silence.enter": true, "silence.exit": true, "maint.enter": true, "maint.exit": true, "reset": true,
	"time.set": true, "addr.repick": true}

// rRecord: the record of R's effective state; a factory HEAD is an unclaimed node.
func (n *Node) rRecord() (*provstore.Record, *Error) {
	a, _ := n.r.Store.Effective()
	if a == nil {
		return &provstore.Record{State: provstore.Unclaimed}, nil
	}
	rec, err := provstore.Decode(a.Record)
	if err != nil {
		return nil, fail(EUnsupported, "R record: %v", err)
	}
	return rec, nil
}

// dispatchR is dispatch on an R helper, after the trial and verdict gates.
func (n *Node) dispatchR(verb string, a cbor.Map) (cbor.Map, *Error) {
	if stateChanging[verb] && !rVerbs[verb] {
		return nil, fail(EState, "#255: %s is not on R yet", verb)
	}
	if n.r.Store == nil { // R not readable yet (the helper retries): nothing that needs the record answers
		if verb == "nonce" {
			return n.newNonce(a)
		}
		return nil, fail(EStorage, "#255: R is not readable yet")
	}
	// docs/design/255-owner-reset.md §3.3 (the one new rule): after a factory reset's commit and before its reboot,
	// HEAD is factory while this boot's verdict is still valid. The record reads unclaimed and the verdict gate lets
	// everything through, so a claim would put a generation back on a node about to lock itself. Nothing that changes
	// state or needs an owner answers. Both facts are read now (the store's HEAD, RUNDIR's verdict), no flag is kept:
	// a restarted helper refuses the same way.
	if (stateChanging[verb] || ownerOpType[verb] != "") && n.R2Verdict != nil && n.r.Store.FactoryHead() &&
		n.R2Verdict() == "valid" {
		return nil, fail(EState, "factory reset committed, waiting for the reboot — %s refused", verb)
	}
	rec, e := n.rRecord()
	if e != nil && verb != "nonce" {
		return nil, e
	}
	switch verb {
	case "info.counter":
		if e := onlyKeys(a); e != nil {
			return nil, e
		}
		return cbor.M(1, rec.ClaimedCounter), nil
	case "nonce":
		return n.newNonce(a)
	case "sign.ecdh_proof", "sign.peer":
		return n.sign(verb, a)
	case "psks.get":
		if e := onlyKeys(a); e != nil {
			return nil, e
		}
		if !n.psksRate.take(n.now()) {
			return nil, fail(ERate, "psks.get: 1/s")
		}
		return n.psks(rec)
	case "claim.verify":
		return n.claimVerifyR(rec, a)
	case "claim.replay":
		return n.claimReplayR(rec, a)
	case "net.apply", "network.leave", "owner.add", "owner.remove", "settings.set", "root_password.reset",
		"ssh_keys.set", "silence.enter", "silence.exit", "maint.enter", "maint.exit", "reset", "time.set",
		"diag.bundle", "update.prepare", "update.apply", "bulk.open", "bulk.close", "addr.repick":
		return n.ownerOpR(verb, rec, a)
	}
	return nil, fail(ESchema, "unknown verb %q", verb)
}

// rErr maps rwrite's refusals to the helper codes (C7 EBusy, C5 EStorage, C4 EState{plan}).
func rErr(err error) *Error {
	switch {
	case errors.Is(err, rwrite.ErrBusy):
		return fail(EBusy, "%v", err)
	case errors.Is(err, rwrite.ErrStorage):
		return fail(EStorage, "%v", err)
	case errors.Is(err, rwrite.ErrPlan):
		return fail(EState, "plan: %v", err)
	case errors.Is(err, ckeys.ErrNoMeshRadio):
		// #255 (45d7, 2026-12-14): the claim's seed found no HaLow mesh interface; the app says it will not help to wait
		return failR(EApply, ReasonNoMeshRadio, "%v", err)
	}
	return fail(EApply, "%v", err)
}

// claimVerifyR: §4 "開 / 改，要重開" — the first generation: the claimed record, root's hash of the password handed
// out, the seed; C4 plan, commit with last_op {claim, pending}, reboot. S11 applies it at the next boot (the lock,
// the password, the services); nothing is written at runtime.
func (n *Node) claimVerifyR(rec *provstore.Record, a cbor.Map) (cbor.Map, *Error) {
	ownerPub, encPub, e := n.claimCheck(rec, a)
	if e != nil {
		return nil, e
	}
	tag, adv, pw := rnd(32), rnd(32), genPassword()
	hash, err := n.Sys.CryptPassword(pw)
	if err != nil {
		return nil, fail(EApply, "crypt: %v", err)
	}
	raw, err := cbor.Encode(a)
	if err != nil {
		return nil, fail(ESchema, "%v", err)
	}
	op := sha256.Sum256(raw)
	runtime, start, arm, max := n.openMode(0)
	rep, err := n.r.Store.Apply(rwrite.Change{
		Kind: "claim", Op: op[:], Reboot: true, Plan: n.r.Plan, Identity: n.KS.DeviceID(), Delay: arm,
		Mutate: func(cur *rstore.Auth, _ *rstore.Cfg) (*rstore.Auth, *rstore.Cfg, error) {
			if cur != nil {
				return nil, nil, errors.New("R already holds a generation")
			}
			c, keys, err := n.r.Seed()
			if err != nil {
				return nil, nil, err
			}
			// S8 §3: the host keys, made now — after every check of the request and the store's own refusals
			// (trial, busy, read-only p5), inside the commit they belong to
			if n.r.HostKeys == nil {
				return nil, nil, errors.New("host keys: no generator wired")
			}
			hk, err := n.r.HostKeys()
			if err != nil {
				return nil, nil, err
			}
			if len(hk) == 0 {
				return nil, nil, errors.New("host keys: none made")
			}
			next := provstore.Record{State: provstore.Claimed, RadioManaged: true, ClaimedCounter: rec.ClaimedCounter + 1,
				Owners: []provstore.Owner{{Pub: ownerPub, EncPub: encPub, TagKey: tag}}, AdvOwnerKey: adv}
			enc, err := next.Encode()
			if err != nil {
				return nil, nil, err
			}
			return &rstore.Auth{Record: enc, Root: hash, SSHKeys: keys, HostKeys: hk, Cont: n.claimCont()}, c, nil
		},
	})
	if err != nil {
		return nil, rErr(err)
	}
	if runtime {
		n.startApply("claim", op[:], rep, start)
		return cbor.M(1, tag, 2, adv, 3, pw, 4, op[:], 6, uint64(expectedDown/time.Second), 8, uint64(max/time.Second)), nil
	}
	n.Log("claim committed to R generation %d; rebooting in %s", rep.Gen, rep.RebootIn)
	return cbor.M(1, tag, 2, adv, 3, pw, 4, op[:], 5, uint64(rep.RebootIn/time.Second), 6,
		uint64(expectedDown/time.Second)), nil
}

// claimCont: the address group a claim writes (#463 design v3 §5.1, trace W5, Z7): derived from eth0's MAC; when the
// MAC cannot be read, a random one (the design's one fail-open: an address is not a security boundary, and a claim
// must not fail over it), and the reason is logged.
func (n *Node) claimCont() *rstore.Cont {
	var mac net.HardwareAddr
	err := errors.New("no reader wired")
	if n.r.EthMAC != nil {
		mac, err = n.r.EthMAC()
	}
	if err == nil {
		if a, derr := ckeys.DeriveAddr(mac); derr == nil {
			return &rstore.Cont{Addr: a}
		} else {
			err = derr
		}
	}
	a, rerr := ckeys.RandomAddr(rand.Reader)
	if rerr != nil {
		n.Log("claim: no address (eth0: %v; random: %v): the back-fill derives one", err, rerr)
		return nil
	}
	n.Log("claim: eth0's MAC not read (%v): a random address", err)
	return &rstore.Cont{Addr: a}
}
