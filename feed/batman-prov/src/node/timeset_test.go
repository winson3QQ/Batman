package node

// #174 time/set (docs/design/174-rtc-boot-design-v5.md D5, D7; trace 174-rtc-trace.md S5-S7, F3-F6, I7, I10, X2, X8):
// the helper's owner-op that gives the node the phone's time. Everything the verb touches outside the helper is an
// injected TimeOps function, so these tests see the order of the steps and what each refusal leaves untouched.
// Written before the code: on main 85981b4d time.set is an unknown verb -> every test FAILs (does not compile:
// TimeOps / RSource.Time do not exist).

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"batman-prov/cbor"
)

const tsBuild = int64(1765324800) // 2025-12-10, the test image's build time
const tsCeil = int64(4102444800)  // 2100-01-01

// tsFake records every outside step in order and answers from its fields.
type tsFake struct {
	steps      []string
	lockErr    error
	src, rtc   string // V8
	ntp        string // RUNDIR/ntp
	haveRTC    bool
	rtcTime    time.Time
	rtcOK      bool // ReadRTC succeeds
	rebindOK   bool
	writeErr   error
	clock      time.Time
	floorOK    bool
	marker, p6 bool
	ntpOffOK   bool
	setV8OK    bool
	logOK      bool
	setClockTo time.Time
	rtcWritten time.Time
	v8Rtc      string
	fd         *os.File
}

func (f *tsFake) step(s string) { f.steps = append(f.steps, s) }

func (f *tsFake) ops(t *testing.T) *TimeOps {
	fd, err := os.CreateTemp(t.TempDir(), "time.lock")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fd.Close() })
	f.fd = fd
	return &TimeOps{
		Lock: func() (func(), *os.File, error) {
			f.step("lock")
			if f.lockErr != nil {
				return nil, nil, f.lockErr
			}
			return func() { f.step("unlock") }, fd, nil
		},
		Bounds:  func() (int64, int64) { return tsBuild, tsCeil },
		V8:      func() (string, string) { return f.src, f.rtc },
		NTP:     func() string { return f.ntp },
		HaveRTC: func() bool { return f.haveRTC },
		ReadRTC: func() (time.Time, bool) { f.step("read-rtc"); return f.rtcTime, f.rtcOK },
		Rebind: func() bool {
			f.step("rebind")
			if f.rebindOK {
				f.haveRTC = true
			}
			return f.rebindOK
		},
		WriteRTC: func(x time.Time) error {
			f.step("write-rtc")
			if f.writeErr == nil {
				f.rtcWritten = x
			}
			return f.writeErr
		},
		SetClock:   func(x time.Time) error { f.step("set-clock"); f.setClockTo = x; return nil },
		Clock:      func() time.Time { return f.clock },
		SaveFloor:  func() bool { f.step("save-floor"); return f.floorOK },
		Marker:     func() (bool, bool) { return f.marker, f.p6 },
		MakeMarker: func() error { f.step("make-marker"); f.marker = true; return nil },
		NTPOff: func(l *os.File) bool {
			f.step("ntp-off")
			if l != fd {
				t.Errorf("ntp-off got fd %v, want the lock fd", l)
			}
			if f.ntpOffOK {
				f.ntp = "off"
			}
			return f.ntpOffOK
		},
		SetV8: func(l *os.File, rtc string) bool {
			f.step("set-v8 " + rtc)
			if l != fd {
				t.Errorf("set-v8 got fd %v, want the lock fd", l)
			}
			f.v8Rtc = rtc
			return f.setV8OK
		},
		Log: func(line string) bool { f.step("log " + strings.Fields(line)[0]); return f.logOK },
	}
}

// tsRig: a claimed R node whose clock reads 1790000000 and whose RTC is valid; time.set wired to f.
func tsRig(t *testing.T) (*rig, *tsFake) {
	t.Helper()
	r, _ := rRigClaimed(t)
	f := &tsFake{src: "rtc", rtc: "ok", ntp: "on", haveRTC: true, rtcOK: true, floorOK: true, p6: true,
		ntpOffOK: true, setV8OK: true, logOK: true, rebindOK: true,
		clock: time.Unix(1790000000, 0), rtcTime: time.Unix(1790000000, 0)}
	r.n.r.Time = f.ops(t)
	return r, f
}

