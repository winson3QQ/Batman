package node

// SL-3 S6 (docs/design/255-sl3-write-side.md §9, §10, §12.2; v20 state-layout s6-maint-study.md G2–G9): maintenance
// mode and the root channel.
//   - maint.enter (owner-op): verdict valid, not an OTA trial, no last_op pending (EBusy), not silenced (EReject 28),
//     batman-slot power-ok (EReject 27); R gets last_maint {enter, request, signer} (p5 read-only → EStorage, not
//     entered); RUNDIR maint (0600) holds it for this boot. Entering again restarts the timer.
//   - only in maintenance mode: update.prepare, update.apply, bulk.open (else EReject 26). prepare / apply (owner-signed)
//     restart the 24 h; bulk.open does not, neither does provd's upload (N65)
//   - the end: maint.exit (EState when off), 24 h after the last owner-signed OTA request (MaintTick), the opener
//     removed; each stops a worker / pending / window not yet applied (G3) and commits last_maint {exit, how, signer}
//   - update.apply commits last_maint {exit, ota-reboot} before its reboot
//   - the RUNDIR file survives a helper restart; a bad one (mode, symlink, other boot, garbage) is off (G5)
//   - ota-gate (root channel, §9): ok only on R, verdict valid, in maintenance mode, no last_op pending, not silenced;
//     it never waits on n.mu (I7); the root handler answers only {1: "ota-gate"} — anything else closes (N38, G8: no
//     get-verdict)
//   - status: the owner sees key 12 {1: on, 2: left_s, 3: signer_hash} and 13 last_maint; a member neither
// Written before the code.

import (
	"bytes"
	"crypto/ecdsa"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"batman-prov/cbor"
	"batman-prov/proto"
	"batman-prov/release"
)

type s6Ctl struct {
	up       uint64
	powerErr error
	powers   int
}

func s6Rig(t *testing.T) (*rig, *s4Side, *s6Ctl) {
	t.Helper()
	r, s := rRigClaimed(t)
	c := &s6Ctl{up: 1000}
	r.n.r.PowerOK = func() error { c.powers++; return c.powerErr }
	r.n.r.Uptime = func() uint64 { return c.up }
	r.n.r.Boot = func() string { return s.boot }
	return r, s, c
}

func (r *rig) enter(signer *ecdsa.PrivateKey) (int, cbor.Map) {
	return r.op("maint.enter", "maint/enter", cbor.M(), signer)
}
func (r *rig) maintExit() (int, cbor.Map) { return r.op("maint.exit", "maint/exit", cbor.M(), r.owner) }

func wantLastMaint(t *testing.T, s *s4Side, ev, how string, sh []byte) {
	t.Helper()
	_, a, _, _ := s.head(t)
	m := a.LastMaint
	if m == nil || m.Event != ev || m.How != how || !bytes.Equal(m.SignerHash, sh) {
		t.Fatalf("last_maint %+v, want {%s %s %x}", m, ev, how, sh)
	}
}

func gateOK(t *testing.T, r *rig, want bool, why string) {
	t.Helper()
	ok, reason := r.n.OTAGate()
	if ok != want || (!want && !strings.Contains(reason, why)) {
		t.Fatalf("ota-gate %v (%s), want %v (%s)", ok, reason, want, why)
	}
}

// maintForget: what a helper restart leaves — nothing in memory, only the RUNDIR file.
func (r *rig) maintForget() {
	r.n.maintMu.Lock()
	r.n.maint, r.n.maintLoaded = nil, false
	r.n.maintMu.Unlock()
}

func TestS6Enter(t *testing.T) {
	r, s, c := s6Rig(t)
	gateOK(t, r, false, "maintenance")
	code, m := r.enter(r.owner)
	if code != OK || val(m, 1) != uint64(86400) {
		t.Fatalf("enter: %d %v", code, m)
	}
	wantLastMaint(t, s, "enter", "request", shOf(r.owner))
	fi, err := os.Lstat(filepath.Join(r.n.P.RunDir, "maint"))
	if err != nil || fi.Mode().Perm() != 0o600 || !fi.Mode().IsRegular() {
		t.Fatalf("RUNDIR maint: %v %v", fi, err)
	}
	if c.powers != 1 {
		t.Fatalf("power-ok ran %d times", c.powers)
	}
	gateOK(t, r, true, "")
	c.up += 80000
	if code, m := r.enter(r.owner); code != OK || val(m, 1) != uint64(86400) {
		t.Fatalf("enter again: %d %v", code, m)
	}
	c.up += 80000 // 160000 s after the first enter, 80000 after the second
	gateOK(t, r, true, "")
	noV1S4(t, r)
}

