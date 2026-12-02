package node

// SL-3 S4 (docs/design/255-sl3-write-side.md §3, §4, §7): the remaining verbs on R. On a #255 helper with a claimed
// R every state-changing verb commits a generation (or is a close kept unpersisted, C3); nothing of the v1 path runs
// (no overlay record, no --save, no setkey, no .txn).
//   - opens that reboot (join, settings.set, silence.exit): C4 plan, commit with last_op pending, reboot, reply
//     {op, reboot_in_s, expected_down_s}; C9: the same request while pending is answered from the first (N62)
//   - opens that do not reboot (owner.add, ssh_keys.set additions): commit, then §7 runtime access files
//   - closes (leave, silence.enter, owner.remove, ssh key removal, root reset, claim.replay): runtime first, then R;
//     the reply carries persisted (key 7); p5 read-only → persisted=false, the close holds (C3, I1, N52)
//   - root reset twice is not deduplicated (N60); key removal / owner removal / password reset end root's dropbear
//     sessions (N63's helper half); silence.enter replies before the radios go down (I12); join → leave keeps cfg's
//     non-member country / channel and boots valid (N70); OTA trial refuses a close (N53, offline half)
// Written before the code.

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"batman-prov/cbor"
	"batman-prov/ckeys"
	"batman-prov/proto"
	"batman-prov/provstore"
	"batman-prov/rstore"
	"batman-prov/rwrite"
)

var s4Boots atomic.Int32

const s4Lab = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAILab lab"

type s4Side struct {
	root     string
	ro       bool
	boot     string
	planErr  error
	reboots  atomic.Int32
	mu       sync.Mutex
	store    *rwrite.Store
	accRoot  []string
	accKeys  [][]string
	accErr   error
	ends     int
	radios   []bool // RadioDown(all) calls
	later    []func()
	advStart []byte
}

// rRigClaimed: a #255 node whose R holds a claimed generation (owner r.owner), verdict valid.
func rRigClaimed(t *testing.T) (*rig, *s4Side) {
	t.Helper()
	r := newRig(t, provstore.Claimed)
	r.sys.cryptR = true
	r.n.R2Verdict = func() string { return "valid" }
	s := &s4Side{root: t.TempDir(), boot: sl3Boot, advStart: make32(5)}
	v2 := filepath.Join(s.root, "v2")
	os.MkdirAll(filepath.Join(v2, "identity"), 0o700)
	body := "batman-r 1\nfactory 0\n"
	os.WriteFile(filepath.Join(v2, "HEAD"), []byte(body+"sum "+sum16(body)+"\n"), 0o600)
	rec := provstore.Record{State: provstore.Claimed, RadioManaged: true, ClaimedCounter: 1, AdvOwnerKey: s.advStart,
		Owners: []provstore.Owner{{Pub: pub(r.owner), EncPub: pub(r.enc), TagKey: make32(3)}}}
	enc, err := rec.Encode()
	if err != nil {
		t.Fatal(err)
	}
	base, _ := rstore.HeadBase(s.root)
	if _, err := rstore.Commit(s.root, base, &rstore.Auth{Record: enc, Root: "!", SSHKeys: []string{s4Lab}},
		&rstore.Cfg{Country: "US", Channel: "28"}); err != nil {
		t.Fatal(err)
	}
	if err := rstore.EnsureIdentity(s.root, r.ks.DeviceID()); err != nil {
		t.Fatal(err)
	}
	r.n.SetR(RSource{
		Plan: func(a *rstore.Auth, c *rstore.Cfg) error { return s.planErr },
		Seed: func() (*rstore.Cfg, []string, error) { return nil, nil, errors.New("no seed after the claim") },
		Access: func(root string, keys []string) error {
			s.accRoot = append(s.accRoot, root)
			s.accKeys = append(s.accKeys, append([]string(nil), keys...))
			return s.accErr
		},
		EndRootSessions: func() (int, error) { s.ends++; return 1, nil },
		RadioDown:       func(all bool) error { s.radios = append(s.radios, all); return nil },
		AfterReply:      func(f func()) { s.later = append(s.later, f) },
	})
	s.reopen(t, r)
	r.s4 = s
	return r, s
}

