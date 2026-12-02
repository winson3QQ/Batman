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
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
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
	"batman-prov/seam"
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
type Sys interface {
	IsTrial() bool                                                 // batman-slot is-trial rc 0
	Persist(record, meta, identity, txn string) (int, string)      // batman-config-save --prov-only
	GetP5(dir string) (int, string)                                // batman-config-save --prov-get
	Save() (int, string)                                           // batman-config-save --save (after a lock/shadow change)
	SetKeyNoPersist(meshKey, meshID string, channel string) error  // halow-setkey --no-persist; a *SetkeyError on failure
	CurrentWireless() (meshKey, meshID, channel string, err error) // the live values (the pre-change snapshot in .txn)
	// docs/design/254-wireless-txn.md
	SaveTxn(token string) (int, string)                     // batman-config-save --save --txn <token> (while .txn + marker hold it)
	ForgetMesh() error                                      // halow-setkey --forget-mesh --no-persist; a *SetkeyError on failure
	RadioState() (disabled, inKeyguardMark bool, err error) // the morse radio's uci disabled; listed in the keyguard mark
	SetMeshExpect(me string) error                          // p6 prov-state field 6 only
	CheckRestorable(key, id, ch string) error               // halow-setkey --check-only + sae encryption (§15.1)
	LiveMeshUp() bool                                       // the radio is up on the uci mesh id (meshjoin_radio_up, §15.4)
	ApplyLock(rootHash string) error                        // prov_apply_lock --hash-stdin: doors first, the hash last (§5.3)
	RestoreRoot(prev string) error                          // prov_apply_lock --restore-stdin: root's previous field back ("" -> "!")
	RootField() (string, error)                             // root's current shadow field
	MarkLockIncomplete()                                    // p6 lock-status LOCK-INCOMPLETE
	SetLastKnown(state string) error                        // p6 prov-state field 3 only (claim / replay commit)
	CryptPassword(pw string) (string, error)
	AuthorizedKeys() ([]string, error)
	SetAuthorizedKeys(lines []string) error
	DevOpen() bool
	WriteTxnMarker(token string) error // $RUNDIR/prov-txn
	ClearTxnMarker()
	DiagBundle() ([]byte, error)
	RemoveMeshMarkers() error // p6 mesh-expected / mesh-joined (network/leave)
	// 254-p3-impl §3.3: halow-setkey --rollback (P3 mode); the exit code (0 / 2 / 3 / 4 / 5 / 6, else unknown)
	SetCountry(cc string) int
	SetAP(ssid, passphrase string) int // the passphrase over stdin
	Now() time.Time
}

