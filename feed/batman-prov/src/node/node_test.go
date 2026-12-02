package node

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"batman-prov/cbor"
	"batman-prov/keystore"
	"batman-prov/proto"
	"batman-prov/provstore"
)

type fakeSys struct {
	// 254-p3-impl §3.3: SetCountry / SetAP calls and their exit codes
	setCountry     []string
	setAP          []string
	setRC          int
	trial, devOpen bool
	keys           []string
	persisted      []uint64
	p5             string // fake p5 meta dir
	locked         string
	saves          int
	now            time.Time
	setkeys        []string
	persistRC      int
	persistLateRC  int // Persist writes p5, then returns this rc (commitTxn reads the generation back)
	// claim-lock fix (§5.3) fault seams
	root       string   // root's live shadow field
	lockErr    error    // ApplyLock fails (doors first, hash last: root unchanged except "" -> "!")
	saveOut    []saveRC // Save results in order (then 0)
	restoreErr error
	restored   []string
	marked     bool
	lastKnown  string
	cryptErr   error
	cryptR     bool // CryptPassword gives a hash R accepts (SL-3 tests)
	lockCalls  []string
	// the txn marker ($RUNDIR/prov-txn): batman-config-save --save waits for it and gives up after 10 s
	txnMarker       bool
	saveUnderMarker int
	// the live mesh wireless + radio (docs/design/254-wireless-txn.md): a model, not a list of calls
	wl            [3]string // key, mesh id, channel; "" key = the default ("oldkey123", "oldmesh", "28")
	radioOff      bool      // uci disabled=1
	inMark        bool      // listed in the keyguard mark (the helper / keyguard blocked it)
	radioErr      error
	setkeyErrs    []error // SetKeyNoPersist results in order (then nil); a failing call leaves wl unchanged
	setkeyHalf    bool    // a failing SetKeyNoPersist still changes wl (rc 3 / unknown outcome)
	forgetErr     error
	forgets       int
	saveTxns      []string // tokens SaveTxn was called with
	saveTxnOut    []saveRC
	saveTxnNoMark int // SaveTxn called without the marker (config-save would refuse: the shipped deadlock)
	meshExpect    string
	p5rc          int        // GetP5 returns this rc (p5 unreadable) when set
	getP5s        int        // GetP5 calls (a p5 mount each)
	setkeyLands   *[3]string // a failing SetKeyNoPersist leaves uci at these values instead of the requested ones
	// 254-wireless-txn §15: the fake follows the scripts — setkey / forget rc 3 means uci WAS changed (only rc 2 means
	// nothing changed); config-save --save --txn refuses unless .txn carries the token; the live radio can lag uci
	txnPath        string // .txn of this rig (SaveTxn checks its token like config-save's txn_seq)
	liveDown       bool   // LiveMeshUp false (the radio is not up on the uci mesh id)
	encryption     string // "" = sae
	markersRemoved int
	restorableErr  error // CheckRestorable forced error

	// 329-sshkeys-cut §8 durability model: keysSynced = the overlay file a power loss keeps (the last synced one),
	// p5keys = p5's identity/dropbear/authorized_keys; both follow keys on a --save that persisted. cut, when set, is
	// called at "set" (after a SetAuthorizedKeys) and "save" (before a Save) and may panic to stop the op there.
	keysSynced, p5keys []string
	cut                func(point string)
	setKeysErr         error
	saveLost           []bool // per Save, in order: true = that --save did not put authorized_keys into p5 nor sync
	loseAfterGen       uint64 // != 0: every Save once p5 holds a generation > this one is lost (keyed on state, not count)
}

type saveRC struct {
	rc  int
	out string
}