// reopen: a helper (re)start on boot s.boot — the store re-reads HEAD and RUNDIR.
func (s *s4Side) reopen(t *testing.T, r *rig) {
	t.Helper()
	if s.store != nil {
		s.store.Stop()
	}
	never := make(chan time.Time)
	st, err := rwrite.Open(rwrite.Env{
		Root: s.root, RunDir: r.n.P.RunDir,
		Lock: func() (func(), error) { s.mu.Lock(); return s.mu.Unlock, nil },
		MountRW: func() (func(), error) {
			if s.ro {
				return nil, errors.New("p5 read-only")
			}
			return func() {}, nil
		},
		BootID:     func() string { return s.boot },
		Trial:      func() bool { return r.sys.trial },
		OTAArmed:   func() bool { return false },
		ApplyClose: ApplyClose,
		Reboot:     func() error { s.reboots.Add(1); return nil },
		After:      func(time.Duration) <-chan time.Time { return never },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Stop)
	s.store = st
	r.n.SetRStore(st)
}

// rebooted: the scheduled reboot happened (a new boot id, a fresh RUNDIR).
func (s *s4Side) rebooted(t *testing.T, r *rig) {
	t.Helper()
	s.boot = fmt.Sprintf("2b6c1c9e-1f3a-4c55-9d8e-%012d", s4Boots.Add(1))
	os.Remove(filepath.Join(r.n.P.RunDir, "unpersisted.cbor"))
	s.reopen(t, r)
}

func (s *s4Side) head(t *testing.T) (string, *rstore.Auth, *rstore.Cfg, *provstore.Record) {
	t.Helper()
	b, a, c, err := rstore.ReadHead(s.root)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := provstore.Decode(a.Record)
	if err != nil {
		t.Fatal(err)
	}
	return b, a, c, rec
}

func (s *s4Side) effective(t *testing.T) (*rstore.Auth, *provstore.Record) {
	t.Helper()
	a, _ := s.store.Effective()
	rec, err := provstore.Decode(a.Record)
	if err != nil {
		t.Fatal(err)
	}
	return a, rec
}

func val(m cbor.Map, k uint64) any { v, _ := m.Get(k); return v }

// op sends an owner-op verb signed by signer.
func (r *rig) op(verb, typ string, body cbor.Map, signer *ecdsa.PrivateKey) (int, cbor.Map) {
	return r.call(verb, cbor.M(1, r.h, 2, r.envelope(typ, body, signer)))
}

func noV1S4(t *testing.T, r *rig) {
	t.Helper()
	if len(r.sys.persisted) != 0 || r.sys.saves != 0 || len(r.sys.setkeys) != 0 || r.sys.forgets != 0 ||
		len(r.sys.saveTxns) != 0 || len(r.sys.setCountry) != 0 || len(r.sys.setAP) != 0 || r.sys.locked != "" {
		t.Fatalf("v1 path ran: persisted %d saves %d setkeys %v forgets %d saveTxns %v country %v ap %v locked %q",
			len(r.sys.persisted), r.sys.saves, r.sys.setkeys, r.sys.forgets, r.sys.saveTxns, r.sys.setCountry, r.sys.setAP, r.sys.locked)
	}
	if _, err := os.Stat(r.n.P.Txn()); err == nil {
		t.Fatal("a v1 .txn was written")
	}
}

func joinBody(v *netv) cbor.Map { return cbor.M(1, v.cfg, 3, v.secrets) }

func (s *s4Side) waitReboots(t *testing.T, n int32) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for s.reboots.Load() < n && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := s.reboots.Load(); got != n {
		t.Fatalf("reboots %d (want %d)", got, n)
	}
}

