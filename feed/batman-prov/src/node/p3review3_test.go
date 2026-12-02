package node

// #324 review round 3 (code A / security B): each test fails without its fix

import (
	"sync/atomic"
	"testing"
	"time"

	"batman-prov/cbor"
)

// B r3 m2: a stale answer to a member has no key 15 at all (not left to provd's filter alone)
func TestStatusStaleMemberNoKey15(t *testing.T) {
	f := &fakeStatus{js: hs04(t), inline: true}
	r, now := statusRig(t, f)
	statusCall(t, r, false)
	f.gate = make(chan struct{})
	r.n.status.runAsync = func(fn func()) { go fn() }
	*now = now.Add(11 * time.Minute)
	m := statusCall(t, r, false)
	close(f.gate)
	if _, ok := key(m, 15); ok {
		t.Fatalf("member got key 15 on a stale answer: %v", m)
	}
}

// A r3 m6: an owner's status keeps the settings cache asked, so the ticker reads it (ssid_unsaved needs it)
func TestOwnerStatusKeepsSettingsAsked(t *testing.T) {
	f := &fakeStatus{js: hs04(t), p5: true, inline: true}
	r, _ := statusRig(t, f)
	var reads atomic.Int32
	r.n.SetSettingsSource(func() (Settings, error) {
		reads.Add(1)
		return Settings{Hostname: "h", Country: "US", Channel: "42", SSID: "Tom's AP"}, nil
	})
	r.n.settings.runAsync = func(fn func()) { fn() }
	statusCall(t, r, true)
	r.n.StatusTick()
	if reads.Load() == 0 {
		t.Fatal("an owner's status did not get the settings cache read")
	}
	v, _ := key(statusCall(t, r, true), 15)
	if s, _ := v.(cbor.Map).Get("ssid_unsaved"); s != true {
		t.Fatalf("ssid_unsaved after a status + tick: %v", s)
	}
}