func (f *fakeSys) IsTrial() bool { return f.trial }
func (f *fakeSys) Persist(r, m, id, txn string) (int, string) {
	if f.persistRC != 0 {
		return f.persistRC, "fail"
	}
	b, _ := os.ReadFile(m)
	os.MkdirAll(f.p5, 0o700)
	os.WriteFile(filepath.Join(f.p5, "prov.meta"), b, 0o600)
	if rb, err := os.ReadFile(r); err == nil {
		os.WriteFile(filepath.Join(f.p5, "prov.cbor"), rb, 0o600)
	}
	mm, _ := provstore.ParseMeta(b)
	f.persisted = append(f.persisted, mm.Gen)
	if f.persistLateRC != 0 {
		return f.persistLateRC, "late failure"
	}
	return 0, ""
}
func (f *fakeSys) GetP5(dir string) (int, string) {
	f.getP5s++
	if f.p5rc != 0 {
		return f.p5rc, ""
	}
	os.MkdirAll(dir, 0o700)
	b, err := os.ReadFile(filepath.Join(f.p5, "prov.meta"))
	if err != nil {
		return 9, ""
	}
	os.WriteFile(filepath.Join(dir, "prov.meta"), b, 0o600)
	if rb, err := os.ReadFile(filepath.Join(f.p5, "prov.cbor")); err == nil {
		os.WriteFile(filepath.Join(dir, "prov.cbor"), rb, 0o600)
	}
	return 0, ""
}
func (f *fakeSys) Save() (int, string) {
	if f.cut != nil {
		f.cut("save")
	}
	f.saves++
	if f.txnMarker {
		f.saveUnderMarker++
	}
	r := saveRC{}
	if len(f.saveOut) > 0 {
		r = f.saveOut[0]
		f.saveOut = f.saveOut[1:]
	}
	lost := false
	if len(f.saveLost) > 0 {
		lost, f.saveLost = f.saveLost[0], f.saveLost[1:]
	}
	if f.loseAfterGen != 0 && len(f.persisted) > 0 && f.persisted[len(f.persisted)-1] > f.loseAfterGen {
		lost = true
	}
	if !lost {
		f.keysSynced = append([]string(nil), f.keys...)
		f.p5keys = append([]string(nil), f.keys...)
	}
	return r.rc, r.out
}
func (f *fakeSys) CurrentWireless() (string, string, string, error) {
	if f.wl[0] == "" {
		return "oldkey123", "oldmesh", "28", nil
	}
	return f.wl[0], f.wl[1], f.wl[2], nil
}
func (f *fakeSys) SaveTxn(tok string) (int, string) {
	f.saveTxns = append(f.saveTxns, tok)
	if !f.txnMarker {
		f.saveTxnNoMark++
	}
	if f.txnPath != "" {
		b, err := os.ReadFile(f.txnPath)
		if err != nil || !strings.HasPrefix(string(b), tok+" ") {
			return 1, "--txn does not match the live transaction"
		}
	}
	if len(f.saveTxnOut) > 0 {
		r := f.saveTxnOut[0]
		f.saveTxnOut = f.saveTxnOut[1:]
		return r.rc, r.out
	}
	return 0, ""
}
func (f *fakeSys) LiveMeshUp() bool                { return !f.liveDown && !f.radioOff }
func (f *fakeSys) RadioState() (bool, bool, error) { return f.radioOff, f.inMark, f.radioErr }
func (f *fakeSys) SetMeshExpect(me string) error   { f.meshExpect = me; return nil }

// ApplyLock mirrors prov_apply_lock's contract: doors first, the hash last; on any failure (or without a hash) only an
// empty root becomes "!".
func (f *fakeSys) ApplyLock(h string) error {
	f.lockCalls = append(f.lockCalls, h)
	if f.lockErr != nil || h == "" {
		if f.root == "" {
			f.root = "!"
		}
		return f.lockErr
	}
	f.locked, f.root = h, h
	return nil
}
func (f *fakeSys) RestoreRoot(prev string) error {
	if f.restoreErr != nil {
		return f.restoreErr
	}
	if prev == "" {
		prev = "!"
	}
	f.restored = append(f.restored, prev)
	f.root = prev
	return nil
}
func (f *fakeSys) RootField() (string, error)  { return f.root, nil }
func (f *fakeSys) MarkLockIncomplete()         { f.marked = true }
func (f *fakeSys) SetLastKnown(s string) error { f.lastKnown = s; return nil }
func (f *fakeSys) CryptPassword(pw string) (string, error) {
	if f.cryptErr != nil {
		return "", f.cryptErr
	}
	if f.cryptR { // a field R accepts (rstore: the prov-lock.sh rule, 86 characters after the salt)
		return "$6$x$" + pw + strings.Repeat("a", 86-len(pw)), nil
	}
	return "$6$x$" + pw, nil
}
func (f *fakeSys) AuthorizedKeys() ([]string, error)  { return f.keys, nil }
func (f *fakeSys) SetAuthorizedKeys(l []string) error { return f.setAK(l) }
func (f *fakeSys) DevOpen() bool                      { return f.devOpen }
func (f *fakeSys) WriteTxnMarker(string) error        { f.txnMarker = true; return nil }
func (f *fakeSys) ClearTxnMarker()                    { f.txnMarker = false }
func (f *fakeSys) DiagBundle() ([]byte, error)        { return []byte("diag"), nil }
func (f *fakeSys) RemoveMeshMarkers() error           { f.markersRemoved++; return nil }
func (f *fakeSys) Now() time.Time                     { return f.now }