func TestS4JoinCommitsR(t *testing.T) {
	r, s := rRigClaimed(t)
	v := r.v1Net()
	c, res := r.op("net.apply", "network/join", joinBody(v), r.owner)
	if c != OK {
		t.Fatalf("join code %d", c)
	}
	wantOp, _ := proto.ArgsHash(joinBody(v))
	if val(res, 1) != uint64(1) || !bytes.Equal(val(res, 4).([]byte), wantOp) || val(res, 6) != uint64(150) || val(res, 5) == nil {
		t.Fatalf("reply %v", res)
	}
	_, a, cf, rec := s.head(t)
	if rec.State != provstore.Member || rec.Net == nil || rec.Net.Version != 1 || len(rec.Admins) != 1 || rec.Left ||
		len(rec.Owners) != 1 {
		t.Fatalf("record %+v", rec)
	}
	if a.Mesh == nil || a.Mesh.Key != "sae-v1-pass" || a.Mesh.ID != "m1" || a.Mesh.Channel != "28" {
		t.Fatalf("mesh %+v", a.Mesh)
	}
	if lo := a.LastOp; lo == nil || lo.Kind != "join" || lo.Result != "pending" || !bytes.Equal(lo.Op, wantOp) ||
		lo.CommitBootID != sl3Boot || len(lo.SignerHash) != 32 {
		t.Fatalf("last_op %+v", a.LastOp)
	}
	if cf.Country != "US" || cf.Channel != "28" { // joining does not write cfg (§2)
		t.Fatalf("cfg %+v", cf)
	}
	s.waitReboots(t, 1)
	if r.sys.lastKnown != provstore.Member {
		t.Fatalf("p6 last_known_state %q", r.sys.lastKnown)
	}
	noV1S4(t, r)
}

// C9 / N62: the same join while it waits for its reboot is answered from the first (one commit, one reboot); an
// unauthorized copy gets no state; another join is EBusy.
func TestS4JoinResendC9(t *testing.T) {
	r, s := rRigClaimed(t)
	v := r.v1Net()
	if c, _ := r.op("net.apply", "network/join", joinBody(v), r.owner); c != OK {
		t.Fatalf("join %d", c)
	}
	s.waitReboots(t, 1)
	base, _, _, _ := s.head(t)
	c, res := r.op("net.apply", "network/join", joinBody(v), r.owner)
	wantOp, _ := proto.ArgsHash(joinBody(v))
	if c != OK || !bytes.Equal(val(res, 4).([]byte), wantOp) || val(res, 6) != uint64(150) {
		t.Fatalf("resend: %d %v", c, res)
	}
	if b2, _, _, _ := s.head(t); b2 != base {
		t.Fatalf("the resend committed: %q -> %q", base, b2)
	}
	time.Sleep(20 * time.Millisecond)
	if s.reboots.Load() != 1 {
		t.Fatalf("the resend scheduled another reboot: %d", s.reboots.Load())
	}
	if c, res := r.op("net.apply", "network/join", joinBody(v), newKey()); c != EForbidden || val(res, 4) != nil {
		t.Fatalf("unauthorized resend: %d %v", c, res)
	}
	if c, _ := r.op("net.apply", "network/join", joinBody(r.v1Net()), r.owner); c != EBusy {
		t.Fatalf("another join while pending: %d", c)
	}
}

func TestS4JoinWhileMemberAndUpdateNotYet(t *testing.T) {
	r, s := rRigClaimed(t)
	if c, _ := r.op("net.apply", "network/join", joinBody(r.v1Net()), r.owner); c != OK {
		t.Fatal("join")
	}
	s.rebooted(t, r)
	if c, _ := r.op("net.apply", "network/join", joinBody(r.v1Net()), r.owner); c != EStaleVersion {
		t.Fatalf("join while a member: %d", c)
	}
	if c := r.applyUpdateBody(cbor.M(1, []any{})); c != EBadObject { // S5: network/update is on R (an empty chain)
		t.Fatalf("network/update on R, empty chain: %d", c)
	}
	noV1S4(t, r)
}