func (r *rig) timeSet(ms uint64) (int, cbor.Map) { // the owner signs {1: ms}
	return r.op("time.set", "time/set", cbor.M(1, ms), r.owner)
}

func tsReply(t *testing.T, m cbor.Map) []any {
	t.Helper()
	out := make([]any, 0, 7)
	for k := uint64(1); k <= 7; k++ {
		v, ok := m.Get(k)
		if !ok {
			t.Fatalf("reply key %d missing: %v", k, m)
		}
		out = append(out, v)
	}
	return out
}

// F4: the verb is in every table (same check as reset_test.go R1).
func TestTimeSetTables(t *testing.T) {
	if !stateChanging["time.set"] || !rVerbs["time.set"] || ownerOpType["time.set"] != "time/set" {
		t.Fatalf("time.set: stateChanging %v rVerbs %v ownerOpType %q", stateChanging["time.set"], rVerbs["time.set"], ownerOpType["time.set"])
	}
}

// S5 / I7: an accepted set, in order: lock, requested, RTC, clock, floor, marker + ntp-off, V8, result, unlock.
func TestTimeSetAccepted(t *testing.T) {
	r, f := tsRig(t)
	f.src, f.clock = "build", time.Unix(1765324800, 0)
	code, m := r.timeSet(1800000000000)
	if code != OK {
		t.Fatalf("time.set: %d %v", code, m)
	}
	want := []string{"lock", "read-rtc", "log requested", "write-rtc", "set-clock", "save-floor", "make-marker",
		"ntp-off", "set-v8 ok", "log result", "unlock"}
	if !reflect.DeepEqual(f.steps, want) {
		t.Fatalf("steps\n got %v\nwant %v", f.steps, want)
	}
	got := tsReply(t, m)
	wantR := []any{true, "build", int64(1800000000000 - 1765324800000), "ok", true, true, "persisted"}
	if !reflect.DeepEqual(got, wantR) {
		t.Fatalf("reply %v, want %v", got, wantR)
	}
	if !f.rtcWritten.Equal(time.Unix(1800000000, 0)) || !f.setClockTo.Equal(time.Unix(1800000000, 0)) {
		t.Fatalf("rtc %v clock %v", f.rtcWritten, f.setClockTo)
	}
}

// D5 step 3: the time is compensated by the monotonic time since the nonce was issued (Sys.Now advances 3 s).
func TestTimeSetCompensation(t *testing.T) {
	r, f := tsRig(t)
	raw := r.envelope("time/set", cbor.M(1, uint64(1800000000000)), r.owner) // the nonce is issued here
	r.sys.now = r.sys.now.Add(3 * time.Second)
	if code, m := r.call("time.set", cbor.M(1, r.h, 2, raw)); code != OK {
		t.Fatalf("time.set: %d %v", code, m)
	}
	if !f.setClockTo.Equal(time.Unix(1800000003, 0)) {
		t.Fatalf("clock set to %v, want 1800000003 (3 s after the nonce)", f.setClockTo.Unix())
	}
}

// F3: [BUILD, CEIL) — earlier than the build or at/after the ceiling is refused and nothing is touched.
func TestTimeSetRange(t *testing.T) {
	for _, ms := range []uint64{uint64(tsBuild-1) * 1000, uint64(tsCeil) * 1000} {
		r, f := tsRig(t)
		code, _ := r.timeSet(ms)
		if code == OK {
			t.Fatalf("%d accepted", ms)
		}
		for _, s := range f.steps {
			if s != "lock" && s != "unlock" && s != "read-rtc" {
				t.Fatalf("%d refused but ran %v", ms, f.steps)
			}
		}
	}
}