type rig struct {
	t     testing.TB
	n     *Node
	sys   *fakeSys
	ks    *keystore.Keystore
	ksDir string
	owner *ecdsa.PrivateKey
	enc   *ecdsa.PrivateKey
	h     []byte
	id    atomic.Uint64 // calls may run concurrently (TestStatusSingleFlight)
	s4    *s4Side       // claimedRig / rRigClaimed: the R side (setNet commits there)
}

func newRig(t testing.TB, state string) *rig {
	root := t.TempDir()
	p := provstore.Paths{Dir: filepath.Join(root, "prov"), RunDir: filepath.Join(root, "run")}
	os.MkdirAll(p.RunDir, 0o700)
	os.MkdirAll(p.Dir, 0o700)
	if err := keystore.Generate(p.Identity()); err != nil {
		t.Fatal(err)
	}
	ks, err := keystore.Load(p.Identity())
	if err != nil {
		t.Fatal(err)
	}
	provstore.WriteOverlay(p, &provstore.Record{Generation: 1, State: state})
	sys := &fakeSys{p5: filepath.Join(root, "p5"), now: time.Unix(1000, 0), keys: []string{"ssh-ed25519 AAAAlab lab"}, txnPath: p.Txn()}
	o, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	e, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	n := New(p, ks, sys, func(string, ...any) {})
	return &rig{t: t, n: n, sys: sys, ks: ks, ksDir: p.Identity(), owner: o, enc: e, h: make32(7)}
}

func make32(c byte) []byte {
	b := make([]byte, 32)
	for i := range b {
		b[i] = c
	}
	return b
}
func pub(k *ecdsa.PrivateKey) []byte { b, _ := k.PublicKey.Bytes(); return b }

func (r *rig) call(verb string, args cbor.Map) (int, cbor.Map) {
	id := r.id.Add(1)
	// through the wire format, as the socket server does: encode, then strict decode
	raw, err := cbor.Encode(cbor.M(1, verb, 2, id, 3, args))
	if err != nil {
		r.t.Fatal(err)
	}
	dec, err := cbor.Decode(raw)
	if err != nil {
		r.t.Fatal(err)
	}
	resp := r.n.Handle(dec.(cbor.Map))
	c, _ := resp.Get(2)
	res, _ := resp.Get(3)
	return int(c.(uint64)), res.(cbor.Map)
}

func (r *rig) nonce() (node, helper []byte) {
	c, res := r.call("nonce", cbor.M(1, r.h))
	if c != OK {
		r.t.Fatal("nonce")
	}
	a, _ := res.Get(1)
	b, _ := res.Get(2)
	return a.([]byte), b.([]byte)
}

func (r *rig) claimResp(nonceNode []byte, ownerPub []byte) []byte {
	k, _ := os.ReadFile(filepath.Join(r.ksDir, "claim.secret"))
	in, _ := proto.CheckMacInput(k, proto.ClientChal(nonceNode, r.h, r.ks.Cert(), ownerPub), r.ks.SN())
	s := sha256.Sum256(in)
	return s[:]
}

func (r *rig) claim() (int, cbor.Map) {
	nn, _ := r.nonce()
	se, _ := proto.SignES256(r.enc, append([]byte(proto.LabelOwnerEnc), pub(r.enc)...))
	se, _ = proto.SignES256(r.owner, append([]byte(proto.LabelOwnerEnc), pub(r.enc)...))
	return r.call("claim.verify", cbor.M(1, r.h, 2, r.claimResp(nn, pub(r.owner)), 3, pub(r.owner), 4, pub(r.enc), 5, se))
}

func (r *rig) envelope(typ string, body cbor.Map, signer *ecdsa.PrivateKey) []byte {
	_, nh := r.nonce()
	ah, _ := proto.ArgsHash(body)
	in, _ := proto.OwnerOpInput(r.h, nh, typ, ah)
	sig, _ := proto.SignES256(signer, in)
	b := append(cbor.Map(nil), body...)
	b = append(b, cbor.Entry{K: uint64(31), V: cbor.M(1, typ, 2, sig)})
	raw, _ := cbor.Encode(cbor.M(0, []any{uint64(1), uint64(0)}, 1, uint64(9), 2, typ, 3, b))
	return raw
}