func TestS6EnterRefused(t *testing.T) {
	r, s, c := s6Rig(t)
	c.powerErr = errors.New("under-voltage now")
	if code, m := r.enter(r.owner); code != EReject || reasonOf(m) != 27 {
		t.Fatalf("power not ok: %d %v", code, m)
	}
	c.powerErr = nil
	s.ro = true
	if code, _ := r.enter(r.owner); code != EStorage {
		t.Fatalf("p5 read-only: %d", code)
	}
	if _, a, _, _ := s.head(t); a.LastMaint != nil {
		t.Fatal("last_maint written by a refused enter")
	}
	if _, err := os.Lstat(filepath.Join(r.n.P.RunDir, "maint")); err == nil {
		t.Fatal("RUNDIR maint left by a refused enter")
	}
	gateOK(t, r, false, "maintenance")
	s.ro = false
	r.sys.trial = true
	if code, _ := r.enter(r.owner); code != EBusy {
		t.Fatalf("OTA trial: %d", code)
	}
	r.sys.trial = false
	r.n.R2Verdict = func() string { return "f5" }
	if code, _ := r.enter(r.owner); code != EState {
		t.Fatalf("verdict f5: %d", code)
	}
	r.n.R2Verdict = func() string { return "valid" }
	if code, _ := r.enter(newKey()); code != EForbidden {
		t.Fatalf("not an owner: %d", code)
	}
	if code, _ := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); code != OK {
		t.Fatal(code)
	}
	if code, m := r.enter(r.owner); code != EReject || reasonOf(m) != 28 {
		t.Fatalf("silenced: %d %v", code, m)
	}
	r2, _, _ := s6Rig(t)
	if code, _ := r2.op("net.apply", "network/join", joinBody(r2.v1Net()), r2.owner); code != OK {
		t.Fatal(code)
	}
	if code, _ := r2.enter(r2.owner); code != EBusy {
		t.Fatalf("last_op pending: %d", code)
	}
}

var otaVerbs = []struct {
	verb, typ string
	body      cbor.Map
}{
	{"update.prepare", "update/prepare", cbor.M(1, make32(1))},
	{"update.apply", "update/apply", cbor.M(1, make32(1))},
	{"bulk.open", "bulk/open", cbor.M(1, uint64(0), 2, make32(1))},
}

func TestS6OTAVerbsOnlyInMaintenance(t *testing.T) {
	r, _, _ := s6Rig(t)
	for _, v := range otaVerbs {
		if code, m := r.op(v.verb, v.typ, v.body, r.owner); code != EReject || reasonOf(m) != 26 {
			t.Fatalf("%s outside maintenance mode: %d %v", v.verb, code, m)
		}
	}
	if code, _ := r.enter(r.owner); code != OK {
		t.Fatal(code)
	}
	for _, v := range otaVerbs {
		if code, m := r.op(v.verb, v.typ, v.body, r.owner); code == EReject && reasonOf(m) == 26 {
			t.Fatalf("%s in maintenance mode still refused for it", v.verb)
		}
	}
	if code, _ := r.op("update.prepare", "update/prepare", cbor.M(1, make32(1)), newKey()); code != EForbidden {
		t.Fatalf("a stranger's prepare in maintenance mode: %d", code)
	}
}

// N65: 24 h after the last owner-signed OTA request; bulk.open (and provd's upload) do not count
func TestS6Timer(t *testing.T) {
	r, s, c := s6Rig(t)
	if code, _ := r.enter(r.owner); code != OK {
		t.Fatal(code)
	}
	c.up = 1000 + 86399
	r.n.MaintTick()
	gateOK(t, r, true, "")
	r.op("update.prepare", "update/prepare", cbor.M(1, make32(1)), r.owner)
	c.up += 86399
	gateOK(t, r, true, "")
	r.op("bulk.open", "bulk/open", cbor.M(1, uint64(0), 2, make32(1)), r.owner)
	c.up++
	gateOK(t, r, false, "maintenance") // lazily, before the tick
	r.n.MaintTick()
	wantLastMaint(t, s, "exit", "timeout", nil)
	if _, err := os.Lstat(filepath.Join(r.n.P.RunDir, "maint")); err == nil {
		t.Fatal("RUNDIR maint kept after the timeout")
	}
	if code, m := r.op("update.apply", "update/apply", cbor.M(1, make32(1)), r.owner); code != EReject || reasonOf(m) != 26 {
		t.Fatalf("apply after the timeout: %d %v", code, m)
	}
	r.n.MaintTick() // nothing more to end
	wantLastMaint(t, s, "exit", "timeout", nil)
}