// N70: claim → join → leave → the generation still plans and boots valid with cfg's non-member country / channel.
func TestS4LeaveKeepsCfgN70(t *testing.T) {
	r, s := rRigClaimed(t)
	if c, _ := r.op("network.leave", "network/leave", cbor.M(), r.owner); c != EForbidden {
		t.Fatalf("leave while not a member: %d", c)
	}
	if c, _ := r.op("net.apply", "network/join", joinBody(r.v1Net()), r.owner); c != OK {
		t.Fatal("join")
	}
	s.rebooted(t, r)
	c, res := r.op("network.leave", "network/leave", cbor.M(), r.owner)
	if c != OK || val(res, 7) != true {
		t.Fatalf("leave: %d %v", c, res)
	}
	_, a, cf, rec := s.head(t)
	if rec.State != provstore.Claimed || !rec.Left || rec.Net != nil || rec.Admins != nil || a.Mesh != nil || a.Pending != nil {
		t.Fatalf("after leave: record %+v mesh %+v", rec, a.Mesh)
	}
	if cf.Country != "US" || cf.Channel != "28" {
		t.Fatalf("cfg %+v", cf)
	}
	if len(s.radios) != 1 || s.radios[0] {
		t.Fatalf("radio: %v (want the mesh radio down)", s.radios)
	}
	if r.sys.lastKnown != provstore.Claimed {
		t.Fatalf("p6 %q", r.sys.lastKnown)
	}
	if v := rstore.Stage1(s.root, func() (string, error) { return r.ks.DeviceID(), nil }); v.Code != rstore.Valid {
		t.Fatalf("stage 1 after leave: %+v", v)
	}
	if _, err := ckeys.Compute(rstore.Valid, a, cf, ckeys.Rom{}); err != nil {
		t.Fatalf("the left generation does not compute: %v", err)
	}
	noV1S4(t, r)
}

func TestS4LeaveReadOnlyP5(t *testing.T) {
	r, s := rRigClaimed(t)
	if c, _ := r.op("net.apply", "network/join", joinBody(r.v1Net()), r.owner); c != OK {
		t.Fatal("join")
	}
	s.rebooted(t, r)
	base, _, _, _ := s.head(t)
	s.ro = true
	c, res := r.op("network.leave", "network/leave", cbor.M(), r.owner)
	if c != OK || val(res, 7) != false {
		t.Fatalf("leave on a read-only p5: %d %v", c, res)
	}
	if b2, _, _, _ := s.head(t); b2 != base {
		t.Fatal("R changed on a read-only p5")
	}
	if _, rec := s.effective(t); rec.State != provstore.Claimed || rec.Net != nil {
		t.Fatalf("effective record %+v", rec)
	}
	if len(s.radios) != 1 {
		t.Fatal("the radio was not taken down")
	}
}

