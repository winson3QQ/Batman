package node

// SL-3 S5 (docs/design/255-sl3-write-side.md §6): the two-step mesh key change on R.
//   - network/update (a forwardable version chain, no owner-op) stores auth.pending; nothing live changes, no reboot.
//     With a pending only an extension is taken: a chain from the live version that passes through the pending, or
//     one whose first step follows the pending; a fork from the live version is EStaleVersion. The same object
//     again is idempotent.
//   - network/switch (COSE batman/network-switch {1 net_id, 2 version, 3 pending_hash}, signed by the pending's
//     admins): the signature first, then the comparison; a match commits record ← pending (emcon kept, last_op
//     {switch, pending}) and reboots after switchDelay; §5 reports it.
// The v1 path (netUpdate, wtxn) stays for a v1 helper until S7.

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"time"

	"batman-prov/cbor"
	"batman-prov/cose"
	"batman-prov/proto"
	"batman-prov/provstore"
	"batman-prov/rstore"
	"batman-prov/rwrite"
)

// switchDelay is switch_delay_s: a node constant; the request carries no time (§6 point 2, patent note 1).
const switchDelay = 20 * time.Second

var errPendingMoved = errors.New("the pending or the live version changed under the request")

// chainBase: the version a chain must follow.
type chainBase struct {
	hash    []byte
	version uint64
	admins  [][]byte // who may sign the next version
}

// chainStep: one verified version of a chain.
type chainStep struct {
	hash    []byte
	version uint64
	cfg     any
	sec     any
	signers [][]byte // the admins that signed it (the previous version's set): they sign its secrets too
	signer  []byte   // the key that signed its net_config
}

// verifyChain: each version signed by the previous one's admins, contiguous, the same net_id and country, its
// member_list signed alike (219 §5.3, 254-net-update-members §2, 254-p3-impl D9); the last step alone has secrets.
func (n *Node) verifyChain(chain []any, b chainBase, netID []byte, cc string, hasCC bool) ([]chainStep, *Error) {
	admins := b.admins
	prevHash, prevVer := b.hash, b.version
	var out []chainStep
	for i, item := range chain {
		step, ok := item.(cbor.Map)
		if !ok {
			return nil, fail(EBadObject, "update shape")
		}
		cfg, hasCfg := step.Get(1)
		members, hasMembers := step.Get(2)
		sec, hasSec := step.Get(3)
		if !hasCfg || !hasMembers || hasSec != (i == len(chain)-1) {
			return nil, fail(EBadObject, "update shape")
		}
		s, err := cose.VerifySign1(cfg, cose.CTNetcfg, proto.LabelNetcfg, admins)
		if err != nil {
			return nil, fail(EBadObject, "chain link")
		}
		ver, _ := s.Payload.Get(2)
		ph, _ := s.Payload.Get(3)
		vU, _ := ver.(uint64)
		phB, _ := ph.([]byte)
		if vU != prevVer+1 || subtle.ConstantTimeCompare(phB, prevHash) != 1 {
			return nil, fail(EStaleVersion, "chain not contiguous")
		}
		nid, _ := s.Payload.Get(1)
		nidB, _ := nid.([]byte)
		if subtle.ConstantTimeCompare(nidB, netID) != 1 {
			return nil, fail(EBadObject, "net_id")
		}
		c, _ := s.Payload.Get(5)
		cS, okC := c.(string)
		if !okC || !hasCC || cS != cc {
			return nil, failR(EReject, ReasonCountryJoin, "network/update: the country changes only while not in a network")
		}
		m, err := cose.VerifySign1(members, cose.CTMembers, proto.LabelMembers, admins)
		if err != nil {
			return nil, fail(EBadObject, "member_list")
		}
		mnid, _ := m.Payload.Get(1)
		mver, _ := m.Payload.Get(2)
		mnidB, _ := mnid.([]byte)
		mverU, ok := mver.(uint64)
		if !ok || mverU != vU || subtle.ConstantTimeCompare(mnidB, netID) != 1 {
			return nil, fail(EBadObject, "member_list")
		}
		out = append(out, chainStep{hash: s.ObjectHash, version: vU, cfg: cfg, sec: sec, signers: admins, signer: s.SignerPub})
		admins = n.adminsOf(cfg)
		prevHash, prevVer = s.ObjectHash, vU
	}
	return out, nil
}

// liveBase: the live version (its stored config is not re-verified: after a handover its signers are no longer
// rec.Admins, 254-wireless-txn §2) and its country.
func liveBase(rec *provstore.Record) (chainBase, string, bool, *Error) {
	x, _ := cbor.Decode(rec.Net.Config)
	s, err := cose.Sign1Payload(x, cose.CTNetcfg, proto.LabelNetcfg)
	if err != nil {
		return chainBase{}, "", false, fail(EBadObject, "stored net_config")
	}
	c, _ := s.Payload.Get(5)
	cc, hasCC := c.(string)
	return chainBase{hash: s.ObjectHash, version: rec.Net.Version, admins: rec.Admins}, cc, hasCC, nil
}

