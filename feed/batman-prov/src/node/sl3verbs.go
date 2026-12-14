package node

// SL-3 S4 (docs/design/255-sl3-write-side.md §3, §4, §7): the owner-op verbs on R.
//   - open, reboots (net.apply network/join, settings.set, silence.exit): authorize → check the body → C9 (the same
//     request already waiting for its reboot is answered from it) → C7 busy → state checks → C4 plan, commit with last_op
//     pending, reboot → reply {…, 4: op, 5: reboot_in_s, 6: expected_down_s}. Nothing runs at runtime.
//   - open, no reboot (owner.add, ssh_keys.set additions): commit; then §7 writes root's authorized_keys.
//   - close (network.leave, silence.enter, owner.remove, ssh key removal, root_password.reset, claim.replay): the
//     runtime part first (access files, radio, root's dropbear sessions), then R (rwrite.Close: committed, or kept in
//     RUNDIR unpersisted.cbor when p5 cannot be written, C3); the reply carries 7: persisted. silence.enter takes the
//     radios down only after its reply has left (I12: over the node's own AP the reply would be cut).
// The record every check uses is R's effective state (C1); the v1 record, .txn, --save and setkey are never touched.

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"batman-prov/cbor"
	"batman-prov/cose"
	"batman-prov/proto"
	"batman-prov/provstore"
	"batman-prov/rstore"
	"batman-prov/rwrite"
)

// silenceAfterReply: I12 — how long the radios stay up after silence.enter's reply was handed to provd.
const silenceAfterReply = 3 * time.Second

// ApplyClose applies one close to auth (rwrite.Env.ApplyClose). It is re-applied over R at every read of the
// effective state, so every kind is idempotent and deterministic (no fresh secret: rwrite.Close.Final carries those).
//
//	leave         the record forgets its network (claimed, Left), auth.mesh and auth.pending go (§6.1 "pending × leave")
//	silence       auth.emcon
//	owner-remove  Arg = sha256(owner pub); never the last owner
//	ssh-remove    Arg = CBOR [line...]: from auth.ssh and the record's SSHKeysAdded
//	root          Arg = root's new shadow field (the one secret unpersisted.cbor may hold, I9)
func ApplyClose(a *rstore.Auth, cl rwrite.Close) error {
	switch cl.Kind {
	case "silence":
		a.EMCON = true
		return nil
	case "root":
		if len(cl.Arg) == 0 {
			return errors.New("root close without a field")
		}
		a.Root = string(cl.Arg)
		return nil
	case "leave", "owner-remove", "ssh-remove":
	default:
		return fmt.Errorf("unknown close %q", cl.Kind)
	}
	rec, err := provstore.Decode(a.Record)
	if err != nil {
		return err
	}
	switch cl.Kind {
	case "leave":
		if rec.State == provstore.Member {
			rec.State = provstore.Claimed
			rec.Net, rec.Members, rec.Admins = nil, nil, nil
			rec.Left = true
		}
		a.Mesh, a.Pending = nil, nil
	case "owner-remove":
		var keep []provstore.Owner
		for _, o := range rec.Owners {
			if s := sha256.Sum256(o.Pub); !bytes.Equal(s[:], cl.Arg) {
				keep = append(keep, o)
			}
		}
		if len(keep) == 0 {
			return errors.New("owner-remove would leave no owner")
		}
		rec.Owners = keep
	case "ssh-remove":
		x, err := cbor.Decode(cl.Arg)
		if err != nil {
			return err
		}
		list, ok := x.([]any)
		if !ok {
			return errors.New("ssh-remove: not a list")
		}
		gone := map[string]bool{}
		for _, l := range list {
			s, ok := l.(string)
			if !ok {
				return errors.New("ssh-remove: not a line")
			}
			gone[s] = true
		}
		a.SSHKeys = without(a.SSHKeys, gone)
		rec.SSHKeysAdded = without(rec.SSHKeysAdded, gone)
	}
	enc, err := rec.Encode()
	if err != nil {
		return err
	}
	a.Record = enc
	return nil
}