func TestTrialBusy(t *testing.T) {
	r, _ := rRig(t)
	r.sys.trial = true
	if c, _ := r.claim(); c != EBusy {
		t.Fatalf("code %d", c)
	}
	if c, _ := r.call("info.state", cbor.M()); c != OK {
		t.Fatal("read-only verbs must still work on a trial")
	}
}

func TestOwnerOpRules(t *testing.T) {
	r := claimedRig(t) // SL-3 S7: claimed on R
	keys := []any{"ssh-ed25519 AAAAC3Nz owner"}
	// valid owner-op
	if c, _ := r.call("ssh_keys.set", cbor.M(1, r.h, 2, r.envelope("ssh_keys/set", cbor.M(1, keys), r.owner))); c != OK {
		t.Fatalf("ssh_keys.set %d", c)
	}
	// signed by someone else
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if c, _ := r.call("ssh_keys.set", cbor.M(1, r.h, 2, r.envelope("ssh_keys/set", cbor.M(1, keys), other))); c != EForbidden {
		t.Fatalf("foreign signer %d", c)
	}
	// envelope type of another verb
	if c, _ := r.call("ssh_keys.set", cbor.M(1, r.h, 2, r.envelope("network/leave", cbor.M(), r.owner))); c != EForbidden {
		t.Fatalf("type mismatch %d", c)
	}
	// a body field added after signing changes args_hash
	raw := r.envelope("ssh_keys/set", cbor.M(1, keys), r.owner)
	x, _ := cbor.Decode(raw)
	env := x.(cbor.Map)
	b, _ := env.Get(3)
	body := append(b.(cbor.Map), cbor.Entry{K: uint64(2), V: true})
	env = append(env.Without(3), cbor.Entry{K: uint64(3), V: body})
	tampered, _ := cbor.Encode(env)
	if c, _ := r.call("ssh_keys.set", cbor.M(1, r.h, 2, tampered)); c != EForbidden {
		t.Fatalf("tampered body %d", c)
	}
	// injection in a key line
	if c, _ := r.call("ssh_keys.set", cbor.M(1, r.h, 2, r.envelope("ssh_keys/set", cbor.M(1, []any{"command=\"x\" ssh-ed25519 AAAA"}), r.owner))); c != ESchema {
		t.Fatalf("injection %d", c)
	}
	// rename refused in P1 (P-U7)
	if c, _ := r.call("settings.set", cbor.M(1, r.h, 2, r.envelope("settings/set", cbor.M("hostname", "x"), r.owner))); c != EUnsupported {
		t.Fatalf("hostname %d", c)
	}
	// nonce_helper is one-time: replaying a consumed envelope fails
	raw = r.envelope("root_password/reset", cbor.M(), r.owner)
	if c, _ := r.call("root_password.reset", cbor.M(1, r.h, 2, raw)); c != OK {
		t.Fatal("reset")
	}
	if c, _ := r.call("root_password.reset", cbor.M(1, r.h, 2, raw)); c != EForbidden {
		t.Fatal("replayed owner-op accepted")
	}
}

func TestNoForbiddenVerbs(t *testing.T) {
	r, _ := rRig(t)
	for _, v := range []string{"keystore.ecdh", "persist", "keystore.sign", "reset", "factory_reset"} {
		if c, _ := r.call(v, cbor.M()); c != ESchema {
			t.Fatalf("%s: code %d", v, c)
		}
	}
	if c, _ := r.call("info.state", cbor.M(9, true)); c != ESchema {
		t.Fatal("extra arg accepted")
	}
}

func (f *fakeSys) SetCountry(cc string) int { f.setCountry = append(f.setCountry, cc); return f.setRC }
func (f *fakeSys) SetAP(ssid, pass string) int {
	f.setAP = append(f.setAP, ssid+"|"+pass)
	return f.setRC
}

// setAK: the fake's SetAuthorizedKeys (329-sshkeys-cut §8): an injected write error leaves the file unchanged (atomic
// rename); then the cut point "set"
func (f *fakeSys) setAK(l []string) error {
	if f.setKeysErr != nil {
		return f.setKeysErr
	}
	f.keys = l
	if f.cut != nil {
		f.cut("set")
	}
	return nil
}