// G3: the end of maintenance mode stops what is not applied yet; an applied update is left alone (it reboots)
func TestS6EndStopsTheUpdate(t *testing.T) {
	r, s, _ := s6Rig(t)
	w := newWorkRig(t, defaultPayload())
	r.n.SetUpdateSource(w.f, w.fs)
	u := r.n.upd
	if code, _ := r.enter(r.owner); code != OK {
		t.Fatal(code)
	}
	cancel := make(chan struct{})
	u.pend = &pending{R: &release.Release{SumsSha: w.sumSha, Version: testRel}, Owner: ownerID(pub(r.owner)), BootID: w.f.boot, Expiry: w.f.up + 600}
	u.window = &window{Owner: ownerID(pub(r.owner)), Expiry: w.f.up + 600}
	u.working, u.cancel = true, cancel
	if code, _ := r.maintExit(); code != OK {
		t.Fatal(code)
	}
	select {
	case <-cancel:
	default:
		t.Fatal("the worker was not stopped")
	}
	if u.pend != nil || u.window != nil {
		t.Fatalf("pending %v window %v survived the end", u.pend != nil, u.window != nil)
	}
	wantLastMaint(t, s, "exit", "request", shOf(r.owner))
	if code, _ := r.maintExit(); code != EState {
		t.Fatalf("exit when off: %d", code)
	}
	u.working, u.cancel = false, nil
	if code, _ := r.enter(r.owner); code != OK {
		t.Fatal(code)
	}
	u.pend = &pending{R: &release.Release{SumsSha: w.sumSha, Version: testRel}, Owner: ownerID(pub(r.owner)), BootID: w.f.boot, Expiry: w.f.up + 600}
	if err := u.writeUL(&updateLast{Sha: w.sumSha, ApplyBootID: w.f.boot}); err != nil {
		t.Fatal(err)
	}
	if code, _ := r.maintExit(); code != OK {
		t.Fatal(code)
	}
	if u.pend == nil {
		t.Fatal("an applied update dropped at the end of maintenance mode")
	}
}

func (r *rig) addOwner(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	b, be := newKey(), newKey()
	se, _ := proto.SignES256(b, append([]byte(proto.LabelOwnerEnc), pub(be)...))
	if code, _ := r.op("owner.add", "owner/add", cbor.M(1, pub(b), 2, pub(be), 3, se), r.owner); code != OK {
		t.Fatalf("owner.add: %d", code)
	}
	return b
}

func (r *rig) removeOwner(t *testing.T, k *ecdsa.PrivateKey) {
	t.Helper()
	if code, _ := r.op("owner.remove", "owner/remove", cbor.M(1, shOf(k)), r.owner); code != OK {
		t.Fatalf("owner.remove: %d", code)
	}
}

func TestS6OpenerRemoved(t *testing.T) {
	r, s, _ := s6Rig(t)
	b := r.addOwner(t)
	if code, _ := r.enter(b); code != OK {
		t.Fatal(code)
	}
	r.removeOwner(t, b)
	gateOK(t, r, false, "maintenance")
	wantLastMaint(t, s, "exit", "owner-removed", shOf(r.owner))
	if code, _ := r.enter(r.owner); code != OK {
		t.Fatal(code)
	}
	c := r.addOwner(t)
	r.removeOwner(t, c)
	gateOK(t, r, true, "")
	wantLastMaint(t, s, "enter", "request", shOf(r.owner))
}

// G5
func TestS6RundirFile(t *testing.T) {
	r, s, _ := s6Rig(t)
	if code, _ := r.enter(r.owner); code != OK {
		t.Fatal(code)
	}
	f := filepath.Join(r.n.P.RunDir, "maint")
	good, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	r.maintForget()
	gateOK(t, r, true, "") // a helper restart: read back
	for _, bad := range []struct {
		name string
		set  func()
	}{
		{"mode 0644", func() { os.WriteFile(f, good, 0o600); os.Chmod(f, 0o644) }},
		{"symlink", func() {
			os.Remove(f)
			o := filepath.Join(r.n.P.RunDir, "maint.real")
			os.WriteFile(o, good, 0o600)
			os.Symlink(o, f)
		}},
		{"garbage", func() { os.Remove(f); os.WriteFile(f, []byte{0xff, 0x00, 'j'}, 0o600) }},
		{"other boot", func() {
			os.Remove(f)
			os.WriteFile(f, good, 0o600)
			s.boot = "2b6c1c9e-1f3a-4c55-9d8e-999999999999"
		}},
	} {
		bad.set()
		r.maintForget()
		gateOK(t, r, false, "maintenance")
		if code, m := r.op("update.prepare", "update/prepare", cbor.M(1, make32(1)), r.owner); code != EReject || reasonOf(m) != 26 {
			t.Fatalf("%s: prepare %d %v", bad.name, code, m)
		}
	}
}