func without(l []string, gone map[string]bool) []string {
	var out []string
	for _, s := range l {
		if !gone[s] {
			out = append(out, s)
		}
	}
	return out
}

// ownerOpR: the owner-op verbs on R — the envelope, then the owner-op against the effective record's owners (no v1
// p5 record is read: on R it is not the state).
func (n *Node) ownerOpR(verb string, rec *provstore.Record, a cbor.Map) (cbor.Map, *Error) {
	if e := onlyKeys(a, 1, 2); e != nil {
		return nil, e
	}
	h, e := bytesArg(a, 1, 32)
	if e != nil {
		return nil, e
	}
	raw, e := bytesArg(a, 2, 0)
	if e != nil {
		return nil, e
	}
	typ, body, e := decodeEnvelope(raw)
	if e != nil {
		return nil, e
	}
	if verb == "net.apply" && typ == "network/update" {
		return n.netUpdateR(rec, body) // version chain, no owner-op: stores a pending (§6 point 1)
	}
	if verb == "net.apply" && typ == "network/switch" {
		return n.netSwitchR(rec, body) // signed by the pending's admins (§6 point 2)
	}
	if typ != ownerOpType[verb] {
		return nil, fail(EForbidden, "envelope type %q for %s", typ, verb)
	}
	if rec.State != provstore.Claimed && rec.State != provstore.Member {
		return nil, fail(EForbidden, "no owner")
	}
	signer, e := n.verifyOwnerOp(h, typ, body, ownerPubs(rec))
	if e != nil {
		return nil, e
	}
	sh := sha256.Sum256(signer)
	switch verb {
	case "update.prepare", "update.apply", "bulk.open": // §10: only in maintenance mode (G2)
		if e := n.maintOTA(verb != "bulk.open"); e != nil {
			return nil, e
		}
	}
	switch verb {
	case "net.apply":
		return n.joinR(rec, body, sh[:])
	case "network.leave":
		return n.leaveR(rec)
	case "owner.add":
		return n.ownerAddR(body)
	case "owner.remove":
		return n.ownerRemoveR(rec, body, sh[:])
	case "settings.set":
		return n.settingsR(rec, body, sh[:])
	case "root_password.reset":
		pw, persisted, e := n.rootR()
		if e != nil {
			return nil, e
		}
		return cbor.M(1, pw, 7, persisted), nil
	case "ssh_keys.set":
		return n.sshKeysR(rec, body)
	case "silence.enter":
		return n.silenceEnterR(sh[:])
	case "silence.exit":
		return n.silenceExitR(body, sh[:])
	case "maint.enter":
		return n.maintEnterR(body, sh[:])
	case "maint.exit":
		return n.maintExitR(body, sh[:])
	case "reset":
		return n.resetR(rec, body)
	case "time.set":
		return n.timeSetR(body, sh[:])
	case "addr.repick":
		return n.repickR(body, sh[:])
	case "diag.bundle":
		b, err := n.Sys.DiagBundle()
		if err != nil {
			return nil, fail(EApply, "%v", err)
		}
		return cbor.M(1, b), nil
	case "update.prepare":
		return n.updatePrepare(signer, body)
	case "update.apply":
		return n.updateApply(signer, body)
	case "bulk.open":
		return n.bulkOpen(signer, body)
	case "bulk.close":
		return n.bulkClose(signer, body)
	}
	return nil, fail(ESchema, "unreachable")
}

// ---- opens -------------------------------------------------------------------------------------------------------

func openReply(op []byte, rep rwrite.Reply, kv ...any) cbor.Map {
	if rep.ApplyMax > 0 { // #255 runtime apply: no reboot is announced; key 8 bounds the apply (design v3 §3)
		kv = append(kv, 4, op, 6, uint64(expectedDown/time.Second), 8, uint64(rep.ApplyMax/time.Second))
		return cbor.M(kv...)
	}
	kv = append(kv, 4, op, 5, uint64(rep.RebootIn/time.Second), 6, uint64(expectedDown/time.Second))
	return cbor.M(kv...)
}