// I1 + §7 + N52 (offline): add → commit + authorized_keys; remove on a read-only p5 → gone at once and after a helper
// respawn, R unchanged; then add another → R has neither the removed one nor loses the new one.
func TestS4SSHKeys(t *testing.T) {
	r, s := rRigClaimed(t)
	const kA = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAa a@phone"
	const kB = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBb b@phone"
	c, res := r.op("ssh_keys.set", "ssh_keys/set", cbor.M(1, []any{kA}), r.owner)
	if c != OK || val(res, 7) != true {
		t.Fatalf("add: %d %v", c, res)
	}
	_, a, _, rec := s.head(t)
	if strings.Join(a.SSHKeys, "|") != s4Lab+"|"+kA || strings.Join(rec.SSHKeysAdded, "|") != kA || a.LastOp != nil {
		t.Fatalf("R keys %v added %v last_op %+v", a.SSHKeys, rec.SSHKeysAdded, a.LastOp)
	}
	if len(s.accKeys) != 1 || strings.Join(s.accKeys[0], "|") != s4Lab+"|"+kA || s.accRoot[0] != "!" {
		t.Fatalf("runtime access %v %v", s.accRoot, s.accKeys)
	}
	if s.reboots.Load() != 0 {
		t.Fatal("an ssh key addition rebooted")
	}
	s.ro = true
	base, _, _, _ := s.head(t)
	c, res = r.op("ssh_keys.set", "ssh_keys/set", cbor.M(1, []any{}), r.owner)
	if c != OK || val(res, 7) != false {
		t.Fatalf("remove on a read-only p5: %d %v", c, res)
	}
	if last := s.accKeys[len(s.accKeys)-1]; strings.Join(last, "|") != s4Lab {
		t.Fatalf("runtime authorized_keys after the removal: %v", last)
	}
	if s.ends != 1 {
		t.Fatalf("root sessions ended %d times", s.ends)
	}
	if b2, _, _, _ := s.head(t); b2 != base {
		t.Fatal("R changed on a read-only p5")
	}
	s.reopen(t, r) // helper respawn, same boot (N52)
	if ea, _ := s.effective(t); strings.Join(ea.SSHKeys, "|") != s4Lab {
		t.Fatalf("after a respawn the removed key is back: %v", ea.SSHKeys)
	}
	s.ro = false
	if c, _ := r.op("ssh_keys.set", "ssh_keys/set", cbor.M(1, []any{kB}), r.owner); c != OK {
		t.Fatalf("add B: %d", c)
	}
	_, a, _, rec = s.head(t)
	if strings.Join(a.SSHKeys, "|") != s4Lab+"|"+kB || strings.Join(rec.SSHKeysAdded, "|") != kB {
		t.Fatalf("I1: R keys %v added %v", a.SSHKeys, rec.SSHKeysAdded)
	}
	if c, _ := r.op("ssh_keys.set", "ssh_keys/set", cbor.M(1, []any{"ssh-rsa AAAA x"}), r.owner); c != ESchema {
		t.Fatalf("a non-ed25519 line: %d", c)
	}
	noV1S4(t, r)
}

// N60: two resets, two commits, two passwords; R holds the hash of the last one; root sessions end each time.
func TestS4RootResetTwice(t *testing.T) {
	r, s := rRigClaimed(t)
	var pws []string
	for i := 0; i < 2; i++ {
		c, res := r.op("root_password.reset", "root_password/reset", cbor.M(), r.owner)
		pw, _ := val(res, 1).(string)
		if c != OK || len(pw) != 24 || val(res, 7) != true {
			t.Fatalf("reset %d: %d %v", i, c, res)
		}
		pws = append(pws, pw)
		_, a, _, _ := s.head(t)
		if want, _ := r.sys.CryptPassword(pw); a.Root != want || s.accRoot[len(s.accRoot)-1] != want {
			t.Fatalf("reset %d: R / runtime root is not the hash handed out", i)
		}
	}
	if pws[0] == pws[1] || s.ends != 2 {
		t.Fatalf("passwords %v, root sessions ended %d times", pws, s.ends)
	}
	if b, _, _, _ := s.head(t); !strings.HasPrefix(b, "gen 3 ") {
		t.Fatalf("HEAD %q (want gen 3: two commits)", b)
	}
	noV1S4(t, r)
}

func TestS4RootResetReadOnlyAndAccessFailure(t *testing.T) {
	r, s := rRigClaimed(t)
	s.ro = true
	c, res := r.op("root_password.reset", "root_password/reset", cbor.M(), r.owner)
	pw, _ := val(res, 1).(string)
	if c != OK || pw == "" || val(res, 7) != false {
		t.Fatalf("read-only reset: %d %v", c, res)
	}
	if want, _ := r.sys.CryptPassword(pw); s.accRoot[0] != want {
		t.Fatal("runtime root is not the new hash")
	}
	// committed, the shadow write failed: the password is still handed out (§4)
	s.ro = false
	s.accErr = errors.New("shadow: no space")
	c, res = r.op("root_password.reset", "root_password/reset", cbor.M(), r.owner)
	if pw, _ := val(res, 1).(string); c != OK || pw == "" || val(res, 7) != true {
		t.Fatalf("reset with a failed shadow write: %d %v", c, res)
	}
}