func TestS6OTAGate(t *testing.T) {
	r, s, _ := s6Rig(t)
	if code, _ := r.enter(r.owner); code != OK {
		t.Fatal(code)
	}
	gateOK(t, r, true, "")
	r.n.R2Verdict = func() string { return "f5" }
	gateOK(t, r, false, "verdict")
	r.n.R2Verdict = func() string { return "valid" }
	st := s.store
	r.n.SetRStore(nil)
	gateOK(t, r, false, "R")
	r.n.SetRStore(st)
	gateOK(t, r, true, "")
	if code, _ := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); code != OK {
		t.Fatal(code)
	}
	gateOK(t, r, false, "silenced")

	r2, _, _ := s6Rig(t)
	if code, _ := r2.enter(r2.owner); code != OK {
		t.Fatal(code)
	}
	if code, _ := r2.op("net.apply", "network/join", joinBody(r2.v1Net()), r2.owner); code != OK {
		t.Fatal(code)
	}
	gateOK(t, r2, false, "pending")

	r3 := newRig(t, "claimed") // a node without R (v1 helper): never
	if ok, _ := r3.n.OTAGate(); ok {
		t.Fatal("ota-gate open without R")
	}
}

// I7: ota-gate is answered while a verb holds n.mu (update.apply runs batman-slot arm under it)
func TestS6OTAGateNeverWaitsOnTheNodeMutex(t *testing.T) {
	r, _, _ := s6Rig(t)
	if code, _ := r.enter(r.owner); code != OK {
		t.Fatal(code)
	}
	r.n.mu.Lock()
	defer r.n.mu.Unlock()
	done := make(chan bool, 1)
	go func() { ok, _ := r.n.OTAGate(); done <- ok }()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("refused")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ota-gate waited on n.mu")
	}
}

// §9, N38, G8
func TestS6RootHandler(t *testing.T) {
	r, _, _ := s6Rig(t)
	h := r.n.RootHandler()
	m := h(wire(t, cbor.M(1, "ota-gate")))
	if _, isBool := val(m, 1).(bool); !isBool {
		t.Fatalf("ota-gate reply %v", m)
	}
	if s, _ := val(m, 2).(string); !strings.Contains(s, "maintenance") {
		t.Fatalf("reason %v", m)
	}
	for _, req := range []cbor.Map{cbor.M(1, "get-verdict"), cbor.M(1, "ota-gate", 2, "x"), cbor.M(), cbor.M(1, uint64(1))} {
		if out := h(wire(t, req)); out != nil {
			t.Fatalf("%v answered %v (want the connection closed)", req, out)
		}
	}
}

func TestS6Status(t *testing.T) {
	r, _, _ := s6Rig(t)
	f := &fakeStatus{js: []byte(`{}`), inline: true}
	r.n.SetStatusSource(f.src())
	r.n.status.runAsync = func(fn func()) { fn() }
	now := time.Unix(1000, 0)
	r.n.clock = func() time.Time { now = now.Add(2 * time.Second); return now }
	m := statusCall(t, r, true)
	if mm, _ := val(m, 12).(cbor.Map); val(mm, 1) != false {
		t.Fatalf("owner, off: key 12 %v", val(m, 12))
	}
	if _, ok := m.Get(uint64(13)); ok {
		t.Fatal("last_maint shown with none")
	}
	if code, _ := r.enter(r.owner); code != OK {
		t.Fatal(code)
	}
	m = statusCall(t, r, true)
	mm, _ := val(m, 12).(cbor.Map)
	lmm, _ := val(m, 13).(cbor.Map)
	sh, _ := val(mm, 3).([]byte)
	lsh, _ := val(lmm, 3).([]byte)
	if val(mm, 1) != true || val(mm, 2) != uint64(86400) || !bytes.Equal(sh, shOf(r.owner)) ||
		val(lmm, 1) != "enter" || val(lmm, 2) != "request" || !bytes.Equal(lsh, shOf(r.owner)) {
		t.Fatalf("owner: 12 %v 13 %v", mm, lmm)
	}
	m = statusCall(t, r, false)
	if _, ok := m.Get(uint64(12)); ok {
		t.Fatal("a member sees maintenance mode")
	}
	if _, ok := m.Get(uint64(13)); ok {
		t.Fatal("a member sees last_maint")
	}
}