// The applier's limits (#255 runtime apply, design v3 §5.2): the reboot armed at the commit fires applyWindow after
// the applier starts unless it has published by then; after the publish it has applyJudge to report.
const (
	applyStart  = 3 * time.Second // I12: the reply leaves first (the fixed fallback of §5.1 H4)
	applyWindow = 120 * time.Second
	applyJudge  = 210 * time.Second
)

// applyTimes: for a change whose own delay is own (0, or the switch's 20 s) — when the applier starts, when the armed
// reboot fires, and apply_max_s of the reply.
func applyTimes(own time.Duration) (start, arm, max time.Duration) {
	start = applyStart
	if own > 0 {
		start = own
	}
	return start, start + applyWindow, start + applyWindow + applyJudge
}

// openMode is H2: runtime = this change is applied in this boot. Otherwise arm is the change's own delay, as today.
func (n *Node) openMode(own time.Duration) (runtime bool, start, arm, max time.Duration) {
	if n.r.Runtime == nil || n.r.Applier == nil || !n.r.Runtime() {
		return false, 0, own, 0
	}
	start, arm, max = applyTimes(own)
	return true, start, arm, max
}

// startApply is H4, after the commit: `applying` is set (every state-changing verb answers EBusy until the applier is
// done) and the applier is started.
func (n *Node) startApply(kind string, op []byte, rep rwrite.Reply, start time.Duration) {
	n.applying.Store(true)
	n.Log("%s committed to R generation %d; applying it in this boot (starts in %s)", kind, rep.Gen, start)
	n.r.Applier(kind, op, start)
}

// Applying: a committed change is being applied in this boot.
func (n *Node) Applying() bool { return n.applying.Load() }

// ApplyDone: the applier published the change or gave up (the reboot is ordered).
func (n *Node) ApplyDone() { n.applying.Store(false) }

// reboot commits an open that takes effect at the next boot (§5 step 1); C9 first.
func (n *Node) reboot(kind string, op, signer []byte, check func() *Error,
	mut func(a *rstore.Auth, c *rstore.Cfg, rec *provstore.Record) error) (rwrite.Reply, *Error) {
	return n.rebootAfter(kind, op, signer, 0, check, mut)
}

// rebootAfter: reboot with the change's own delay (0: the store's).
func (n *Node) rebootAfter(kind string, op, signer []byte, delay time.Duration, check func() *Error,
	mut func(a *rstore.Auth, c *rstore.Cfg, rec *provstore.Record) error) (rwrite.Reply, *Error) {
	if rep, ok := n.r.Store.Dup(kind, op); ok {
		n.Log("%s: the same request already waits for its reboot (C9)", kind)
		return rep, nil
	}
	if n.r.Store.Busy() {
		return rwrite.Reply{}, rErr(rwrite.ErrBusy)
	}
	if e := check(); e != nil {
		return rwrite.Reply{}, e
	}
	runtime, start, arm, max := n.openMode(delay)
	rep, err := n.r.Store.Apply(rwrite.Change{Kind: kind, Op: op, SignerHash: signer, Reboot: true, Plan: n.r.Plan,
		Delay: arm, Mutate: recMutate(mut)})
	if err != nil {
		return rwrite.Reply{}, rErr(err)
	}
	if runtime {
		rep.ApplyMax = max
		n.startApply(kind, op, rep, start)
		return rep, nil
	}
	n.Log("%s committed to R generation %d; rebooting in %s", kind, rep.Gen, rep.RebootIn)
	return rep, nil
}