// firstPrev: the previous-version hash the chain's first step names (unverified: it only picks the base).
func firstPrev(chain []any) []byte {
	step, _ := chain[0].(cbor.Map)
	cfg, _ := step.Get(1)
	s, err := cose.Sign1Payload(cfg, cose.CTNetcfg, proto.LabelNetcfg)
	if err != nil {
		return nil
	}
	ph, _ := s.Payload.Get(3)
	b, _ := ph.([]byte)
	return b
}

func pendingHash(a *rstore.Auth) []byte {
	if a == nil || a.Pending == nil {
		return nil
	}
	return a.Pending.ObjHash
}

// netUpdateR: §6 point 1 — store the pending.
func (n *Node) netUpdateR(rec *provstore.Record, body cbor.Map) (cbor.Map, *Error) {
	if rec.Net == nil {
		return nil, fail(EStaleVersion, "no network yet: first version only via network/join")
	}
	chainAny, _ := body.Get(1)
	chain, ok := chainAny.([]any)
	if !ok || len(chain) == 0 {
		return nil, fail(EBadObject, "update shape")
	}
	live, cc, hasCC, e := liveBase(rec)
	if e != nil {
		return nil, e
	}
	a, _ := n.r.Store.Effective()
	pend := (*rstore.Pending)(nil)
	if a != nil {
		pend = a.Pending
	}
	base, fromPending := live, false
	if pend != nil && bytes.Equal(firstPrev(chain), pend.ObjHash) {
		x, _ := cbor.Decode(pend.NetCfg)
		base, fromPending = chainBase{hash: pend.ObjHash, version: pend.Version, admins: n.adminsOf(x)}, true
	}
	steps, e := n.verifyChain(chain, base, rec.Net.NetID, cc, hasCC)
	if e != nil {
		return nil, e
	}
	if pend != nil && !fromPending {
		through := false
		for _, s := range steps {
			through = through || bytes.Equal(s.hash, pend.ObjHash)
		}
		if !through {
			return nil, fail(EStaleVersion, "a pending waits: only an extension of it is taken (§6 point 1)")
		}
	}
	last := steps[len(steps)-1]
	if pend != nil && bytes.Equal(last.hash, pend.ObjHash) {
		return cbor.M(1, last.version), nil // the same object again
	}
	p, e := n.parseNet(last.cfg, last.sec, last.signers)
	if e != nil {
		return nil, e
	}
	if n.r.Store.Busy() {
		return nil, rErr(rwrite.ErrBusy)
	}
	sh := sha256.Sum256(last.signer)
	was, liveVer := pendingHash(a), rec.Net.Version
	_, err := n.r.Store.Apply(rwrite.Change{Kind: "update", Mutate: recMutate(func(a *rstore.Auth, _ *rstore.Cfg, r *provstore.Record) error {
		if r.Net == nil || r.Net.Version != liveVer || !bytes.Equal(pendingHash(a), was) {
			return errPendingMoved
		}
		a.Pending = &rstore.Pending{NetCfg: p.cfgRaw, SecRaw: p.secRaw, Version: p.version, NetID: p.netID,
			ObjHash: last.hash, SignerHash: sh[:], Mesh: &rstore.Mesh{Key: p.sae, ID: p.meshID, Channel: p.channel}}
		return nil
	})})
	if errors.Is(err, errPendingMoved) {
		return nil, fail(EStaleVersion, "%v", err)
	}
	if err != nil {
		return nil, rErr(err)
	}
	n.Log("network/update: version %d pending (R)", last.version)
	return cbor.M(1, last.version), nil
}

