// Package node implements the helper's verbs (docs/design/254-stage1-impl.md §4.1, §4.4, §6.1–§6.2; protocol
// 219-protocol.md v0.7). The caller (the socket server) has already checked SO_PEERCRED; it serves up to 4 connections
// at once, so Handle serialises every verb on n.mu except the read-only list in readonly.go (254-p2-impl §4.3).
//
// Helper socket messages (internal to provd <-> helper, 254-p1-impl.md §2.1): one SEQPACKET = one CBOR map.
//
//	request  = { 1: verb (tstr), 2: req_id (uint), 3: args (map) }
//	response = { 1: req_id, 2: code (0 = ok), 3: result (map) }
//
// Owner-op verbs take the ORIGINAL request envelope bytes (args {1: h, 2: envelope}); the helper decodes them
// strictly and acts only on what it decoded itself (§4.1). Codes follow 219-protocol §5.2 where one exists.
package node

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"batman-prov/cbor"
	"batman-prov/cose"
	"batman-prov/keystore"
	"batman-prov/proto"
	"batman-prov/provstore"
	"batman-prov/rwrite"
)

// Codes (219-protocol §5.2 numbering; 20+ are helper-internal).
const (
	OK            = 0
	EForbidden    = 3
	EBadObject    = 4
	EStaleVersion = 5
	EUnsupported  = 6
	EBusy         = 7
	EStorage      = 10 // E_PERSIST: p5 not written
	ERate         = 12
	ESchema       = 20
	EApply        = 21
	EState        = 22 // this boot's verdict is unknown(*) (e.g. identity-mismatch: frozen, P-U6)
	// ELockIncomplete: the request was COMMITTED to p5 but the lock / password step did not complete; no password was
	// handed out. Only returned after a commit (EApply also covers pre-commit stage failures). provd maps it to
	// protocol 13 E_LOCK_INCOMPLETE -> the app retries with claim/replay (219-protocol §5.2; claim-lock fix §7).
	ELockIncomplete = 23
	// 254-p3-impl §3.1-8: a refusal with a reason (provd -> E_REJECTED{2: reason}); EInput = the user's input is not
	// acceptable (not a CRIT: ESchema stays "provd sent a wrong format")
	EReject = 24
	EInput  = 25
)

// Error is a coded failure; Reason is for the log only.
type Error struct {
	Code   int
	Reason string
	// Why: an optional reason-code (CDDL) sent in the error reply's body as {1: why}; 0 = none
	Why uint64
}

func (e *Error) Error() string { return fmt.Sprintf("code %d: %s", e.Code, e.Reason) }
func fail(code int, why string, a ...any) *Error {
	return &Error{Code: code, Reason: fmt.Sprintf(why, a...)}
}

// failR: a failure with a reason-code for the app (254-p3-impl §3.1-8)
func failR(code int, reason uint64, why string, a ...any) *Error {
	return &Error{Code: code, Reason: fmt.Sprintf(why, a...), Why: reason}
}

// errBody: an error reply's body — {1: reason} when there is one, else empty (P2's form)
func errBody(e *Error) cbor.Map {
	if e.Why != 0 {
		return cbor.M(1, e.Why)
	}
	return cbor.M()
}

// Sys is every side effect outside the helper's own files; the real one lives in cmd/, tests fake it.
// SL-3 S7: the v1 p5 writers (batman-config-save, halow-setkey's persisting modes, the lock / .txn helpers) are gone;
// R is written by the helper's own rwrite, the live access by ckeys.
type Sys interface {
	IsTrial() bool // batman-slot is-trial rc 0
	CryptPassword(pw string) (string, error)
	AuthorizedKeys() ([]string, error)
	DevOpen() bool
	DiagBundle() ([]byte, error)
	RemoveMeshMarkers() error // p6 mesh-expected / mesh-joined (network/leave)
	Now() time.Time
}