// I12 + N53 (offline): silence.enter commits EMCON, replies, and only then takes every radio down; in an OTA trial it
// is EBusy and touches nothing.
func TestS4SilenceEnter(t *testing.T) {
	r, s := rRigClaimed(t)
	r.sys.trial = true
	if c, _ := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); c != EBusy || len(s.later) != 0 || len(s.radios) != 0 {
		t.Fatalf("silence in a trial: %d later %d radios %v", c, len(s.later), s.radios)
	}
	r.sys.trial = false
	c, res := r.op("silence.enter", "silence/enter", cbor.M(), r.owner)
	if c != OK || val(res, 7) != true {
		t.Fatalf("silence: %d %v", c, res)
	}
	if _, a, _, _ := s.head(t); !a.EMCON {
		t.Fatal("R has no EMCON")
	}
	if len(s.radios) != 0 || len(s.later) != 1 {
		t.Fatalf("the radios went down before the reply: %v (later %d)", s.radios, len(s.later))
	}
	s.later[0]()
	if len(s.radios) != 1 || !s.radios[0] {
		t.Fatalf("after the reply: radios %v (want all down)", s.radios)
	}
	if s.reboots.Load() != 0 {
		t.Fatal("silence.enter rebooted")
	}
	noV1S4(t, r)
}

func TestS4SilenceExit(t *testing.T) {
	r, s := rRigClaimed(t)
	if c, _ := r.op("silence.exit", "silence/exit", cbor.M(), r.owner); c != EState {
		t.Fatalf("exit while not silenced: %d", c)
	}
	if c, _ := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); c != OK {
		t.Fatal("enter")
	}
	c, res := r.op("silence.exit", "silence/exit", cbor.M(), r.owner)
	if c != OK || val(res, 6) != uint64(150) {
		t.Fatalf("exit: %d %v", c, res)
	}
	_, a, _, _ := s.head(t)
	if a.EMCON || a.LastOp == nil || a.LastOp.Kind != "silence-exit" || a.LastOp.Result != "pending" {
		t.Fatalf("EMCON %v last_op %+v", a.EMCON, a.LastOp)
	}
	s.waitReboots(t, 1)
}

func TestS4SettingsSet(t *testing.T) {
	r, s := rRigClaimed(t)
	if c, _ := r.op("settings.set", "settings/set", cbor.M(20, cbor.M(1, "ssid", 2, "short")), r.owner); c != EInput {
		t.Fatalf("a short AP passphrase: %d", c)
	}
	c, res := r.op("settings.set", "settings/set", cbor.M(20, cbor.M(1, "batman-ap", 2, "correct-horse-battery")), r.owner)
	if c != OK || val(res, 6) != uint64(150) {
		t.Fatalf("AP: %d %v", c, res)
	}
	_, a, cf, _ := s.head(t)
	if cf.AP == nil || cf.AP.SSID != "batman-ap" || cf.AP.Encryption != "psk2" || a.APKey != "correct-horse-battery" ||
		a.LastOp == nil || a.LastOp.Kind != "settings" {
		t.Fatalf("cfg %+v ap key set %v last_op %+v", cf.AP, a.APKey != "", a.LastOp)
	}
	s.waitReboots(t, 1)
	s.rebooted(t, r)
	if c, _ := r.op("settings.set", "settings/set", cbor.M(2, "TW"), r.owner); c != OK {
		t.Fatalf("country: %d", c)
	}
	if _, _, cf, _ := s.head(t); cf.Country != "TW" || cf.AP == nil {
		t.Fatalf("cfg after the country: %+v", cf)
	}
	s.rebooted(t, r)
	if c, _ := r.op("net.apply", "network/join", joinBody(r.v1Net()), r.owner); c != OK {
		t.Fatal("join")
	}
	s.rebooted(t, r)
	if c, _ := r.op("settings.set", "settings/set", cbor.M(2, "JP"), r.owner); c != EReject {
		t.Fatalf("country while a member: %d", c)
	}
	noV1S4(t, r)
}