// netSwitchR: §6 point 2 — the pending becomes the network at the next boot.
func (n *Node) netSwitchR(rec *provstore.Record, body cbor.Map) (cbor.Map, *Error) {
	obj, ok := body.Get(1)
	if !ok {
		return nil, fail(EBadObject, "switch shape")
	}
	sw, err := cose.Sign1Payload(obj, cose.CTSwitch, proto.LabelSwitch)
	if err != nil {
		return nil, fail(EBadObject, "switch object")
	}
	op := sw.ObjectHash
	// C9: the same switch waiting for its reboot; authorized by the admins it made current (the pending is gone)
	if rec.Net != nil {
		if rep, dup := n.r.Store.Dup("switch", op); dup {
			if _, err := cose.VerifySign1(obj, cose.CTSwitch, proto.LabelSwitch, rec.Admins); err != nil {
				return nil, fail(EBadObject, "switch signature")
			}
			return openReply(op, rep, 1, rec.Net.Version), nil
		}
	}
	a, _ := n.r.Store.Effective()
	if rec.Net == nil || a == nil || a.Pending == nil {
		return nil, fail(EState, "network/switch: nothing pending")
	}
	pend := a.Pending
	pcfg, _ := cbor.Decode(pend.NetCfg)
	s, err := cose.VerifySign1(obj, cose.CTSwitch, proto.LabelSwitch, n.adminsOf(pcfg)) // first (N61)
	if err != nil {
		return nil, fail(EBadObject, "switch signature")
	}
	nid, _ := s.Payload.Get(1)
	ver, _ := s.Payload.Get(2)
	h, _ := s.Payload.Get(3)
	nidB, _ := nid.([]byte)
	verU, _ := ver.(uint64)
	hB, _ := h.([]byte)
	if !bytes.Equal(nidB, pend.NetID) || verU != pend.Version || !bytes.Equal(hB, pend.ObjHash) {
		return nil, fail(EState, "network/switch: not the pending version")
	}
	sh := sha256.Sum256(s.SignerPub)
	rep, e := n.rebootAfter("switch", op, sh[:], switchDelay, func() *Error { return nil },
		func(a *rstore.Auth, _ *rstore.Cfg, r *provstore.Record) error {
			p := a.Pending
			if p == nil || !bytes.Equal(p.ObjHash, pend.ObjHash) || r.Net == nil || p.Mesh == nil {
				return errPendingMoved
			}
			x, _ := cbor.Decode(p.NetCfg)
			r.Admins = n.adminsOf(x)
			r.Net = &provstore.Net{Config: p.NetCfg, Secrets: p.SecRaw, Version: p.Version, NetID: p.NetID}
			m := *p.Mesh
			a.Mesh, a.Pending = &m, nil // emcon stays as it is (§4 R90 / Q31, §6 point 5)
			return nil
		})
	if e != nil {
		return nil, e
	}
	return openReply(op, rep, 1, pend.Version), nil
}

// silenceStatus is status key 16 (255-silence-design-v3 §3.1, owner only): {1 want, 2 unsaved, 3 on_air}. 3 is set
// when the node should be silent and the helper cannot show that no wireless interface is up (one is up, or the
// kernel could not be read, or the read is not wired) — never the other way round. The kernel is read only while
// silenced.
func (n *Node) silenceStatus() cbor.Map {
	want, unsaved, err := n.r.Store.SilenceFacts()
	if err != nil {
		return nil
	}
	v := cbor.M(1, want)
	if unsaved {
		v = append(v, cbor.Entry{K: uint64(2), V: true})
	}
	if want && (n.r.OnAir == nil || n.r.OnAir()) {
		v = append(v, cbor.Entry{K: uint64(3), V: true})
	}
	return cbor.Map{{K: uint64(16), V: v}}
}

// sl3Status: status.get's SL-3 keys (§6 point 6, §8) — 10 last_op, 11 pending. The owner (full) sees last_op whole
// and the pending's {version, signer_hash}; a member sees last_op's result and that a pending exists.
func (n *Node) sl3Status(full bool) cbor.Map {
	a, _ := n.r.Store.Effective()
	if a == nil {
		return nil
	}
	var out cbor.Map
	if lo := a.LastOp; lo != nil {
		res := n.r.Store.ShownResult(lo) // a failed(reboot) of an earlier boot is being reported: pending
		v := cbor.M(1, res)
		if full {
			sh := lo.SignerHash
			if sh == nil {
				sh = []byte{}
			}
			v = cbor.M(1, res, 2, lo.Kind, 3, lo.Gen, 4, sh)
		}
		out = append(out, cbor.Entry{K: uint64(10), V: v})
	}
	if p := a.Pending; p != nil {
		v := cbor.Map{}
		if full {
			v = cbor.M(1, p.Version, 2, p.SignerHash)
		}
		out = append(out, cbor.Entry{K: uint64(11), V: v})
	}
	if full {
		out = append(out, n.maintStatus(a)...) // S6: keys 12, 13 (§8, owner only)
		out = append(out, n.silenceStatus()...)
	}
	// #463 (design v3 §4, trace A1): key 17 = the first IPv4 address the kernel has on br-ahwlan — what is on the
	// node, not what R or uci say. Owner and member (an address is not a secret); none when it cannot be read.
	if n.r.KernAddr != nil {
		if addrs, err := n.r.KernAddr(); err == nil && len(addrs) > 0 {
			out = append(out, cbor.Entry{K: uint64(17), V: addrs[0]})
		}
	}
	return out
}