// Node is the helper state of one boot.
type Node struct {
	mu      sync.Mutex
	P       provstore.Paths
	KS      keystore.Identity
	Sys     Sys
	BootID  []byte // 16 B, this helper's per-boot id (provd notices a helper restart by it)
	nonces  map[string]*nonce
	signLog []time.Time
	replayF []time.Time
	Log     func(string, ...any)
	// R2Verdict (#255, design §5.2 / §11) returns this boot's RUNDIR verdict code (converge.ReadVerdict); nil = not
	// wired. factory-pending / f5 / anything unknown refuse every state change; f1 allows claim.verify only.
	R2Verdict func() string
	// 254-p2-impl §4.3: health.get's source (health.Env.Get) and the cached is-trial (info.state key 5); nil in tests
	// = no health / Sys.IsTrial
	Health      func() string
	TrialCached func() bool
	// 254-p3-impl §3.4: status.get's caches (SetStatusSource; nil = status.get answers E_UNSUPPORTED)
	status *statusCache
	// 254-app-team-status §4.1: whole-team sampling (SetPeerSource; nil = no status keys 8 / 9)
	peers *peerTable
	// 254-p3-impl §3.3: settings.get's cache (SetSettingsSource; nil = E_UNSUPPORTED)
	settings *settingsCache
	// design D-6: the last settings.set ended with halow-setkey rc 6 (its restore did not verify); status key 15 says so
	// until a later settings.set succeeds
	settingsRestoreBad atomic.Bool
	roGlobal           bucket // read-only verbs, helper-wide (readonly.go)
	sessSign           bucket // sign.session, helper-wide (readonly.go)
	// 254-p3-impl §3.7.4: the update verbs (SetUpdateSource; nil = E_UNSUPPORTED)
	upd            *updater
	bulk           BulkSys     // §3.8.2 (nil = no bulk verbs, no http field)
	httpBindFailed atomic.Bool // provd's poll: its bind of http.2 failed (status key 15)
	psksRate       bucket      // psks.get: 1/s
	clock          func() time.Time
	r              *RSource // SL-3: R is the state (SetR; nil = the v1 path)
	// SL-3 S6: what ota-gate reads without n.mu (I7) — SetR / SetRStore keep them; and maintenance mode (maint.go)
	gateR       atomic.Pointer[RSource]
	gateStore   atomic.Pointer[rwrite.Store]
	applying    atomic.Bool // #255 runtime apply: a committed change is being applied (set in the handler, cleared by ApplyDone)
	maintMu     sync.Mutex
	maint       *maintState
	maintLoaded bool
	// #174 time.set: the expiry of the nonce the last verified owner-op used (its issue time = exp - nonceLife)
	opNonceExp time.Time
}

type nonce struct {
	h            []byte
	node, helper []byte
	exp          time.Time
	nodeUsed     bool
	helperUsed   bool
}

// New wires a node.
func New(p provstore.Paths, ks keystore.Identity, sys Sys, log func(string, ...any)) *Node {
	b := make([]byte, 16)
	rand.Read(b)
	return &Node{P: p, KS: ks, Sys: sys, BootID: b, nonces: map[string]*nonce{}, Log: log,
		roGlobal: bucket{rate: roGlobalRate, burst: roGlobalBurst}, sessSign: bucket{rate: sessSignRate, burst: sessSignBurst}, psksRate: bucket{rate: 1, burst: 1}}
}

func rnd(n int) []byte { b := make([]byte, n); rand.Read(b); return b }

func bytesArg(m cbor.Map, k int, n int) ([]byte, *Error) {
	v, ok := m.Get(k)
	if !ok {
		return nil, fail(ESchema, "missing arg %d", k)
	}
	b, ok := v.([]byte)
	if !ok || (n > 0 && len(b) != n) {
		return nil, fail(ESchema, "arg %d: want %d bytes", k, n)
	}
	return b, nil
}

// onlyKeys rejects extra fields in helper args (the helper's own schema is closed).
func onlyKeys(m cbor.Map, keys ...uint64) *Error {
	allowed := map[uint64]bool{}
	for _, k := range keys {
		allowed[k] = true
	}
	for _, e := range m {
		k, ok := e.K.(uint64)
		if !ok || !allowed[k] {
			return fail(ESchema, "unexpected arg %v", e.K)
		}
	}
	return nil
}

// Handle dispatches one decoded request map and returns the response map (no per-connection quota; NewConn has one).
func (n *Node) Handle(req cbor.Map) cbor.Map { return n.handle(req, nil) }

// handle: the verb is decoded before the mutex — read-only verbs never take it (readonly.go, 254-p2-impl F-P44).
func (n *Node) handle(req cbor.Map, conn *bucket) cbor.Map { return n.handleQ(req, conn, nil) }

