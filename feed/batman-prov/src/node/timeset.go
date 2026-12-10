package node

// #174 time/set — the owner gives the node the phone's time (docs/design/174-rtc-boot-design-v5.md D5, D7; trace
// 174-rtc-trace.md). An owner-op that changes no R and reboots nothing: under RUNDIR/time.lock it writes the RTC,
// the system clock, the floor (--force), turns NTP off the first time (the phone is preferred to NTP, O3) and records
// where the clock came from (V8, through batman-timesrc). Everything outside the helper is a TimeOps function, wired
// by cmd/batman-provhelper; nil = the verb answers E_UNSUPPORTED.

import (
	"encoding/hex"
	"fmt"
	"os"
	"time"

	"batman-prov/cbor"
)

// TimeOps: what time.set touches outside the helper (cmd/batman-provhelper/timeops.go).
type TimeOps struct {
	// Lock takes RUNDIR/time.lock (LOCK_EX|LOCK_NB, retried for at most 5 s); the file is passed to batman-timesrc
	// as fd 3. An error = busy.
	Lock func() (unlock func(), f *os.File, err error)
	// Bounds: BUILD and CEIL from /usr/share/batman/time-bounds (compiled-in values if unreadable)
	Bounds func() (build, ceil int64)
	// V8: RUNDIR/time's source and rtc fields ("unknown" when missing)
	V8 func() (source, rtc string)
	// V8Uptime: RUNDIR/time's set_uptime (false = "-": no App set this boot); nil = no age in status
	V8Uptime func() (uint64, bool)
	// NTP: RUNDIR/ntp — "on", "off" or "" (unknown)
	NTP func() string
	// HaveRTC: /dev/rtc0 exists; ReadRTC reads it (false = unreadable, e.g. OSF=1)
	HaveRTC func() bool
	ReadRTC func() (time.Time, bool)
	// Rebind: batclock rebind (only for probe-failed / absent); true = an RTC is registered now
	Rebind func() bool
	// WriteRTC: RTC_SET_TIME on /dev/rtc0 (EBUSY retried 3 x 100 ms inside)
	WriteRTC func(time.Time) error
	// SetClock: settimeofday; Clock: the system clock now
	SetClock func(time.Time) error
	Clock    func() time.Time
	// SaveFloor: batman-faketime save --force --strict (true = saved)
	SaveFloor func() bool
	// Marker: p6 state/time-phone-set exists (p6 mounted and a regular file) and whether p6 is mounted;
	// MakeMarker creates it (a name taken by something else is unlinked first, never followed)
	Marker     func() (present, p6 bool)
	MakeMarker func() error
	// NTPOff / SetV8: batman-timesrc ntp-off --locked / set app --locked --rtc <r>, with the lock file as fd 3
	NTPOff func(lock *os.File) bool
	SetV8  func(lock *os.File, rtc string) bool
	// Log appends one line to p6 log/time.log (O_NOFOLLOW); false = not logged (fail-open, R41)
	Log func(line string) bool
}