// the whole owner path in maintenance mode: update.apply commits {exit, ota-reboot} before its reboot
func TestS6ApplyAuditsTheOTAReboot(t *testing.T) {
	r, s, _ := s6Rig(t)
	w := newWorkRig(t, defaultPayload())
	w.owner = pub(r.owner)
	r.n.SetUpdateSource(w.f, w.fs)
	old := rebootDelay
	rebootDelay = time.Millisecond
	defer func() { rebootDelay = old }()
	clk := time.Unix(1_000_000, 0)
	r.n.clock = func() time.Time { return clk }
	if code, _ := r.enter(r.owner); code != OK {
		t.Fatal(code)
	}
	if ok, reason, _, e := check(t, r.n, &clk, w.mf, string(ownerID(w.owner))); e != nil || !ok {
		t.Fatalf("check: %v %d %v", ok, reason, e)
	}
	r.n.upd.updMu.Lock()
	r.n.upd.window = &window{Owner: ownerID(w.owner), Expiry: w.f.up + 900}
	r.n.upd.updMu.Unlock()
	if err := os.WriteFile(filepath.Join(w.fs.bulk, "payload"), w.tgz, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, m := r.op("update.prepare", "update/prepare", cbor.M(1, w.sumSha), r.owner); code != OK {
		t.Fatalf("prepare: %d %v", code, m)
	}
	for i := 0; i < 500 && r.n.upd.isWorking(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if code, m := r.op("update.apply", "update/apply", cbor.M(1, w.sumSha), r.owner); code != OK {
		t.Fatalf("apply: %d %v", code, m)
	}
	wantLastMaint(t, s, "exit", "ota-reboot", shOf(r.owner))
	for i := 0; i < 200; i++ {
		w.fs.mu.Lock()
		n := w.fs.reboots
		w.fs.mu.Unlock()
		if n == 1 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("no reboot")
}

// batman-slot's own refusals (§9 ota-gate rc 19, power-ok rc 20) reach the app as reasons 26 / 27, and an arm it
// refused is not disarmed (the flag was never set: an operator's own arm stays)
func TestS6SlotRefusals(t *testing.T) {
	for rc, want := range map[int]uint64{19: 26, 20: 27} {
		if r, busy := slotReason(rc); r != want || busy {
			t.Fatalf("rc %d → reason %d busy %v, want %d", rc, r, busy, want)
		}
		r, s, _ := s6Rig(t)
		w := newWorkRig(t, defaultPayload())
		w.owner = pub(r.owner)
		r.n.SetUpdateSource(w.f, w.fs)
		clk := time.Unix(1_000_000, 0)
		r.n.clock = func() time.Time { return clk }
		if code, _ := r.enter(r.owner); code != OK {
			t.Fatal(code)
		}
		if ok, reason, _, e := check(t, r.n, &clk, w.mf, string(ownerID(w.owner))); e != nil || !ok {
			t.Fatalf("check: %v %d %v", ok, reason, e)
		}
		r.n.upd.updMu.Lock()
		r.n.upd.window = &window{Owner: ownerID(w.owner), Expiry: w.f.up + 900}
		r.n.upd.updMu.Unlock()
		os.WriteFile(filepath.Join(w.fs.bulk, "payload"), w.tgz, 0o600)
		if code, m := r.op("update.prepare", "update/prepare", cbor.M(1, w.sumSha), r.owner); code != OK {
			t.Fatalf("prepare: %d %v", code, m)
		}
		for i := 0; i < 500 && r.n.upd.isWorking(); i++ {
			time.Sleep(10 * time.Millisecond)
		}
		w.f.rc["arm"] = rc
		if code, m := r.op("update.apply", "update/apply", cbor.M(1, w.sumSha), r.owner); code != EReject || reasonOf(m) != want {
			t.Fatalf("arm rc %d: %d %v", rc, code, m)
		}
		for _, c := range w.f.calls {
			if strings.HasPrefix(c, "disarm") {
				t.Fatalf("arm rc %d was disarmed: %v", rc, w.f.calls)
			}
		}
		wantLastMaint(t, s, "enter", "request", shOf(r.owner))
	}
}