// Node is the helper state of one boot.
type Node struct {
	mu      sync.Mutex
	P       provstore.Paths
	KS      keystore.Identity
	Sys     Sys
	BootID  []byte // 16 B, this helper's per-boot id (sig_static input)
	nonces  map[string]*nonce
	signLog []time.Time
	replayF []time.Time
	Log     func(string, ...any)
	// Verdict is this boot's --boot verdict; unknown(*) freezes every state-changing verb (round-6 B-M2)
	Verdict string
	// R2Verdict (#255, design §5.2 / §11) returns this boot's RUNDIR verdict code (converge.ReadVerdict); nil = not
	// wired. factory-pending / f5 / anything unknown refuse every state change; f1 allows claim.verify only.
	R2Verdict func() string
	// 254-wireless-txn §15: an apply of this lifetime ended "changed, not verified"; the last verb-triggered Finish
	// failure; the last commit-only resolve
	lastFinishFail time.Time
	finishFails    int // consecutive Finish failures (the backoff doubles, §16.1)
	// #254 L111: why the last finish() failed (written by finish only, under mu); the boot retry's clock (nil = the
	// package default bootRetrySleep)
	lastFinishCause finishCause
	retrySleep      func(time.Duration)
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
	maintMu     sync.Mutex
	maint       *maintState
	maintLoaded bool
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
		roGlobal: bucket{rate: roGlobalRate, burst: roGlobalBurst}, psksRate: bucket{rate: 1, burst: 1}}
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
	"silence.enter": true, "silence.exit": true, "maint.enter": true, "maint.exit": true}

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
	if n.R2Verdict != nil && wirelessVerbs[verb] && n.r == nil {
		return nil, fail(EState, "#255: %s refused — wireless changes go through R and a reboot", verb)
	}
	if stateChanging[verb] && n.R2Verdict != nil {
		switch code := n.R2Verdict(); {
		case code == "valid":
		case code == "f1" && verb == "claim.verify":
		default:
			return nil, fail(EState, "#255 verdict %q — %s refused", code, verb)
		}
	}
	if stateChanging[verb] && (n.Verdict == "" || strings.HasPrefix(n.Verdict, "unknown")) {
		return nil, fail(EState, "this boot's verdict is %q — state changes refused", n.Verdict)
	}
	if n.r != nil {
		return n.dispatchR(verb, a)
	}
	// §18.4 (review 4 A m6 / B m9): no new wireless change while batman-slot writes the other slot — its freshness
	// gate (`--check`: .txn -> refused) has already run, so a change failing now would leave a .txn the new slot never
	// sees. The marker is batman-slot's own (root-only run dir; removed on its exit, gone at the next boot).
	if (verb == "net.apply" || verb == "network.leave" || verb == "settings.set") && n.otaBusy() {
		return nil, fail(EBusy, "an OTA is being written (batman-slot) — retry after it")
	}
	// docs/design/254-wireless-txn.md §4.1: an unfinished wireless change is finished before a verb that saves or changes
	// the wireless; commit-only verbs never Finish (an owner can always remove a co-owner, even with a dead radio) but
	// never commit on an overlay older than p5 either
	if !commitOnly[verb] && stateChanging[verb] && provstore.TxnPresent(n.P) {
		if e := n.finishGated("before " + verb); e != nil {
			return nil, fail(EState, "an earlier network change could not be finished (%s)", e.Reason)
		}
	}
	rec, _, err := provstore.LoadOverlay(n.P)
	if (err != nil || rec == nil) && verb != "nonce" { // the read-only verbs (readonly.go) never get here
		return nil, fail(EUnsupported, "no usable provisioning record (%v)", err)
	}
	switch verb {
	case "info.counter":
		if e := onlyKeys(a); e != nil {
			return nil, e
		}
		return cbor.M(1, rec.ClaimedCounter), nil
	case "nonce":
		return n.newNonce(a)
	case "sign.static", "sign.ecdh_proof", "sign.peer":
		return n.sign(verb, a)
	case "psks.get":
		if e := onlyKeys(a); e != nil {
			return nil, e
		}
		if !n.psksRate.take(n.now()) { // 254-p2-impl §4.3: 1/s (provd re-fetches single-flight)
			return nil, fail(ERate, "psks.get: 1/s")
		}
		return n.psks(rec), nil
	case "claim.verify":
		return n.claimVerify(rec, a)
	case "claim.replay":
		return n.claimReplay(rec, a)
	case "net.apply", "network.leave", "owner.add", "owner.remove", "settings.set", "root_password.reset",
		"diag.bundle", "ssh_keys.set", "update.prepare", "update.apply", "bulk.open", "bulk.close":
		return n.ownerOpVerb(verb, rec, a)
	}
	return nil, fail(ESchema, "unknown verb %q", verb) // incl. keystore.ecdh, persist, keystore.sign, any reset: none exist (§4.1)
}

// ---- nonces (one-time, 60 s, bound to h; <= 4 open per h, oldest dropped — 219 §8) ------------------------------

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
	nn := &nonce{h: h, node: rnd(32), helper: rnd(32), exp: now.Add(60 * time.Second)}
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
	case "sign.static":
		if e := onlyKeys(a, 1); e != nil {
			return nil, e
		}
		sp, e := bytesArg(a, 1, 32)
		if e != nil {
			return nil, e
		}
		sig, err := n.KS.SignPurpose(keystore.PurposeStatic, sp, n.BootID)
		if err != nil {
			return nil, fail(ESchema, "%v", err)
		}
		return cbor.M(1, sig, 2, n.BootID), nil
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
func (n *Node) psks(rec *provstore.Record) cbor.Map {
	dev := n.KS.DeviceID()
	owners := []any{}
	for _, o := range rec.Owners {
		owners = append(owners, proto.PskOwner(o.TagKey, dev))
	}
	var replay, member any
	if len(rec.Owners) == 1 {
		if z, err := n.KS.ECDH(rec.Owners[0].EncPub); err == nil {
			replay = proto.PskReplay(z, dev)
		}
	}
	if rec.Net != nil {
		if root := n.netRoot(rec); root != nil {
			member = proto.PskMember(root, rec.Net.NetID, uint32(rec.Net.Version))
		}
	}
	return cbor.M(1, owners, 2, member, 3, replay)
}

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