func (n *Node) handleQ(req cbor.Map, conn, statusConn *bucket) cbor.Map {
	idAny, _ := req.Get(2)
	id, _ := idAny.(uint64)
	verbAny, _ := req.Get(1)
	verb, _ := verbAny.(string)
	argsAny, _ := req.Get(3)
	args, ok := argsAny.(cbor.Map)
	if len(req) != 3 || !ok || verb == "" {
		return cbor.M(1, id, 2, uint64(ESchema), 3, cbor.M())
	}
	if readOnlyVerbs[verb] {
		res, err := n.readOnly(verb, args, conn, statusConn)
		if err != nil {
			if err.Code != ERate { // a quota refusal is the caller's pacing, not an event
				n.Log("verb %s refused: code %d (%s)", verb, err.Code, err.Reason)
			}
			return cbor.M(1, id, 2, uint64(err.Code), 3, errBody(err))
		}
		return cbor.M(1, id, 2, uint64(OK), 3, res)
	}
	if verb == "update.check" { // not under n.mu (254-p3-impl D-12): precheck-node takes seconds
		res, err := n.updateCheck(args)
		if err != nil {
			if err.Code != ERate {
				n.Log("verb %s refused: code %d (%s)", verb, err.Code, err.Reason)
			}
			return cbor.M(1, id, 2, uint64(err.Code), 3, errBody(err))
		}
		return cbor.M(1, id, 2, uint64(OK), 3, res)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	res, err := n.dispatch(verb, args)
	if err != nil {
		n.Log("verb %s refused: code %d (%s)", verb, err.Code, err.Reason)
		return cbor.M(1, id, 2, uint64(err.Code), 3, errBody(err))
	}
	return cbor.M(1, id, 2, uint64(OK), 3, res)
}

var stateChanging = map[string]bool{"claim.verify": true, "claim.replay": true, "net.apply": true, "network.leave": true,
	"owner.add": true, "owner.remove": true, "settings.set": true, "root_password.reset": true, "ssh_keys.set": true,
	"silence.enter": true, "silence.exit": true, "maint.enter": true, "maint.exit": true, "reset": true,
	"time.set": true, "addr.repick": true}

// commitOnly: state-changing verbs that only commit the record (no save, no wireless) — 254-wireless-txn §4.1
var commitOnly = map[string]bool{"owner.add": true, "owner.remove": true}

// wirelessVerbs: the v1 verbs that write the wireless (through halow-setkey). On a #255 helper they never take the v1
// path (SL-2 re-freeze 2026-12-01, design §6.1): at runtime nothing writes the wireless; with R wired they commit to R
// and take effect at the next boot (SL-3 S4), without R they are refused.
var wirelessVerbs = map[string]bool{"net.apply": true, "network.leave": true, "settings.set": true}

func (n *Node) dispatch(verb string, a cbor.Map) (cbor.Map, *Error) {
	if stateChanging[verb] && n.Sys.IsTrial() {
		return nil, fail(EBusy, "trial slot (updating)")
	}
	if stateChanging[verb] && n.R2Verdict != nil {
		switch code := n.R2Verdict(); {
		// #255 runtime apply (design v3 §4b, §5.1 H4): a committed change is being applied in this boot. Decided
		// before the verdict is looked at: inside the window it reads as f5 (`converged` is absent), and the answer
		// must be "wait". (A case of this switch, not a statement above it: tests/wbox helper-notrial patches the
		// lines just above with these as its context.)
		case n.applying.Load():
			return nil, fail(EBusy, "a change is being applied — %s refused", verb)
		case code == "valid":
		case code == "f1" && verb == "claim.verify":
		default:
			return nil, fail(EState, "#255 verdict %q — %s refused", code, verb)
		}
	}
	// SL-3 S7: R is the only state (the v1 path that wrote p5 is gone). Before SetR — a start-up window, or a
	// helper that never wires R — nothing that changes or needs the record answers.
	if n.r == nil {
		if stateChanging[verb] {
			return nil, fail(EState, "#255: R is not wired — %s refused", verb)
		}
		if verb == "nonce" {
			return n.newNonce(a)
		}
		return nil, fail(EStorage, "#255: R is not wired yet")
	}
	return n.dispatchR(verb, a)
}

// ---- nonces (one-time, 60 s, bound to h; <= 4 open per h, oldest dropped — 219 §8) ------------------------------

// nonceLife: how long a nonce is valid (219 §8)
const nonceLife = 60 * time.Second

func (n *Node) newNonce(a cbor.Map) (cbor.Map, *Error) {
	if e := onlyKeys(a, 1); e != nil {
		return nil, e
	}
	h, e := bytesArg(a, 1, 32)
	if e != nil {
		return nil, e
	}
	now := n.Sys.Now()
	var same []*nonce
	for k, v := range n.nonces {
		if now.After(v.exp) {
			delete(n.nonces, k)
		} else if subtle.ConstantTimeCompare(v.h, h) == 1 {
			same = append(same, v)
		}
	}
	for len(same) >= 4 {
		oldest := same[0]
		for _, s := range same {
			if s.exp.Before(oldest.exp) {
				oldest = s
			}
		}
		delete(n.nonces, hex.EncodeToString(oldest.helper))
		same = same[:len(same)-1]
	}
	nn := &nonce{h: h, node: rnd(32), helper: rnd(32), exp: now.Add(nonceLife)}
	n.nonces[hex.EncodeToString(nn.helper)] = nn
	return cbor.M(1, nn.node, 2, nn.helper), nil
}

// takeNodeNonce returns the newest unused nonce_node issued for h (consumed: one claim attempt per nonce).
func (n *Node) takeNodeNonce(h []byte) []byte {
	now := n.Sys.Now()
	var best *nonce
	for _, v := range n.nonces {
		if !v.nodeUsed && now.Before(v.exp) && subtle.ConstantTimeCompare(v.h, h) == 1 && (best == nil || v.exp.After(best.exp)) {
			best = v
		}
	}
	if best == nil {
		return nil
	}
	best.nodeUsed = true
	return best.node
}

// takeHelperNonce consumes nonce_helper (ANY verification attempt consumes it, 219 §5.7); nil if not valid for h.
func (n *Node) takeHelperNonce(h, nonceHelper []byte) bool {
	k := hex.EncodeToString(nonceHelper)
	v, ok := n.nonces[k]
	if !ok {
		return false
	}
	valid := !v.helperUsed && n.Sys.Now().Before(v.exp) && subtle.ConstantTimeCompare(v.h, h) == 1
	v.helperUsed = true
	delete(n.nonces, k)
	return valid
}

// ---- signing (purpose fixed, content assembled here; 0.5/s per connection is the server's, 2/s global here) -------

func (n *Node) sign(verb string, a cbor.Map) (cbor.Map, *Error) {
	now := n.Sys.Now()
	var keep []time.Time
	for _, t := range n.signLog {
		if now.Sub(t) < time.Second {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 2 {
		n.signLog = keep
		return nil, fail(ERate, "signing rate (2/s global)")
	}
	n.signLog = append(keep, now)
	switch verb {
	case "sign.ecdh_proof":
		if e := onlyKeys(a); e != nil {
			return nil, e
		}
		sig, err := n.KS.SignPurpose(keystore.PurposeECDH)
		if err != nil {
			return nil, fail(ESchema, "%v", err)
		}
		return cbor.M(1, sig), nil
	default: // sign.peer: nonce_app (peer), h; nonce_node is ours
		if e := onlyKeys(a, 1, 2); e != nil {
			return nil, e
		}
		na, e := bytesArg(a, 1, 32)
		if e != nil {
			return nil, e
		}
		h, e := bytesArg(a, 2, 32)
		if e != nil {
			return nil, e
		}
		nn := rnd(32)
		sig, err := n.KS.SignPurpose(keystore.PurposePeer, na, nn, h)
		if err != nil {
			return nil, fail(ESchema, "%v", err)
		}
		return cbor.M(1, nn, 2, sig), nil
	}
}

// ---- PSKs (HKDF outputs only; never owner_tag_key / net_root) ----------------------------------------------------

// psks: {1: [psk_owner…], 2: psk_member, 3: psk_replay}. No adv_owner / adv_member (keys 4/5) in P2: B16 is #255, and
// a compromised provd must not get them (254-p2-impl §1.3, §8).
// A chip that does not answer fails the whole request (EBusy): provd keeps the set it has and asks again, where a
// set with a key left out would have replaced it (255-608b-impl.md §2.4).
func (n *Node) psks(rec *provstore.Record) (cbor.Map, *Error) {
	dev := n.KS.DeviceID()
	owners := []any{}
	for _, o := range rec.Owners {
		owners = append(owners, proto.PskOwner(o.TagKey, dev))
	}
	var replay, member any
	if len(rec.Owners) == 1 {
		z, err := n.KS.ECDH(rec.Owners[0].EncPub)
		if errors.Is(err, keystore.ErrTransient) {
			return nil, chipBusy(err)
		}
		if err == nil {
			replay = proto.PskReplay(z, dev)
		}
	}
	if rec.Net != nil {
		root, err := n.netRoot(rec)
		if err != nil {
			return nil, chipBusy(err)
		}
		if root != nil {
			member = proto.PskMember(root, rec.Net.NetID, uint32(rec.Net.Version))
		}
	}
	return cbor.M(1, owners, 2, member, 3, replay), nil
}

// chipBusy is the answer when the identity backend could not do its part right now (keystore.ErrTransient): the
// request may be sent again; it says nothing about the request's data.
func chipBusy(err error) *Error { return fail(EBusy, "identity backend: %v", err) }

// ---- claim (§6.1) --------------------------------------------------------------------------------------------------

const pwAlpha = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

// genPassword: 24 characters from a 56-character set by rejection sampling (bytes >= 224 = 256 - 256%56 are redrawn,
// so every character is equally likely; ~139 bits).
func genPassword() string {
	out := make([]byte, 0, 24)
	for len(out) < 24 {
		for _, v := range rnd(32) {
			if int(v) < 256-256%len(pwAlpha) && len(out) < 24 {
				out = append(out, pwAlpha[int(v)%len(pwAlpha)])
			}
		}
	}
	return string(out)
}

// claimCheck: claim.verify's arguments and proofs (219 §5.3 / §5.4), shared by the v1 path and R (SL-3).
func (n *Node) claimCheck(rec *provstore.Record, a cbor.Map) (ownerPub, encPub []byte, e *Error) {
	if e := onlyKeys(a, 1, 2, 3, 4, 5); e != nil {
		return nil, nil, e
	}
	h, e := bytesArg(a, 1, 32)
	if e != nil {
		return nil, nil, e
	}
	resp, e := bytesArg(a, 2, 32)
	if e != nil {
		return nil, nil, e
	}
	ownerPub, e = bytesArg(a, 3, 65)
	if e != nil {
		return nil, nil, e
	}
	encPub, e = bytesArg(a, 4, 65)
	if e != nil {
		return nil, nil, e
	}
	sigEnc, e := bytesArg(a, 5, 64)
	if e != nil {
		return nil, nil, e
	}
	if rec.State != provstore.Legacy && rec.State != provstore.Unclaimed {
		return nil, nil, fail(EForbidden, "state %s cannot be claimed", rec.State)
	}
	nn := n.takeNodeNonce(h)
	if nn == nil {
		return nil, nil, fail(EForbidden, "no nonce for this session")
	}
	// the node recomputes ClientChal from ITS nonce, ITS DAC and the owner_pub about to be stored (219 §5.4)
	ok, kerr := n.KS.CheckMac(proto.ClientChal(nn, h, n.KS.Cert(), ownerPub), resp)
	if kerr != nil {
		return nil, nil, chipBusy(kerr)
	}
	if !ok {
		return nil, nil, fail(EForbidden, "CheckMac")
	}
	if !proto.VerifyES256(ownerPub, append([]byte(proto.LabelOwnerEnc), encPub...), sigEnc) {
		return nil, nil, fail(EForbidden, "sig_enc")
	}
	// legacy safety gate — only after CheckMac passed (219 §5.3)
	if rec.State == provstore.Legacy && !n.Sys.DevOpen() {
		keys, _ := n.Sys.AuthorizedKeys()
		if len(keys) == 0 {
			return nil, nil, fail(EUnsupported, "no-ssh-key")
		}
	}
	return ownerPub, encPub, nil
}

// replayCheck: claim.replay's rate limit, envelope, owner-op and CheckMac (shared by the v1 path and R, SL-3 S4).
func (n *Node) replayCheck(rec *provstore.Record, a cbor.Map) (provstore.Owner, *Error) {
	if e := onlyKeys(a, 1, 2); e != nil {
		return provstore.Owner{}, e
	}
	h, e := bytesArg(a, 1, 32)
	if e != nil {
		return provstore.Owner{}, e
	}
	envRaw, e := bytesArg(a, 2, 0)
	if e != nil {
		return provstore.Owner{}, e
	}
	now := n.Sys.Now()
	var recent []time.Time
	for _, t := range n.replayF {
		if now.Sub(t) < time.Hour {
			recent = append(recent, t)
		}
	}
	n.replayF = recent
	if len(recent) >= 10 {
		return provstore.Owner{}, fail(ERate, "claim.replay failures (10/h)")
	}
	failOnce := func(code int, why string) (provstore.Owner, *Error) {
		n.replayF = append(n.replayF, now)
		return provstore.Owner{}, fail(code, "%s", why)
	}
	if (rec.State != provstore.Claimed && rec.State != provstore.Member) || len(rec.Owners) != 1 {
		return failOnce(EForbidden, "replay needs exactly one owner")
	}
	typ, body, e := decodeEnvelope(envRaw)
	if e != nil {
		return failOnce(e.Code, e.Reason)
	}
	if typ != "claim/replay" {
		return failOnce(EForbidden, "envelope type")
	}
	resp, e := bytesArg(body, 1, 32)
	if e != nil {
		return failOnce(e.Code, e.Reason)
	}
	owner := rec.Owners[0]
	// the node nonce is taken BEFORE the owner-op is verified: verifyOwnerOp consumes every nonce entry it tries
	// (node half included, takeHelperNonce deletes the entry), so taking it afterwards found nothing or an older one
	// and claim.replay failed unless map iteration happened to spare it (found by the claim-lock fix tests,
	// TestReplayOK). One `nonce` call now serves both: node half -> CheckMac, helper half -> owner-op.
	nn := n.takeNodeNonce(h)
	if _, e := n.verifyOwnerOp(h, typ, body, [][]byte{owner.Pub}); e != nil {
		return failOnce(e.Code, e.Reason)
	}
	if nn == nil {
		return failOnce(EForbidden, "CheckMac")
	}
	ok, kerr := n.KS.CheckMac(proto.ClientChal(nn, h, n.KS.Cert(), owner.Pub), resp)
	if kerr != nil {
		// the backend could not tell (#255 chip backend §3.4): nothing passes, and it is not one of the ten wrong
		// answers an hour — a chip that is unsteady for a moment must not lock the owner out
		return provstore.Owner{}, chipBusy(kerr)
	}
	if !ok {
		return failOnce(EForbidden, "CheckMac")
	}
	return owner, nil
}

// ---- owner-op (219 §5.7) ---------------------------------------------------------------------------------------------

// decodeEnvelope strictly decodes a request envelope and returns its type and body.
func decodeEnvelope(raw []byte) (string, cbor.Map, *Error) {
	if len(raw) > 65536 {
		return "", nil, fail(ESchema, "envelope > 64 KiB")
	}
	x, err := cbor.Decode(raw)
	if err != nil {
		return "", nil, fail(ESchema, "envelope not strict deterministic CBOR: %v", err)
	}
	m, ok := x.(cbor.Map)
	if !ok {
		return "", nil, fail(ESchema, "envelope not a map")
	}
	t, _ := m.Get(2)
	typ, ok := t.(string)
	if !ok {
		return "", nil, fail(ESchema, "envelope type")
	}
	b, _ := m.Get(3)
	body, ok := b.(cbor.Map)
	if !ok {
		return "", nil, fail(ESchema, "envelope body")
	}
	return typ, body, nil
}

// verifyOwnerOp: owner-op at body key 31, verb == envelope type, signature by one of owners over the input the
// helper assembles from h, its nonce_helper and the args_hash it computes from the decoded body.
func (n *Node) verifyOwnerOp(h []byte, typ string, body cbor.Map, owners [][]byte) ([]byte, *Error) {
	opAny, ok := body.Get(31)
	if !ok {
		return nil, fail(EForbidden, "no owner-op")
	}
	op, ok := opAny.(cbor.Map)
	if !ok || len(op) != 2 {
		return nil, fail(EForbidden, "owner-op shape")
	}
	va, _ := op.Get(1)
	sa, _ := op.Get(2)
	verb, ok1 := va.(string)
	sig, ok2 := sa.([]byte)
	if !ok1 || !ok2 || verb != typ {
		return nil, fail(EForbidden, "owner-op verb != envelope type")
	}
	ah, err := proto.ArgsHash(body)
	if err != nil {
		return nil, fail(EForbidden, "args_hash")
	}
	// the owner-op does not carry nonce_helper: try every unexpired one issued for this h (each attempt consumes)
	for k, v := range n.nonces {
		if subtle.ConstantTimeCompare(v.h, h) != 1 || v.helperUsed {
			continue
		}
		nonceHelper, _ := hex.DecodeString(k)
		in, err := proto.OwnerOpInput(h, nonceHelper, typ, ah)
		if err != nil {
			continue
		}
		var hit []byte
		for _, o := range owners {
			if proto.VerifyES256(o, in, sig) {
				hit = o
			}
		}
		exp := v.exp
		if n.takeHelperNonce(h, nonceHelper) && hit != nil {
			n.opNonceExp = exp
			return hit, nil
		}
	}
	return nil, fail(EForbidden, "owner-op signature / nonce")
}

func ownerPubs(rec *provstore.Record) [][]byte {
	var out [][]byte
	for _, o := range rec.Owners {
		out = append(out, o.Pub)
	}
	return out
}

// ownerOpType: the envelope type each owner-op verb must carry (silence/* exist on a #255 helper only, SL-3 §4).
var ownerOpType = map[string]string{"net.apply": "network/join", "network.leave": "network/leave", "owner.add": "owner/add",
	"owner.remove": "owner/remove", "settings.set": "settings/set", "root_password.reset": "root_password/reset",
	"diag.bundle": "diag/bundle", "ssh_keys.set": "ssh_keys/set", "update.prepare": "update/prepare",
	"update.apply": "update/apply", "bulk.open": "bulk/open", "bulk.close": "bulk/close",
	"silence.enter": "silence/enter", "silence.exit": "silence/exit", "maint.enter": "maint/enter", "maint.exit": "maint/exit",
	"reset": "reset", "time.set": "time/set", "addr.repick": "addr/repick"}

var sshLine = regexp.MustCompile(`^ssh-ed25519 [A-Za-z0-9+/=]{1,200}( [ -~]{0,40})?$`)

// sshArg: ssh_keys/set's list — 0..8 ed25519 lines, trimmed, duplicates dropped, order kept.
func sshArg(body cbor.Map) ([]string, *Error) {
	la, _ := body.Get(1)
	list, ok := la.([]any)
	if !ok || len(list) > 8 {
		return nil, fail(ESchema, "keys: 0..8 lines")
	}
	var lines []string
	want := map[string]bool{}
	for _, l := range list {
		s, ok := l.(string)
		if !ok || len(s) > 256 || strings.ContainsAny(s, "\r\n") {
			return nil, fail(ESchema, "key line rejected")
		}
		s = strings.TrimSpace(s) // the form AuthorizedKeys() reads back (main.go AuthorizedKeys)
		if !sshLine.MatchString(s) {
			return nil, fail(ESchema, "key line rejected")
		}
		if !want[s] {
			want[s] = true
			lines = append(lines, s)
		}
	}
	return lines, nil
}

// ownerAddArg: owner/add's {1: pub, 2: enc_pub, 3: sig_enc}, sig_enc checked.
func ownerAddArg(body cbor.Map) (pub, enc []byte, e *Error) {
	if pub, e = bytesArg(body, 1, 65); e != nil {
		return nil, nil, e
	}
	if enc, e = bytesArg(body, 2, 65); e != nil {
		return nil, nil, e
	}
	se, e := bytesArg(body, 3, 64)
	if e != nil {
		return nil, nil, e
	}
	if !proto.VerifyES256(pub, append([]byte(proto.LabelOwnerEnc), enc...), se) {
		return nil, nil, fail(EForbidden, "sig_enc")
	}
	return pub, enc, nil
}

// ---- net.apply (§4.4) --------------------------------------------------------------------------------------------------

// netRoot decrypts the stored net_secrets to read net_root (kept inside the helper).
// An error = the identity backend could not decrypt right now (keystore.ErrTransient); nil, nil = the data is not usable.
func (n *Node) netRoot(rec *provstore.Record) ([]byte, error) {
	pt, err := n.openStoredSecrets(rec.Net.Secrets) // stored: not re-verified (handover, 254-wireless-txn §2)
	if pt == nil {
		return nil, err
	}
	return secretField(pt, 2), nil
}

// openSecrets verifies this node's net_secrets and opens it only when it belongs to the net_config being applied: its
// net_id / version (the same payload values decryptSecrets uses as the KDF context) must equal netID / version — else a
// forwarder could pair a new net_config with an older (or another network's) secrets that a removed member knows
// (254-net-update-members.md §2.2-5, F10).
// An error = the identity backend could not decrypt right now (keystore.ErrTransient); nil, nil = not acceptable.
func (n *Node) openSecrets(raw []byte, admins [][]byte, netID []byte, version uint64) (cbor.Map, error) {
	x, err := cbor.Decode(raw)
	if err != nil {
		return nil, nil
	}
	s, err := cose.VerifySign1(x, cose.CTSecrets, proto.LabelSecrets, admins)
	if err != nil {
		return nil, nil
	}
	nid, _ := s.Payload.Get(1)
	ver, _ := s.Payload.Get(2)
	nidB, ok1 := nid.([]byte)
	verU, ok2 := ver.(uint64)
	if !ok1 || !ok2 || verU != version || subtle.ConstantTimeCompare(nidB, netID) != 1 {
		return nil, nil
	}
	return n.decryptSecrets(s)
}

func secretField(m cbor.Map, k int) []byte {
	v, _ := m.Get(k)
	b, _ := v.([]byte)
	return b
}

type parsedNet struct {
	cfgRaw, secRaw []byte
	netID          []byte
	version        uint64
	admins         [][]byte
	meshID         string
	channel        string
	sae            string
}

// parseNet verifies net_config (signed by signers) and this node's net_secrets (signed by the same admins set).
func (n *Node) parseNet(cfgItem, secItem any, signers [][]byte) (*parsedNet, *Error) {
	c, err := cose.VerifySign1(cfgItem, cose.CTNetcfg, proto.LabelNetcfg, signers)
	if err != nil {
		return nil, fail(EBadObject, "net_config")
	}
	p := &parsedNet{}
	nid, _ := c.Payload.Get(1)
	ver, _ := c.Payload.Get(2)
	var ok bool
	if p.netID, ok = nid.([]byte); !ok || len(p.netID) != 16 {
		return nil, fail(EBadObject, "net_id")
	}
	if p.version, ok = ver.(uint64); !ok || p.version == 0 || p.version > 0xffffffff {
		return nil, fail(EBadObject, "net_version")
	}
	ad, _ := c.Payload.Get(8)
	al, ok := ad.([]any)
	if !ok || len(al) == 0 || len(al) > 4 {
		return nil, fail(EBadObject, "admins")
	}
	for _, a := range al {
		b, ok := a.([]byte)
		if !ok || len(b) != 65 {
			return nil, fail(EBadObject, "admin")
		}
		p.admins = append(p.admins, b)
	}
	hl, _ := c.Payload.Get(6)
	halow, ok := hl.(cbor.Map)
	if !ok {
		return nil, fail(EBadObject, "halow")
	}
	ssid, _ := halow.Get(1)
	ch, _ := halow.Get(2)
	if p.meshID, ok = ssid.(string); !ok || p.meshID == "" {
		return nil, fail(EBadObject, "ssid")
	}
	chU, ok := ch.(uint64)
	if !ok {
		return nil, fail(EBadObject, "channel")
	}
	p.channel = fmt.Sprint(chU)
	p.cfgRaw, _ = cbor.Encode(cfgItem)
	p.secRaw, _ = cbor.Encode(secItem)
	pt, kerr := n.openSecrets(p.secRaw, signers, p.netID, p.version)
	if kerr != nil {
		return nil, chipBusy(kerr)
	}
	if pt == nil {
		return nil, fail(EBadObject, "net_secrets")
	}
	sae := secretField(pt, 1)
	if sae == nil {
		if s, ok := func() (string, bool) { v, _ := pt.Get(1); s, ok := v.(string); return s, ok }(); ok {
			sae = []byte(s)
		}
	}
	if len(sae) < 8 {
		return nil, fail(EBadObject, "sae_password")
	}
	p.sae = string(sae)
	return p, nil
}

func (n *Node) adminsOf(cfg any) [][]byte {
	t, ok := cfg.(cbor.Tag)
	if !ok {
		return nil
	}
	a, ok := t.V.([]any)
	if !ok || len(a) != 4 {
		return nil
	}
	pl, ok := a[2].([]byte)
	if !ok {
		return nil
	}
	x, err := cbor.Decode(pl)
	if err != nil {
		return nil
	}
	m, _ := x.(cbor.Map)
	ad, _ := m.Get(8)
	al, _ := ad.([]any)
	var out [][]byte
	for _, v := range al {
		if b, ok := v.([]byte); ok {
			out = append(out, b)
		}
	}
	return out
}

func hasPub(set [][]byte, p []byte) bool {
	for _, q := range set {
		if subtle.ConstantTimeCompare(q, p) == 1 {
			return true
		}
	}
	return false
}