// S7: idempotent only when the clock and the RTC are within 2 s, V8 rtc ok and NTP already off.
func TestTimeSetIdempotent(t *testing.T) {
	r, f := tsRig(t)
	f.ntp, f.marker = "off", true
	code, m := r.timeSet(1790000001000)
	if code != OK || val(m, 1) != false {
		t.Fatalf("idempotent: %d %v", code, m)
	}
	for _, s := range f.steps {
		if strings.HasPrefix(s, "log") || s == "write-rtc" || s == "set-clock" || s == "save-floor" {
			t.Fatalf("idempotent set wrote: %v", f.steps)
		}
	}
	// the RTC drifted 5 s: not idempotent, written
	r2, f2 := tsRig(t)
	f2.ntp, f2.marker, f2.rtcTime = "off", true, time.Unix(1789999995, 0)
	if code, m := r2.timeSet(1790000001000); code != OK || val(m, 1) != true {
		t.Fatalf("drifted RTC: %d %v", code, m)
	}
	// NTP still on: not idempotent (turns NTP off)
	r3, f3 := tsRig(t)
	f3.marker = true
	if code, m := r3.timeSet(1790000001000); code != OK || val(m, 1) != true || val(m, 7) != "persisted" {
		t.Fatalf("ntp on: %d %v", code, m)
	}
}

// F5: the lock is not obtained -> EBusy, nothing written.
func TestTimeSetLockBusy(t *testing.T) {
	r, f := tsRig(t)
	f.lockErr = os.ErrDeadlineExceeded
	if code, _ := r.timeSet(1800000000000); code != EBusy {
		t.Fatalf("code %d, want EBusy", code)
	}
	if !reflect.DeepEqual(f.steps, []string{"lock"}) {
		t.Fatalf("steps %v", f.steps)
	}
}

// S6: the RTC write fails -> the clock is still set, rtc=failed carried to V8 and the reply.
func TestTimeSetRTCWriteFails(t *testing.T) {
	r, f := tsRig(t)
	f.writeErr = os.ErrDeadlineExceeded
	code, m := r.timeSet(1800000000000)
	if code != OK || val(m, 4) != "failed" || f.v8Rtc != "failed" || !f.setClockTo.Equal(time.Unix(1800000000, 0)) {
		t.Fatalf("%d %v v8 %q clock %v", code, m, f.v8Rtc, f.setClockTo)
	}
}

// D5 step 6: probe-failed -> rebind first (the old clock was read before it); rebind fails -> probe-failed; no RTC -> none.
func TestTimeSetRebindAndNone(t *testing.T) {
	r, f := tsRig(t)
	f.rtc, f.haveRTC = "probe-failed", false
	if code, m := r.timeSet(1800000000000); code != OK || val(m, 4) != "ok" {
		t.Fatalf("rebind ok: %d %v", code, m)
	}
	if i, j := idx(f.steps, "rebind"), idx(f.steps, "write-rtc"); i < 0 || j < i {
		t.Fatalf("steps %v", f.steps)
	}
	r2, f2 := tsRig(t)
	f2.rtc, f2.haveRTC, f2.rebindOK = "probe-failed", false, false
	if code, m := r2.timeSet(1800000000000); code != OK || val(m, 4) != "probe-failed" || idx(f2.steps, "write-rtc") >= 0 {
		t.Fatalf("rebind fails: %d %v %v", code, m, f2.steps)
	}
	r3, f3 := tsRig(t)
	f3.rtc, f3.haveRTC = "none", false
	f3.rebindOK = false
	if code, m := r3.timeSet(1800000000000); code != OK || val(m, 4) != "none" {
		t.Fatalf("no rtc: %d %v", code, m)
	}
}

// F6 / X8: p6 not mounted -> the time is still set (fail-open, R41): logged=false, floor_saved=false, ntp runtime.
func TestTimeSetP6Missing(t *testing.T) {
	r, f := tsRig(t)
	f.p6, f.logOK, f.floorOK = false, false, false
	code, m := r.timeSet(1800000000000)
	if code != OK || val(m, 5) != false || val(m, 6) != false || val(m, 7) != "runtime" || idx(f.steps, "make-marker") >= 0 {
		t.Fatalf("%d %v %v", code, m, f.steps)
	}
}