// C4 on S4 opens: a generation that does not plan is not committed.
func TestS4PlanFailure(t *testing.T) {
	r, s := rRigClaimed(t)
	base, _, _, _ := s.head(t)
	s.planErr = errors.New("a member node without a mesh interface")
	if c, _ := r.op("net.apply", "network/join", joinBody(r.v1Net()), r.owner); c != EState {
		t.Fatalf("join with a plan failure: %d", c)
	}
	if b2, _, _, _ := s.head(t); b2 != base || s.reboots.Load() != 0 {
		t.Fatal("R changed")
	}
}

func TestS4Owners(t *testing.T) {
	r, s := rRigClaimed(t)
	k2, e2 := newKey(), newKey()
	se, _ := proto.SignES256(k2, append([]byte(proto.LabelOwnerEnc), pub(e2)...))
	c, res := r.op("owner.add", "owner/add", cbor.M(1, pub(k2), 2, pub(e2), 3, se), r.owner)
	if c != OK || len(val(res, 1).([]byte)) != 32 {
		t.Fatalf("owner.add: %d %v", c, res)
	}
	if _, _, _, rec := s.head(t); len(rec.Owners) != 2 || s.reboots.Load() != 0 {
		t.Fatalf("owners %d", len(rec.Owners))
	}
	// the new owner can act
	if c, _ := r.op("ssh_keys.set", "ssh_keys/set", cbor.M(1, []any{}), k2); c != OK {
		t.Fatalf("the added owner: %d", c)
	}
	kid := sha256.Sum256(pub(k2))
	// read-only p5: removed at once (the removed owner is refused), R unchanged, the advertising key not rotated
	s.ro = true
	c, res = r.op("owner.remove", "owner/remove", cbor.M(1, kid[:]), r.owner)
	if c != OK || val(res, 7) != false {
		t.Fatalf("owner.remove read-only: %d %v", c, res)
	}
	if c, _ := r.op("ssh_keys.set", "ssh_keys/set", cbor.M(1, []any{}), k2); c != EForbidden {
		t.Fatalf("the removed owner (unpersisted): %d", c)
	}
	if _, _, _, rec := s.head(t); len(rec.Owners) != 2 {
		t.Fatal("R changed on a read-only p5")
	}
	s.ro = false
	s.reopen(t, r)
	// the retry (after a respawn, p5 writable): writes the held removal (found on 47ee: it used to be refused)
	c, res = r.op("owner.remove", "owner/remove", cbor.M(1, kid[:]), r.owner)
	if c != OK || val(res, 7) != true {
		t.Fatalf("retried removal of the same owner: %d %v", c, res)
	}
	if _, _, _, rec := s.head(t); len(rec.Owners) != 1 {
		t.Fatalf("R after the retry: %d owners", len(rec.Owners))
	}
	// with p5 writable: add again, remove → committed, advertising key rotated, root sessions ended
	se, _ = proto.SignES256(k2, append([]byte(proto.LabelOwnerEnc), pub(e2)...))
	if c, _ := r.op("owner.add", "owner/add", cbor.M(1, pub(k2), 2, pub(e2), 3, se), r.owner); c != OK {
		t.Fatal("re-add")
	}
	ends := s.ends
	c, res = r.op("owner.remove", "owner/remove", cbor.M(1, kid[:]), r.owner)
	if c != OK || val(res, 7) != true || s.ends != ends+1 {
		t.Fatalf("owner.remove: %d %v ends %d", c, res, s.ends)
	}
	_, _, _, rec := s.head(t)
	if len(rec.Owners) != 1 || bytes.Equal(rec.AdvOwnerKey, s.advStart) || len(rec.AdvOwnerKey) != 32 {
		t.Fatalf("owners %d adv rotated %v", len(rec.Owners), !bytes.Equal(rec.AdvOwnerKey, s.advStart))
	}
	last := sha256.Sum256(pub(r.owner))
	if c, _ := r.op("owner.remove", "owner/remove", cbor.M(1, last[:]), r.owner); c != EForbidden {
		t.Fatalf("removing the last owner: %d", c)
	}
	noV1S4(t, r)
}