// recMutate: a Mutate on the decoded record (re-encoded after).
func recMutate(mut func(a *rstore.Auth, c *rstore.Cfg, rec *provstore.Record) error) func(a *rstore.Auth, c *rstore.Cfg) (*rstore.Auth, *rstore.Cfg, error) {
	return func(a *rstore.Auth, c *rstore.Cfg) (*rstore.Auth, *rstore.Cfg, error) {
		if a == nil {
			return nil, nil, errors.New("R holds no claimed generation")
		}
		rec, err := provstore.Decode(a.Record)
		if err != nil {
			return nil, nil, err
		}
		if err := mut(a, c, rec); err != nil {
			return nil, nil, err
		}
		if a.Record, err = rec.Encode(); err != nil {
			return nil, nil, err
		}
		return a, c, nil
	}
}

// joinR: network/join (non-member only), the first version self-signed; auth.mesh is derived from it (§2).
func (n *Node) joinR(rec *provstore.Record, body cbor.Map, signer []byte) (cbor.Map, *Error) {
	cfg, _ := body.Get(1)
	sec, _ := body.Get(3)
	if _, err := cose.VerifySign1(cfg, cose.CTNetcfg, proto.LabelNetcfg, n.adminsOf(cfg)); err != nil {
		return nil, fail(EBadObject, "net_config v1")
	}
	p, e := n.parseNet(cfg, sec, n.adminsOf(cfg))
	if e != nil {
		return nil, e
	}
	op, err := proto.ArgsHash(body)
	if err != nil {
		return nil, fail(ESchema, "%v", err)
	}
	rep, e := n.reboot("join", op, signer, func() *Error {
		if rec.Net != nil {
			return fail(EStaleVersion, "already in a network: use network/update")
		}
		return nil
	}, func(a *rstore.Auth, _ *rstore.Cfg, r *provstore.Record) error {
		if r.Net != nil {
			return errors.New("already in a network")
		}
		r.State, r.RadioManaged, r.Left = provstore.Member, true, false
		r.Admins = p.admins
		r.Net = &provstore.Net{Config: p.cfgRaw, Secrets: p.secRaw, Version: p.version, NetID: p.netID}
		a.Mesh = &rstore.Mesh{Key: p.sae, ID: p.meshID, Channel: p.channel}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return openReply(op, rep, 1, p.version), nil
}

// settingsR: the country (non-member) or the phone AP, into cfg / auth; S11 applies them at the next boot.
func (n *Node) settingsR(rec *provstore.Record, body cbor.Map, signer []byte) (cbor.Map, *Error) {
	key, cc, ssid, pass, e := settingsArg(body)
	if e != nil {
		return nil, e
	}
	op, err := proto.ArgsHash(body)
	if err != nil {
		return nil, fail(ESchema, "%v", err)
	}
	rep, e := n.reboot("settings", op, signer, func() *Error {
		if !rec.RadioManaged {
			return failR(EUnsupported, ReasonLegacy, "settings.set: a legacy node (radio not app-managed)")
		}
		if key == 2 && rec.Net != nil {
			return failR(EReject, ReasonCountryJoin, "settings.set: the country changes only while not in a network")
		}
		return nil
	}, func(a *rstore.Auth, c *rstore.Cfg, _ *provstore.Record) error {
		if key == 2 {
			c.Country = cc
			return nil
		}
		enc := "psk2" // an AP R has never named: WPA2, what every phone joins
		if c.AP != nil && c.AP.Encryption != "" {
			enc = c.AP.Encryption
		}
		c.AP = &rstore.AP{SSID: ssid, Encryption: enc}
		a.APKey = pass
		return nil
	})
	if e != nil {
		return nil, e
	}
	return openReply(op, rep), nil
}

// silenceExitR: a fresh owner-op (every owner-op is: nonce-bound) clears emcon; the radios come up at the next boot.
func (n *Node) silenceExitR(body cbor.Map, signer []byte) (cbor.Map, *Error) {
	if len(body.Without(31)) != 0 {
		return nil, fail(ESchema, "silence/exit takes no arguments")
	}
	op, _ := proto.ArgsHash(body)
	rep, e := n.reboot("silence-exit", op, signer, func() *Error {
		if a, _ := n.r.Store.Effective(); a == nil || !a.EMCON {
			return fail(EState, "not silenced")
		}
		return nil
	}, func(a *rstore.Auth, _ *rstore.Cfg, _ *provstore.Record) error {
		a.EMCON = false
		return nil
	})
	if e != nil {
		return nil, e
	}
	// committed: the radio is no longer closed on purpose (§5.2) — before the runtime transaction opens it, and on the
	// reboot path too (a reboot that fails must not leave the node looking closed on purpose). Not when the node is
	// silenced again: a repeated request is answered from the change that already waits (C9) and commits nothing —
	// the owner may have entered silence once more in between (code review MINOR-3).
	// (a boot that only silences keeps the effective state silent until its reboot: a committed exit still drops it)
	if want, _, err := n.r.Store.SilenceFacts(); n.r.RadioClosed != nil && (!rep.Dup || err != nil || !want) {
		if err := n.r.RadioClosed(false, ""); err != nil {
			n.Log("silence.exit: %v", err)
		}
	}
	return openReply(op, rep), nil
}

// ownerAddR: add (or re-add = rotate the tag key of) an owner; no reboot, nothing at runtime.
func (n *Node) ownerAddR(body cbor.Map) (cbor.Map, *Error) {
	pub, enc, e := ownerAddArg(body)
	if e != nil {
		return nil, e
	}
	tag := rnd(32)
	_, err := n.r.Store.Apply(rwrite.Change{Kind: "owner", Mutate: recMutate(func(_ *rstore.Auth, _ *rstore.Cfg, r *provstore.Record) error {
		found := false
		for i, o := range r.Owners {
			if bytes.Equal(o.Pub, pub) {
				r.Owners[i] = provstore.Owner{Pub: pub, EncPub: enc, TagKey: tag}
				found = true
			}
		}
		if !found {
			if len(r.Owners) >= 4 {
				return errFourOwners
			}
			r.Owners = append(r.Owners, provstore.Owner{Pub: pub, EncPub: enc, TagKey: tag})
		}
		return nil
	})})
	if errors.Is(err, errFourOwners) {
		return nil, fail(EUnsupported, "4 owners")
	}
	if err != nil {
		return nil, rErr(err)
	}
	return cbor.M(1, tag), nil
}

var errFourOwners = errors.New("4 owners")

// sshKeysR: the app's keys. Removed ones are a close (gone at once, C3 when p5 is read-only); added ones an open
// without a reboot (§4), committed on top (I1), then root's authorized_keys follows (§7).
func (n *Node) sshKeysR(rec *provstore.Record, body cbor.Map) (cbor.Map, *Error) {
	lines, e := sshArg(body)
	if e != nil {
		return nil, e
	}
	want, old := map[string]bool{}, map[string]bool{}
	for _, l := range lines {
		want[l] = true
	}
	var removed []any
	for _, k := range rec.SSHKeysAdded {
		old[k] = true
		if !want[k] {
			removed = append(removed, k)
		}
	}
	var added []string
	for _, l := range lines {
		if !old[l] {
			added = append(added, l)
		}
	}
	if len(removed) == 0 && len(added) == 0 { // nothing new: a retry after persisted=false writes the held closes
		return n.flushR()
	}
	persisted := true
	if len(removed) > 0 {
		arg, err := cbor.Encode(removed)
		if err != nil {
			return nil, fail(ESchema, "%v", err)
		}
		p, err := n.closeR(rwrite.Close{Kind: "ssh-remove", Arg: arg}, true)
		if errors.Is(err, rwrite.ErrBusy) {
			return nil, rErr(err)
		}
		if err != nil {
			return nil, failR(EApply, ReasonSSHUnpersisted, "ssh_keys: removed in R (persisted %v); the running node: %v", p, err)
		}
		persisted = p
	}
	if len(added) > 0 {
		_, err := n.r.Store.Apply(rwrite.Change{Kind: "ssh", Mutate: recMutate(func(a *rstore.Auth, _ *rstore.Cfg, r *provstore.Record) error {
			r.SSHKeysAdded = lines
			a.SSHKeys = append(without(a.SSHKeys, want), lines...)
			return nil
		})})
		if err != nil {
			return nil, rErr(err)
		}
		if err := n.access(); err != nil {
			return nil, failR(EApply, ReasonSSHUnpersisted, "ssh_keys: in R; authorized_keys not written (the next boot writes it): %v", err)
		}
	}
	return cbor.M(7, persisted), nil
}

// ---- closes ------------------------------------------------------------------------------------------------------

// closeR: rwrite.Close with the runtime part of cl (§4, §7): the access files from the effective state with cl on
// it, the HaLow radio for a leave, then (endRoot) every root dropbear session.
func (n *Node) closeR(cl rwrite.Close, endRoot bool) (bool, error) {
	return n.r.Store.Close(cl, func() error {
		a, _ := n.r.Store.Effective()
		var errs []error
		if a != nil {
			if err := ApplyClose(a, cl); err != nil {
				return err
			}
			switch cl.Kind {
			case "ssh-remove", "root":
				if n.r.Access != nil {
					errs = append(errs, n.r.Access(a.Root, a.SSHKeys))
				}
			case "leave":
				if n.r.RadioDown != nil {
					errs = append(errs, n.r.RadioDown(false))
				}
			case "silence":
				// 255-silence-design-v3 §5.1 step 2: closed + the seal dropped under the store's lock, after the
				// trial check and before R is committed — from here no radio setup passes the gate this boot. A
				// failure is logged and the close goes on (§14: the radios still go down; key 16.3 tells the owner).
				if n.r.RadioClosed != nil {
					if err := n.r.RadioClosed(true, "silence"); err != nil {
						n.Log("silence.enter: closing the radio gate: %v", err)
					}
				}
			}
		}
		if endRoot && n.r.EndRootSessions != nil {
			k, err := n.r.EndRootSessions()
			n.Log("%s: ended %d root ssh session(s)", cl.Kind, k)
			errs = append(errs, err)
		}
		return errors.Join(errs...)
	})
}

// access: §7 — root's shadow field and authorized_keys from the effective state.
func (n *Node) access() error {
	if n.r.Access == nil {
		return nil
	}
	a, _ := n.r.Store.Effective()
	if a == nil {
		return nil
	}
	return n.r.Access(a.Root, a.SSHKeys)
}

// rootR: a new root password (root_password.reset, claim.replay): its hash is the close; once committed the password
// is handed out even when the shadow write failed (S11 writes it at the next boot, §4).
func (n *Node) rootR() (string, bool, *Error) {
	pw := genPassword()
	hash, err := n.Sys.CryptPassword(pw)
	if err != nil {
		return "", false, fail(EApply, "crypt: %v", err)
	}
	persisted, err := n.closeR(rwrite.Close{Kind: "root", Arg: []byte(hash)}, true)
	if errors.Is(err, rwrite.ErrBusy) {
		return "", false, rErr(err)
	}
	if err != nil {
		if !persisted {
			return "", false, fail(EApply, "root password: neither in R nor on the running node: %v", err)
		}
		n.Log("root password: in R; the running node not updated (%v): the next boot applies it", err)
	}
	return pw, persisted, nil
}

func (n *Node) claimReplayR(rec *provstore.Record, a cbor.Map) (cbor.Map, *Error) {
	owner, e := n.replayCheck(rec, a)
	if e != nil {
		return nil, e
	}
	pw, persisted, e := n.rootR()
	if e != nil {
		return nil, e
	}
	return cbor.M(1, owner.TagKey, 2, rec.AdvOwnerKey, 3, pw, 7, persisted), nil
}

func (n *Node) leaveR(rec *provstore.Record) (cbor.Map, *Error) {
	if rec.State != provstore.Member {
		if n.r.Store.Pending() { // left already, not in R yet (C3): the retry writes it
			return n.flushR()
		}
		return nil, fail(EForbidden, "not a member")
	}
	persisted, err := n.closeR(rwrite.Close{Kind: "leave"}, false)
	if errors.Is(err, rwrite.ErrBusy) {
		return nil, rErr(err)
	}
	if err != nil {
		n.Log("network.leave: the HaLow radio: %v (R: persisted %v)", err, persisted)
	}
	next := *rec
	next.State, next.Net, next.Members, next.Admins, next.Left = provstore.Claimed, nil, nil, nil, true
	n.peersRecordWritten(rec, &next)
	if err := n.Sys.RemoveMeshMarkers(); err != nil {
		n.Log("network.leave: mesh markers: %v", err)
	}
	return cbor.M(7, persisted), nil
}

func (n *Node) ownerRemoveR(rec *provstore.Record, body cbor.Map, signer []byte) (cbor.Map, *Error) {
	kid, e := bytesArg(body, 1, 32)
	if e != nil {
		return nil, e
	}
	found := false
	for _, o := range rec.Owners {
		if s := sha256.Sum256(o.Pub); bytes.Equal(s[:], kid) {
			found = true
		}
	}
	if !found {
		if n.r.Store.Pending() { // removed already, not in R yet (C3): the retry writes it
			return n.flushR()
		}
		return nil, fail(EForbidden, "no such owner")
	}
	if len(rec.Owners) == 1 {
		return nil, fail(EForbidden, "cannot remove the last owner (reflash to transfer)")
	}
	adv := rnd(32) // rotated on removal (219 §5.3) — only on a generation committed now (rwrite.Close.Final)
	persisted, err := n.closeR(rwrite.Close{Kind: "owner-remove", Arg: kid, Final: func(a *rstore.Auth) {
		if r, err := provstore.Decode(a.Record); err == nil {
			r.AdvOwnerKey = adv
			if b, err := r.Encode(); err == nil {
				a.Record = b
			}
		}
	}}, true)
	if errors.Is(err, rwrite.ErrBusy) {
		return nil, rErr(err)
	}
	if err != nil {
		n.Log("owner.remove: root sessions: %v (R: persisted %v)", err, persisted)
	}
	n.updOwnerRemoved(kid)
	n.maintOpenerRemoved(kid, signer)
	return cbor.M(7, persisted), nil
}

// RadiosOff takes every radio down and reads the kernel back (255-silence-design-v3 §3.2): the kernel's links, then
// netifd, then a look — an interface still up, or a kernel that cannot be read, gets one more link-down and a second
// look; what is left is logged (status key 16.3 reports it). The helper calls it at start too (§5.3).
//
// It runs under the node's mutex and only while the node should still be silent: silence.enter calls it 3 s after its
// reply, and an exit accepted in between must not get its radios taken down by that late step (code review MAJOR-1;
// the verbs run under the same mutex, so an exit either commits before this looks or waits until it is done). When
// R cannot be read the radios go down all the same — never the other way round.
func (n *Node) RadiosOff(who string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.r == nil || !n.stillSilent(who) {
		return
	}
	n.radiosOffLocked(who)
}

// stillSilent: R says the node should be silent — or R cannot be read (the radios then go down all the same).
func (n *Node) stillSilent(who string) bool {
	if n.r.Store == nil {
		return true
	}
	if want, _, err := n.r.Store.SilenceFacts(); err == nil && !want {
		n.Log("%s: the node is not silenced — the radios are left alone", who)
		return false
	}
	return true
}

// radiosOffLocked: the caller holds n.mu.
func (n *Node) radiosOffLocked(who string) {
	// The kernel's links first: that needs nothing but sysfs and uci, so the node is off the air within a second
	// also when netifd does not answer (47ee 2026-12-13: `wifi down` then waits out its limit while the radios
	// transmit). Then netifd is told (its own state must say "down" too, or it would bring them back), then the kernel
	// is looked at, and a link that is still up gets one more try.
	links := func() {
		if n.r.LinksDown != nil {
			if err := n.r.LinksDown(); err != nil {
				n.Log("%s: link down: %v", who, err)
			}
		}
	}
	links()
	if n.r.RadioDown != nil {
		if err := n.r.RadioDown(true); err != nil {
			n.Log("%s: radios down: %v", who, err)
		}
	}
	if n.r.OnAir == nil || !n.r.OnAir() {
		return
	}
	links()
	if n.r.OnAir() {
		n.Log("%s: a wireless interface is still up (or the kernel could not be read) — the node is NOT silent", who)
	}
}

// SilenceRedo is §5.3's close at helper start, as one step under the node's mutex: the radio gate, then the radios —
// no verb runs between the two. A node that is not (or no longer) to be silent is left alone.
func (n *Node) SilenceRedo(who string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.r == nil || !n.stillSilent(who) {
		return
	}
	if n.r.RadioClosed != nil {
		if err := n.r.RadioClosed(true, "silence"); err != nil {
			n.Log("%s: closing the radio gate: %v", who, err)
		}
	}
	n.radiosOffLocked(who)
}

// silenceEnterR: the radio gate closed and emcon into R (or unpersisted), the reply, then every radio down and the
// kernel read back (I12; 255-silence-design-v3 §5.1).
func (n *Node) silenceEnterR(signer []byte) (cbor.Map, *Error) {
	persisted, err := n.closeR(rwrite.Close{Kind: "silence"}, false)
	if errors.Is(err, rwrite.ErrBusy) {
		return nil, rErr(err)
	}
	if err != nil {
		n.Log("silence.enter: %v (R: persisted %v)", err, persisted)
	}
	n.Log("silence.enter: signer %x (R: persisted %v)", signer, persisted)
	down := func() { n.RadiosOff("silence.enter") }
	if n.r.AfterReply != nil {
		n.r.AfterReply(down)
	} else {
		time.AfterFunc(silenceAfterReply, down)
	}
	return cbor.M(7, persisted), nil
}

// flushR: a retried close with nothing new to do (found on 47ee, build 52: it answered persisted=true while R still
// held the removed key) — the held closes are committed now if p5 can be written; the reply says whether R has them.
func (n *Node) flushR() (cbor.Map, *Error) {
	p, err := n.r.Store.Flush()
	if err != nil {
		return nil, rErr(err)
	}
	return cbor.M(7, p), nil
}

// resetR: the owner factory reset (docs/design/255-owner-reset.md §3.2, §3.3). The node forgets its owner — it is not
// a wipe. By here the request is not on a trial slot, this boot's verdict is valid and an owner signed it over a fresh
// nonce (dispatch, ownerOpR). Left to check: not a member (leave first), not silenced (end the silence first); the
// store refuses an update armed, a change waiting for its reboot and a p5 that cannot be written. Then the store
// commits (reset-progress, HEAD gen N -> factory N) and schedules the reboot; the next boot locks the node and the
// helper's finisher cleans up. The reply carries the same two keys as every change that reboots, and nothing else.
func (n *Node) resetR(rec *provstore.Record, body cbor.Map) (cbor.Map, *Error) {
	if len(body.Without(31)) != 0 {
		return nil, fail(ESchema, "reset takes no arguments")
	}
	if rec.State != provstore.Claimed {
		return nil, fail(EForbidden, "reset: the node is in a network — leave it first")
	}
	if a, _ := n.r.Store.Effective(); a == nil || a.EMCON {
		return nil, fail(EState, "reset: silenced — end the silence first")
	}
	rep, err := n.r.Store.Reset()
	if err != nil {
		return nil, rErr(err)
	}
	n.Log("factory reset committed: the node has no owner; rebooting in %s", rep.RebootIn)
	return cbor.M(5, uint64(rep.RebootIn/time.Second), 6, uint64(expectedDown/time.Second)), nil
}