// cfgSaveBusy: batman-config-save --save found another instance writing p5 (it waits 10 s, then exits 1 with this
// line; batman-config-save:190-224). Retried once (claim-lock fix §5.3).
func cfgSaveBusy(rc int, out string) bool {
	return rc == 1 && strings.Contains(out, "another batman-config-save is writing p5")
}

func (n *Node) saveRetry() (int, string) {
	rc, out := n.Sys.Save()
	if cfgSaveBusy(rc, out) {
		n.Log("--save: p5 busy, retrying once")
		rc, out = n.Sys.Save()
	}
	return rc, out
}

func lastOf(s string) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	return l[len(l)-1]
}

// setPassword is the password step shared by claim / claim.replay / root_password.reset (docs/design/
// 254-claim-lock-fix.md §5.3). The password is handed out only once p5 holds it:
//   - hash or lock failure (doors first, hash last): shadow keeps its previous value (an empty root became "!");
//     --save still runs (p5 is already claimed and must be seeded to allow OTAs) -> ELockIncomplete;
//   - --save failure (busy retried once): root's previous field is written back BEFORE the error — joinwatch's
//     --on-join would otherwise carry the never-delivered hash into p5 — then one best-effort --save so p5 follows the
//     restored value; a failed restore -> CRIT + lock-status LOCK-INCOMPLETE -> saveFailCode.
func (n *Node) setPassword(pw string, saveFailCode int) *Error {
	prev, perr := n.Sys.RootField()
	hash, err := n.Sys.CryptPassword(pw)
	if err == nil {
		err = n.Sys.ApplyLock(hash)
	} else {
		n.Sys.ApplyLock("") // no hash could be made: still lock the doors, an empty root becomes "!" (review A-m1)
	}
	if err != nil {
		n.Log("lock step failed: %v — no password handed out", err)
		// a late failure (after the shadow mv: sync / read-back) can leave the new hash live: put the previous field
		// back before anything is saved (review B-m2)
		if cur, cerr := n.Sys.RootField(); cerr == nil && hash != "" && cur == hash {
			if perr != nil || n.Sys.RestoreRoot(prev) != nil {
				n.Log("CRIT: the undelivered hash is live and could not be restored — recover with claim/replay or root_password/reset")
				n.Sys.MarkLockIncomplete()
			}
		}
		if rc, out := n.saveRetry(); rc != 0 {
			n.Log("--save after the failed lock step: rc=%d (%s)", rc, lastOf(out))
		}
		return fail(ELockIncomplete, "lock-incomplete: %v", err)
	}
	rc, out := n.saveRetry()
	if rc == 0 {
		return nil
	}
	n.Log("--save rc=%d (%s) — restoring root's previous shadow field, no password handed out", rc, lastOf(out))
	if perr != nil {
		n.Log("CRIT: root's previous shadow field unknown (%v): the live hash was never handed out — recover with claim/replay or root_password/reset", perr)
		n.Sys.MarkLockIncomplete()
	} else if rerr := n.Sys.RestoreRoot(prev); rerr != nil {
		n.Log("CRIT: restoring root's shadow field failed (%v): the live hash was never handed out — recover with claim/replay or root_password/reset", rerr)
		n.Sys.MarkLockIncomplete()
	} else if rc2, out2 := n.Sys.Save(); rc2 != 0 {
		n.Log("best-effort --save after the restore: rc=%d (%s)", rc2, lastOf(out2))
	}
	return fail(saveFailCode, "--save rc=%d", rc)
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
	if !n.KS.CheckMac(proto.ClientChal(nn, h, n.KS.Cert(), ownerPub), resp) {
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

func (n *Node) claimVerify(rec *provstore.Record, a cbor.Map) (cbor.Map, *Error) {
	ownerPub, encPub, e := n.claimCheck(rec, a)
	if e != nil {
		return nil, e
	}
	tag, adv, pw := rnd(32), rnd(32), genPassword()
	next := *rec
	next.Generation = rec.Generation + 1
	next.State = provstore.Claimed
	next.RadioManaged = rec.State == provstore.Unclaimed // legacy claim keeps the operator's radio (§1.4)
	next.ClaimedCounter = rec.ClaimedCounter + 1
	next.Owners = []provstore.Owner{{Pub: ownerPub, EncPub: encPub, TagKey: tag}}
	next.AdvOwnerKey = adv
	if err := n.commitTxn(&next, "", seam.ClaimAfterPersist); err != nil { // = commit + its killpoint
		return nil, err
	}
	n.peersRecordWritten(rec, &next) // a legacy node leaves its network (254-app-team-status T-N12)
	// committed: p6 last_known_state follows at once, so batman-prov-lock locks on any slot even if p5 is unreadable
	if err := n.Sys.SetLastKnown(string(provstore.Claimed)); err != nil {
		n.Log("claim: p6 last_known_state not updated: %v", err)
	}
	seam.At(seam.ClaimBeforeShadow, n.Log) // claimed in p5 + overlay + p6, not locked, no shadow-root
	// §6.1 step 4 (claim-lock fix §5.3): lock, hash last, --save; the password only once p5 holds it
	if e := n.setPassword(pw, ELockIncomplete); e != nil {
		n.Log("claim committed, lock / save incomplete (%s): the owner recovers with claim/replay", e.Reason)
		return nil, e
	}
	return cbor.M(1, tag, 2, adv, 3, pw), nil
}

func (n *Node) claimReplay(rec *provstore.Record, a cbor.Map) (cbor.Map, *Error) {
	owner, e := n.replayCheck(rec, a)
	if e != nil {
		return nil, e
	}
	if err := n.Sys.SetLastKnown(string(rec.State)); err != nil {
		n.Log("claim.replay: p6 last_known_state not updated: %v", err)
	}
	pw := genPassword()
	if e := n.setPassword(pw, ELockIncomplete); e != nil {
		return nil, e
	}
	return cbor.M(1, owner.TagKey, 2, rec.AdvOwnerKey, 3, pw), nil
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
	if nn == nil || !n.KS.CheckMac(proto.ClientChal(nn, h, n.KS.Cert(), owner.Pub), resp) {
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
		if n.takeHelperNonce(h, nonceHelper) && hit != nil {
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
	"silence.enter": "silence/enter", "silence.exit": "silence/exit", "maint.enter": "maint/enter", "maint.exit": "maint/exit"}

var sshLine = regexp.MustCompile(`^ssh-ed25519 [A-Za-z0-9+/=]{1,200}( [ -~]{0,40})?$`)

func (n *Node) ownerOpVerb(verb string, rec *provstore.Record, a cbor.Map) (cbor.Map, *Error) {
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
	want := ownerOpType[verb]
	if verb == "net.apply" && typ == "network/update" {
		return n.netUpdate(rec, body) // version chain, no owner-op (219 §5.3)
	}
	if typ != want {
		return nil, fail(EForbidden, "envelope type %q for %s", typ, verb)
	}
	if rec.State != provstore.Claimed && rec.State != provstore.Member {
		return nil, fail(EForbidden, "no owner")
	}
	signer, e := n.verifyOwnerOp(h, typ, body, ownerPubs(rec))
	if e != nil {
		return nil, e
	}
	// §18.1 (review 4 A/B MAJOR-1): every owner-op verb runs on the record p5 confirms, and its signer must be an owner
	// of THAT record. The overlay can be older than p5 (p5 committed, the overlay write failed): a co-owner removed in
	// p5 still passed the check above and could re-add itself, reset the root password or set SSH keys. Resolved AFTER
	// the owner-op check (§16.4: no p5 mount for anonymous peers). p5 unreadable -> the overlay (as before; a commit
	// is then refused by the generation check in commitTxn).
	if r, e := n.resolve(); e != nil {
		n.Log("%s: %s (on the overlay)", verb, e.Reason)
	} else if r.Generation != rec.Generation {
		if !hasPub(ownerPubs(r), signer) || (r.State != provstore.Claimed && r.State != provstore.Member) {
			return nil, fail(EForbidden, "the signer is not an owner of the current record")
		}
		n.Log("%s: the overlay was stale (generation %d -> %d): rebuilt from p5", verb, rec.Generation, r.Generation)
		rec = r
	}
	switch verb {
	case "net.apply":
		return n.netJoin(rec, body)
	case "network.leave":
		return n.leave(rec)
	case "owner.add":
		return n.ownerAdd(rec, body)
	case "owner.remove":
		return n.ownerRemove(rec, body)
	case "settings.set":
		return n.settingsSet(rec, body)
	case "root_password.reset":
		pw := genPassword()
		// lock failure -> ELockIncomplete (password unchanged); --save failure -> EStorage with root restored
		if e := n.setPassword(pw, EStorage); e != nil {
			return nil, e
		}
		return cbor.M(1, pw), nil
	case "diag.bundle":
		b, err := n.Sys.DiagBundle()
		if err != nil {
			return nil, fail(EApply, "%v", err)
		}
		return cbor.M(1, b), nil
	case "ssh_keys.set":
		return n.sshKeys(rec, body)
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

// persisted: a batman-config-save --save rc after which the identity files (authorized_keys included) are in p5 and
// synced — 0, or 6 (a uci value was not persistable; the identity was still renamed in and synced first,
// batman-config-save:595-617). Any other rc: not known to be persisted (329-sshkeys-cut §3.1).
func persisted(rc int) bool { return rc == 0 || rc == 6 }

// sshKeys (329-sshkeys-cut v5 §3.1): every app-added line in a durable copy of authorized_keys (the overlay file, the
// p5 copy) stays listed in the durable record's SSHKeysAdded at every instant, so the app can always remove it.
// step 1 (only when a recorded key goes away): drop it from the file and --save; step 2: commit the new list; step 3:
// write the new keys and --save. A failure once the file may have changed answers reason 25 ("unknown, may be partly
// applied: send the same set again").
func (n *Node) sshKeys(rec *provstore.Record, body cbor.Map) (cbor.Map, *Error) {
	lines, e := sshArg(body)
	if e != nil {
		return nil, e
	}
	want := map[string]bool{}
	for _, l := range lines {
		want[l] = true
	}
	old := map[string]bool{}
	for _, k := range rec.SSHKeysAdded {
		old[strings.TrimSpace(k)] = true // records written before the trim still match
	}
	cur, err := n.Sys.AuthorizedKeys()
	if err != nil {
		return nil, fail(EApply, "%v", err)
	}
	var ops, keep []string
	for _, k := range cur { // keep every line we did not add ourselves (operator / lab keys)
		switch {
		case !old[k]:
			ops = append(ops, k)
		case want[k]:
			keep = append(keep, k)
		}
	}
	step1 := false
	for k := range old { // decided on the record, never on the file (the p5 copy may still hold a removed key)
		if !want[k] {
			step1 = true
			break
		}
	}
	if step1 {
		if err := n.Sys.SetAuthorizedKeys(append(append([]string(nil), ops...), keep...)); err != nil {
			return nil, fail(EApply, "%v", err) // atomic rename: the file is unchanged
		}
		if rc, out := n.saveRetry(); !persisted(rc) {
			n.Log("ssh_keys.set: --save rc=%d after the removal: %s", rc, lastOf(out))
			return nil, failR(EApply, ReasonSSHUnpersisted, "ssh_keys: removal not persisted (--save rc=%d)", rc)
		}
	}
	next := *rec
	next.Generation++
	next.SSHKeysAdded = lines
	if err := n.commit(&next, "ssh_keys"); err != nil {
		if step1 {
			return nil, failR(EApply, ReasonSSHUnpersisted, "ssh_keys: commit after the removal: %s", err.Reason)
		}
		return nil, err
	}
	if err := n.Sys.SetAuthorizedKeys(append(append([]string(nil), ops...), lines...)); err != nil {
		return nil, failR(EApply, ReasonSSHUnpersisted, "ssh_keys: %v", err)
	}
	if rc, out := n.saveRetry(); !persisted(rc) {
		n.Log("ssh_keys.set: --save rc=%d: %s", rc, lastOf(out))
		return nil, failR(EApply, ReasonSSHUnpersisted, "ssh_keys: not persisted (--save rc=%d)", rc)
	}
	return cbor.M(), nil
}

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

func (n *Node) ownerAdd(rec *provstore.Record, body cbor.Map) (cbor.Map, *Error) {
	pub, enc, e := ownerAddArg(body)
	if e != nil {
		return nil, e
	}
	next := *rec
	next.Owners = append([]provstore.Owner(nil), rec.Owners...)
	tag := rnd(32)
	found := false
	for i, o := range next.Owners {
		if subtle.ConstantTimeCompare(o.Pub, pub) == 1 { // re-add = rotate that owner's tag key (219 §5.3)
			next.Owners[i] = provstore.Owner{Pub: pub, EncPub: enc, TagKey: tag}
			found = true
		}
	}
	if !found {
		if len(next.Owners) >= 4 {
			return nil, fail(EUnsupported, "4 owners")
		}
		next.Owners = append(next.Owners, provstore.Owner{Pub: pub, EncPub: enc, TagKey: tag})
	}
	next.Generation++
	if err := n.commit(&next, "owner.add"); err != nil {
		return nil, err
	}
	return cbor.M(1, tag), nil
}

func (n *Node) ownerRemove(rec *provstore.Record, body cbor.Map) (cbor.Map, *Error) {
	kid, e := bytesArg(body, 1, 32)
	if e != nil {
		return nil, e
	}
	next := *rec
	next.Owners = nil
	for _, o := range rec.Owners {
		s := sha256.Sum256(o.Pub)
		if subtle.ConstantTimeCompare(s[:], kid) != 1 {
			next.Owners = append(next.Owners, o)
		}
	}
	if len(next.Owners) == len(rec.Owners) {
		return nil, fail(EForbidden, "no such owner")
	}
	if len(next.Owners) == 0 {
		return nil, fail(EForbidden, "cannot remove the last owner (reflash to transfer)")
	}
	next.AdvOwnerKey = rnd(32) // rotated on removal (219 §5.3)
	next.Generation++
	if err := n.commit(&next, "owner.remove"); err != nil {
		return nil, err
	}
	n.updOwnerRemoved(kid)
	return cbor.M(), nil
}

// ---- net.apply (§4.4) --------------------------------------------------------------------------------------------------

// netRoot decrypts the stored net_secrets to read net_root (kept inside the helper).
func (n *Node) netRoot(rec *provstore.Record) []byte {
	pt := n.openStoredSecrets(rec.Net.Secrets) // stored: not re-verified (handover, 254-wireless-txn §2)
	if pt == nil {
		return nil
	}
	return secretField(pt, 2)
}

// openSecrets verifies this node's net_secrets and opens it only when it belongs to the net_config being applied: its
// net_id / version (the same payload values decryptSecrets uses as the KDF context) must equal netID / version — else a
// forwarder could pair a new net_config with an older (or another network's) secrets that a removed member knows
// (254-net-update-members.md §2.2-5, F10).
func (n *Node) openSecrets(raw []byte, admins [][]byte, netID []byte, version uint64) cbor.Map {
	x, err := cbor.Decode(raw)
	if err != nil {
		return nil
	}
	s, err := cose.VerifySign1(x, cose.CTSecrets, proto.LabelSecrets, admins)
	if err != nil {
		return nil
	}
	nid, _ := s.Payload.Get(1)
	ver, _ := s.Payload.Get(2)
	nidB, ok1 := nid.([]byte)
	verU, ok2 := ver.(uint64)
	if !ok1 || !ok2 || verU != version || subtle.ConstantTimeCompare(nidB, netID) != 1 {
		return nil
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
	pt := n.openSecrets(p.secRaw, signers, p.netID, p.version)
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

func (n *Node) netJoin(rec *provstore.Record, body cbor.Map) (cbor.Map, *Error) {
	if rec.Net != nil {
		return nil, fail(EStaleVersion, "already in a network: use network/update")
	}
	cfg, _ := body.Get(1)
	sec, _ := body.Get(3)
	// first version: self-signed by its creator; the owner-op (already verified) is the trust anchor (219 §7.1)
	c, err := cose.VerifySign1(cfg, cose.CTNetcfg, proto.LabelNetcfg, n.adminsOf(cfg))
	if err != nil {
		return nil, fail(EBadObject, "net_config v1")
	}
	_ = c
	p, e := n.parseNet(cfg, sec, n.adminsOf(cfg))
	if e != nil {
		return nil, e
	}
	return n.applyNet(rec, p, "network/join")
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

func (n *Node) netUpdate(rec *provstore.Record, body cbor.Map) (cbor.Map, *Error) {
	if rec.Net == nil {
		return nil, fail(EStaleVersion, "no network yet: first version only via network/join")
	}
	// {1: [+ {1: netcfg-sign1, 2: members-sign1, ?3: secrets-sign1}]} (219-protocol.cddl update-step; secrets in the
	// last step only, and required there). A wrong shape is E_BAD_OBJECT, not ESchema: the body comes from any
	// forwarding session, and ESchema would reach the app as E_REJECTED{} plus a provd CRIT line
	// (254-net-update-members.md §2.1)
	chainAny, _ := body.Get(1)
	chain, ok := chainAny.([]any)
	if !ok || len(chain) == 0 {
		return nil, fail(EBadObject, "update shape")
	}
	admins := rec.Admins
	prevX, _ := cbor.Decode(rec.Net.Config)
	// the STORED config is not re-verified (254-wireless-txn §2): after an admin handover it is signed by admins that
	// are no longer in rec.Admins, which made every later update fail (review r5 B MAJOR-3); its OBJECT_HASH is the same
	prevS, err := cose.Sign1Payload(prevX, cose.CTNetcfg, proto.LabelNetcfg)
	if err != nil {
		return nil, fail(EBadObject, "stored net_config")
	}
	storedCC, _ := prevS.Payload.Get(5)
	storedCCS, storedHasCC := storedCC.(string)
	prevHash, prevVer := prevS.ObjectHash, rec.Net.Version
	var last, lastSec any
	var signers [][]byte // the admins the last version (and its secrets) is checked against (§7.1)
	for i, item := range chain {
		step, ok := item.(cbor.Map)
		if !ok {
			return nil, fail(EBadObject, "update shape")
		}
		cfg, hasCfg := step.Get(1)
		members, hasMembers := step.Get(2)
		sec, hasSec := step.Get(3)
		isLast := i == len(chain)-1
		if !hasCfg || !hasMembers || hasSec != isLast {
			return nil, fail(EBadObject, "update shape")
		}
		s, err := cose.VerifySign1(cfg, cose.CTNetcfg, proto.LabelNetcfg, admins) // version v+1 by version v's admins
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
		if subtle.ConstantTimeCompare(nidB, rec.Net.NetID) != 1 {
			return nil, fail(EBadObject, "net_id")
		}
		// the country changes only while not in a network (254-p3-impl D9): every step keeps the stored one
		cc, _ := s.Payload.Get(5)
		ccS, hasCC := cc.(string)
		if !hasCC || !storedHasCC || ccS != storedCCS {
			return nil, failR(EReject, ReasonCountryJoin, "network/update: the country changes only while not in a network")
		}
		// member_list of this version: a consistency check with the CDDL (the node neither stores nor reads it, §2.2-3)
		m, err := cose.VerifySign1(members, cose.CTMembers, proto.LabelMembers, admins)
		if err != nil {
			return nil, fail(EBadObject, "member_list")
		}
		mnid, _ := m.Payload.Get(1)
		mver, _ := m.Payload.Get(2)
		mnidB, _ := mnid.([]byte)
		mverU, ok := mver.(uint64)
		if !ok || mverU != vU || subtle.ConstantTimeCompare(mnidB, rec.Net.NetID) != 1 {
			return nil, fail(EBadObject, "member_list")
		}
		signers = admins
		admins = n.adminsOf(cfg)
		prevHash, prevVer, last, lastSec = s.ObjectHash, vU, cfg, sec
	}
	// the last version's secrets are signed by the admins valid for it (= the previous version's set, §7.1)
	p, e := n.parseNet(last, lastSec, signers)
	if e != nil {
		return nil, e
	}
	return n.applyNet(rec, p, "network/update")
}

// applyNet runs the wireless transaction of a join / update (docs/design/254-wireless-txn.md §3, §4.2): pre-check,
// .txn (the pre-change snapshot) + marker, setkey --no-persist, commit (p5 = the commit point), then save under the
// transaction's token and only then drop .txn. Any failure after the live change -> Finish: the node goes back to the
// previous state (or forward, if the commit landed — decided by p5, not by generations).
func (n *Node) applyNet(rec *provstore.Record, p *parsedNet, verb string) (cbor.Map, *Error) {
	// a radio an operator switched off by hand can neither take the change nor its undo (review r6 A M1)
	if dis, inMark, err := n.Sys.RadioState(); err == nil && dis && !inMark {
		return nil, fail(EApply, "the HaLow radio is switched off on this node")
	}
	// §15.1: when the previous state is the snapshot (not a member), it must be restorable — or the change is refused
	// before anything changes
	if rec.State != provstore.Member {
		k, id, ch, err := n.Sys.CurrentWireless()
		if err != nil {
			return nil, fail(EApply, "current wireless: %v", err)
		}
		if k != placeholderKey {
			if err := n.Sys.CheckRestorable(k, id, ch); err != nil {
				return nil, fail(EApply, "this node's mesh settings were set outside halow-setkey and could not be put back if the change failed — set them with halow-setkey first (%v)", err)
			}
		}
	}
	token := hex.EncodeToString(rnd(16))
	next := *rec
	next.Generation = rec.Generation + 1
	next.State = provstore.Member
	next.RadioManaged = true
	next.Left = false
	next.Admins = p.admins
	next.Net = &provstore.Net{Config: p.cfgRaw, Secrets: p.secRaw, Version: p.version, NetID: p.netID}
	// step 1: marker, .txn with the snapshot of the live wireless (the previous state of a non-member, §2)
	if err := n.Sys.WriteTxnMarker(token); err != nil {
		return nil, fail(EApply, "txn marker: %v", err)
	}
	defer n.Sys.ClearTxnMarker()
	pk, pid, pch, err := n.Sys.CurrentWireless()
	if err != nil {
		return nil, fail(EApply, "current wireless: %v", err)
	}
	dis, _, _ := n.Sys.RadioState()
	if err := provstore.WriteTxn(n.P, token, rec.Generation, next.Generation, verb, pk, pid, pch, dis); err != nil {
		return nil, fail(EApply, "txn: %v", err)
	}
	seam.At(seam.Txn1, n.Log) // marker + .txn written, wireless untouched
	// step 2: the live change
	err = n.Sys.SetKeyNoPersist(p.sae, p.meshID, p.channel)
	n.noteApply(err)
	if err != nil {
		if setkeyRC(err) == 2 { // nothing changed: nothing to undo (review r4 B-M2)
			provstore.RemoveTxn(n.P)
			return nil, fail(EApply, "setkey: %v", err)
		}
		n.finish("after a failed setkey of " + verb)
		return nil, fail(EApply, "setkey: %v", err)
	}
	seam.At(seam.Txn2, n.Log) // wireless changed (not persisted), p5 not yet
	// step 3: commit (p5 prov.meta is the commit point)
	if err := n.commitTxn(&next, token, seam.Txn3); err != nil {
		n.finish("after a failed commit of " + verb)
		return nil, err
	}
	// join: into a network / another one (254-app-team-status T-N12)
	n.peersRecordWritten(rec, &next)
	seam.At(seam.Txn4, n.Log) // committed; .txn and the marker still there, the save not done
	// step 4: save under this transaction's token BEFORE .txn goes (a power loss in between = Finish again)
	if rc, out := n.Sys.SaveTxn(token); rc != 0 && rc != 6 {
		n.Log("%s: save rc=%d (%s) — .txn kept, the next boot finishes it", verb, rc, strings.TrimSpace(out))
	} else {
		provstore.RemoveTxn(n.P)
	}
	n.refreshMeshExpect(&next) // §15.6 (A m4)
	seam.At(seam.Txn5, n.Log)  // everything written, the reply not sent
	return cbor.M(1, p.version), nil
}

// leave (L22, 254-wireless-txn §5): network/leave = forget the network. A wireless transaction: .txn, commit
// (claimed, Left), forget (placeholder, radio blocked), markers, save, drop .txn. A power loss before the commit puts the
// network back (Finish against the member record); after it, Finish forgets.
func (n *Node) leave(rec *provstore.Record) (cbor.Map, *Error) {
	if rec.State != provstore.Member {
		return nil, fail(EForbidden, "not a member")
	}
	token := hex.EncodeToString(rnd(16))
	next := *rec
	next.Generation = rec.Generation + 1
	next.State = provstore.Claimed
	next.Net, next.Members, next.Admins = nil, nil, nil
	next.Left = true
	if err := n.Sys.WriteTxnMarker(token); err != nil {
		return nil, fail(EApply, "txn marker: %v", err)
	}
	defer n.Sys.ClearTxnMarker()
	pk, pid, pch, err := n.Sys.CurrentWireless()
	if err != nil {
		return nil, fail(EApply, "current wireless: %v", err)
	}
	dis, _, _ := n.Sys.RadioState()
	if err := provstore.WriteTxn(n.P, token, rec.Generation, next.Generation, "network/leave", pk, pid, pch, dis); err != nil {
		return nil, fail(EApply, "txn: %v", err)
	}
	if err := n.commitTxn(&next, token, seam.None); err != nil {
		n.finish("after a failed commit of network/leave")
		return nil, err
	}
	n.peersRecordWritten(rec, &next) // out of the network (254-app-team-status T-N12)
	err = n.Sys.ForgetMesh()
	n.noteApply(err)
	if err != nil {
		// committed but not forgotten: .txn stays, the next Finish forgets; the app must not show "left" as complete
		n.Log("network.leave: committed, forgetting the mesh failed: %v", err)
		return nil, fail(EApply, "left the network; the radio still has the old settings — retry")
	}
	if err := n.Sys.RemoveMeshMarkers(); err != nil {
		n.Log("network.leave: mesh markers: %v", err)
	}
	if rc, out := n.Sys.SaveTxn(token); rc != 0 && rc != 6 {
		n.Log("network.leave: save rc=%d (%s) — .txn kept, the next boot finishes it", rc, strings.TrimSpace(out))
	} else {
		provstore.RemoveTxn(n.P)
	}
	n.refreshMeshExpect(&next)
	return cbor.M(), nil
}

func hasPub(set [][]byte, p []byte) bool {
	for _, q := range set {
		if subtle.ConstantTimeCompare(q, p) == 1 {
			return true
		}
	}
	return false
}