// time.set's reply keys (D5): {1 applied, 2 previous source, 3 delta_ms, 4 rtc, 5 floor_saved, 6 logged, 7 ntp}
func timeReply(applied bool, src string, delta int64, rtc string, floor, logged bool, ntp string) cbor.Map {
	return cbor.M(1, applied, 2, src, 3, delta, 4, rtc, 5, floor, 6, logged, 7, ntp)
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func (n *Node) timeSetR(body cbor.Map, signerHash []byte) (cbor.Map, *Error) {
	t := n.r.Time
	if t == nil {
		return nil, fail(EUnsupported, "time.set: not wired")
	}
	if e := onlyKeys(body, 1, 31); e != nil {
		return nil, e
	}
	v, ok := body.Get(1)
	ms, ok2 := v.(uint64)
	if !ok || !ok2 {
		return nil, fail(ESchema, "time.set: key 1 (unix ms) missing or not an unsigned integer")
	}
	// D5 step 3: the phone stamped the time before op/nonce; add the helper's time since the nonce was issued
	issued := n.opNonceExp.Add(-nonceLife)
	since := n.Sys.Now().Sub(issued)
	if since < 0 || n.opNonceExp.IsZero() {
		since = 0
	}
	applied := time.UnixMilli(int64(ms)).Add(since)

	unlock, lock, err := t.Lock()
	if err != nil {
		return nil, fail(EBusy, "time.set: RUNDIR/time.lock busy (%v)", err)
	}
	defer unlock()

	build, ceil := t.Bounds()
	if applied.Unix() < build || applied.Unix() >= ceil {
		return nil, fail(ESchema, "time.set: %d is outside [build %d, %d)", applied.Unix(), build, ceil)
	}
	src, rtcState := t.V8()
	old := t.Clock()
	have := t.HaveRTC()
	var rtcNow time.Time
	rtcRead := false
	if have {
		rtcNow, rtcRead = t.ReadRTC()
	}
	ntp := t.NTP()
	delta := applied.Sub(old).Milliseconds()
	marker, p6 := t.Marker()
	if absDur(applied.Sub(old)) < 2*time.Second && rtcRead && absDur(applied.Sub(rtcNow)) < 2*time.Second &&
		rtcState == "ok" && ntp == "off" {
		state := "runtime"
		if marker {
			state = "persisted"
		}
		return timeReply(false, src, delta, rtcState, false, false, state), nil
	}

	sh := hex.EncodeToString(signerHash)
	if len(sh) > 16 {
		sh = sh[:16]
	}
	logged := t.Log(fmt.Sprintf("requested signer=%s stated_ms=%d applied=%d old=%d src=%s rtc=%s", sh, ms,
		applied.Unix(), old.Unix(), src, rtcState))

	// D5 step 6: the RTC (rebind first when the boot could not register it)
	rtcRes := "none"
	if rtcState == "probe-failed" || rtcState == "none" {
		if t.Rebind() {
			have = true
		} else if rtcState == "probe-failed" {
			rtcRes = "probe-failed"
		}
	}
	if have {
		if err := t.WriteRTC(applied); err != nil {
			n.Log("time.set: RTC write failed: %v", err)
			rtcRes = "failed"
		} else {
			rtcRes = "ok"
		}
	}
	if err := t.SetClock(applied); err != nil {
		n.Log("time.set: settimeofday failed: %v", err)
		t.Log("result clock=failed")
		return nil, fail(EApply, "time.set: settimeofday: %v", err)
	}
	floor := t.SaveFloor()

	// D5 step 9 (O3): the phone is preferred to NTP — the marker (persisted on p6) and NTP off now
	if !marker && p6 {
		if err := t.MakeMarker(); err != nil {
			n.Log("time.set: p6 marker: %v", err)
		} else {
			marker = true
		}
	}
	if ntp != "off" {
		if t.NTPOff(lock) {
			ntp = "off"
		}
	}
	ntpState := "failed"
	switch {
	case ntp == "off" && marker:
		ntpState = "persisted"
	case ntp == "off":
		ntpState = "runtime"
	}

	if !t.SetV8(lock, rtcRes) {
		n.Log("time.set: batman-timesrc set refused or failed (RUNDIR/time not updated)")
	}
	if !t.Log(fmt.Sprintf("result rtc=%s floor=%v ntp=%s", rtcRes, floor, ntpState)) {
		logged = false
	}
	return timeReply(true, src, delta, rtcRes, floor, logged, ntpState), nil
}

// timeStatus: status key 14 (D6) — where the clock came from, the RTC, the node's time, seconds since the App set it
// (uptime, so a clock jump does not change it) and whether NTP is on. Files only: the status path runs no subprocess.
func (n *Node) timeStatus() cbor.Map {
	t := n.r.Time
	src, rtc := t.V8()
	m := cbor.M(1, src, 2, rtc, 3, uint64(max(t.Clock().Unix(), 0)))
	if t.V8Uptime != nil && n.r.Uptime != nil {
		if set, ok := t.V8Uptime(); ok {
			if up := n.r.Uptime(); up >= set {
				m = append(m, cbor.Entry{K: uint64(4), V: up - set})
			}
		}
	}
	if ntp := t.NTP(); ntp == "on" || ntp == "off" {
		m = append(m, cbor.Entry{K: uint64(5), V: ntp})
	}
	return m
}