// D5 step 9: the marker is there but NTP is still on (an earlier ntp-off was cut) -> ntp-off again; ntp-off fails -> failed.
func TestTimeSetNTPOffRedoneAndFailed(t *testing.T) {
	r, f := tsRig(t)
	f.marker = true
	if code, m := r.timeSet(1800000000000); code != OK || val(m, 7) != "persisted" || idx(f.steps, "make-marker") >= 0 || idx(f.steps, "ntp-off") < 0 {
		t.Fatalf("%d %v %v", code, m, f.steps)
	}
	r2, f2 := tsRig(t)
	f2.ntpOffOK = false
	if code, m := r2.timeSet(1800000000000); code != OK || val(m, 7) != "failed" {
		t.Fatalf("%d %v", code, m)
	}
}

// F3 / X2: refused before anything outside the helper runs.
func TestTimeSetRefused(t *testing.T) {
	r, f := tsRig(t)
	if code, _ := r.op("time.set", "maint/enter", cbor.M(1, uint64(1800000000000)), r.owner); code != EForbidden {
		t.Fatalf("wrong envelope type: %d", code)
	}
	if code, _ := r.timeSet(1800000000000); code != OK {
		t.Fatalf("first: %d", code)
	}
	f.steps = nil
	other := newKey()
	if code, _ := r.op("time.set", "time/set", cbor.M(1, uint64(1800000000000)), other); code != EForbidden {
		t.Fatalf("not an owner: %d", code)
	}
	r.sys.trial = true
	if code, _ := r.timeSet(1800000000000); code != EBusy {
		t.Fatalf("trial: %d", code)
	}
	r.sys.trial = false
	r.n.R2Verdict = func() string { return "f5 broken" }
	if code, _ := r.timeSet(1800000000000); code != EState {
		t.Fatalf("f5: %d", code)
	}
	if len(f.steps) != 0 {
		t.Fatalf("a refused time.set ran %v", f.steps)
	}
	if code, _ := r.call("time.set", cbor.M(1, r.h, 2, r.envelope("time/set", cbor.M(), r.owner))); code == OK {
		t.Fatal("no time accepted")
	}
}

// not wired (an old helper build path): E_UNSUPPORTED, never a crash.
func TestTimeSetNotWired(t *testing.T) {
	r, _ := rRigClaimed(t)
	if code, _ := r.timeSet(1800000000000); code != EUnsupported {
		t.Fatalf("code %d, want EUnsupported", code)
	}
}

func idx(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

// I3 / I4: status key 14 = {1 source, 2 rtc, 3 node_unix_s, 4 age_s (only after an App set), 5 ntp}; read from
// RUNDIR by TimeOps (no subprocess on the status path), for the owner and a member alike; not wired = no key 14.
func TestTimeStatusKey14(t *testing.T) {
	r, f := tsRig(t)
	f.src, f.rtc, f.ntp = "app", "ok", "off"
	up := uint64(5000)
	r.n.r.Time.V8Uptime = func() (uint64, bool) { return 4000, true }
	r.n.r.Uptime = func() uint64 { return up }
	m := r.n.timeStatus()
	want := cbor.M(1, "app", 2, "ok", 3, uint64(1790000000), 4, uint64(1000), 5, "off")
	if !bytes.Equal(mustEnc(m), mustEnc(want)) {
		t.Fatalf("key 14 %v, want %v", m, want)
	}
	// no App set yet (boot decision): no age; NTP unknown: no key 5
	r.n.r.Time.V8Uptime = func() (uint64, bool) { return 0, false }
	f.src, f.ntp = "rtc", ""
	if m := r.n.timeStatus(); !bytes.Equal(mustEnc(m), mustEnc(cbor.M(1, "rtc", 2, "ok", 3, uint64(1790000000)))) {
		t.Fatalf("key 14 %v", m)
	}
	// through status.get
	fs := &fakeStatus{inline: true, p5: true, js: hs04(t)}
	r.n.SetStatusSource(fs.src())
	if v, ok := statusCall(t, r, true).Get(uint64(14)); !ok || v == nil {
		t.Fatalf("status.get has no key 14")
	}
	if v, ok := statusCall(t, r, false).Get(uint64(14)); !ok || v == nil {
		t.Fatalf("status.get (member) has no key 14")
	}
	r2, _ := rRigClaimed(t)
	r2.n.SetStatusSource(fs.src())
	if _, ok := statusCall(t, r2, true).Get(uint64(14)); ok {
		t.Fatal("not wired: key 14 present")
	}
}