func (r *rig) replayBy(signer *ecdsa.PrivateKey) (int, cbor.Map) {
	nn, nh := r.nonce()
	body := cbor.M(1, r.claimResp(nn, pub(r.owner)))
	ah, _ := proto.ArgsHash(body)
	in, _ := proto.OwnerOpInput(r.h, nh, "claim/replay", ah)
	sig, _ := proto.SignES256(signer, in)
	b := append(cbor.Map(nil), body...)
	b = append(b, cbor.Entry{K: uint64(31), V: cbor.M(1, "claim/replay", 2, sig)})
	raw, _ := cbor.Encode(cbor.M(0, []any{uint64(1), uint64(0)}, 1, uint64(9), 2, "claim/replay", 3, b))
	return r.call("claim.replay", cbor.M(1, r.h, 2, raw))
}

func TestS4ClaimReplay(t *testing.T) {
	r, s := rRigClaimed(t)
	if c, _ := r.replayBy(newKey()); c != EForbidden {
		t.Fatalf("replay by another key: %d", c)
	}
	c, res := r.replayBy(r.owner)
	pw, _ := val(res, 3).(string)
	if c != OK || pw == "" || !bytes.Equal(val(res, 1).([]byte), make32(3)) || val(res, 7) != true {
		t.Fatalf("replay: %d %v", c, res)
	}
	_, a, _, _ := s.head(t)
	if want, _ := r.sys.CryptPassword(pw); a.Root != want || s.ends != 1 {
		t.Fatalf("R root is not the hash handed out (ends %d)", s.ends)
	}
	noV1S4(t, r)
}

// ApplyClose: every close kind, idempotent (re-applied over R at every read of the effective state), unknown refused.
func TestApplyCloseKinds(t *testing.T) {
	o1, o2 := pub(newKey()), pub(newKey())
	rec := provstore.Record{State: provstore.Member, RadioManaged: true,
		Owners: []provstore.Owner{{Pub: o1, EncPub: o1, TagKey: make32(1)}, {Pub: o2, EncPub: o2, TagKey: make32(2)}},
		Net:    &provstore.Net{Config: []byte{1}, Secrets: []byte{2}, Version: 1, NetID: make32(4)[:16]}, Admins: [][]byte{o1},
		SSHKeysAdded: []string{"k1", "k2"}}
	enc, err := rec.Encode()
	if err != nil {
		t.Fatal(err)
	}
	a := &rstore.Auth{Record: enc, Root: "!", SSHKeys: []string{"lab", "k1", "k2"}, Mesh: &rstore.Mesh{Key: "x", ID: "m", Channel: "1"},
		Pending: &rstore.Pending{}}
	kid := sha256.Sum256(o2)
	list, _ := cbor.Encode([]any{"k2"})
	for _, cl := range []rwrite.Close{{Kind: "leave"}, {Kind: "silence"}, {Kind: "owner-remove", Arg: kid[:]},
		{Kind: "ssh-remove", Arg: list}, {Kind: "root", Arg: []byte("$6$x")}} {
		for i := 0; i < 2; i++ {
			if err := ApplyClose(a, cl); err != nil {
				t.Fatalf("%s (%d): %v", cl.Kind, i, err)
			}
		}
	}
	got, _ := provstore.Decode(a.Record)
	if got.State != provstore.Claimed || !got.Left || got.Net != nil || a.Mesh != nil || a.Pending != nil || !a.EMCON ||
		len(got.Owners) != 1 || strings.Join(a.SSHKeys, ",") != "lab,k1" || strings.Join(got.SSHKeysAdded, ",") != "k1" ||
		a.Root != "$6$x" {
		t.Fatalf("after the closes: %+v auth %+v", got, a)
	}
	if err := ApplyClose(a, rwrite.Close{Kind: "owner-add"}); err == nil {
		t.Fatal("an unknown close kind applied")
	}
}
