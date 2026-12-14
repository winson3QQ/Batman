//go:build test463

package main

// Trace: docs/design/463-trace.md §7 L2 (the hotspot's phones after an address change).
// Measured on 47ee + a Galaxy S20, 2026-12-13: after a re-pick the phone renews by UNICAST to the node's old address
// (nobody answers), broadcasts only at T2 (~50 min into a 1 h lease), gets a NAK from the new range and then Android
// drops Wi-Fi by itself (reason=3 locally_generated=1) and did not rejoin. The trace's own fallback ("restart the
// hotspot") is what this pins: once the new address is on the kernel, every client of the node's hostapd APs is
// deauthenticated once, so it reconnects and asks for an address again (INIT-REBOOT -> NAK -> DISCOVER, measured
// on 47ee 2026-12-13 14:52).
// On the branch before this change the file does not build (radioSys.apKick, parseHostapdClients do not exist).
//
// The interface fixed here:
//   - radioSys.apKick(): deauthenticate every client of every hostapd AP of the node; the count is logged
//   - radioStep calls it exactly once, and only when NetChanged and the address check passed
//   - an apKick error does not fail the step (fail-open: the address IS applied; the cost is the slow path above)
//   - parseHostapdClients reads `ubus call hostapd.<dev> get_clients`

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// captured on 47ee 2026-12-13 (no client): `ubus call hostapd.phy1-ap0 get_clients`
const getClientsEmpty = "{\n\t\"freq\": 5180,\n\t\"clients\": {\n\t\t\n\t}\n}\n"

// the same with one client; the shape is hostapd's ubus.c hostapd_bss_get_clients (one table per MAC under "clients")
const getClientsOne = `{"freq": 5180, "clients": {"da:45:8e:f9:25:5e": {"auth": true, "assoc": true, "authorized": true}}}`

func TestParseHostapdClients(t *testing.T) {
	if got, err := parseHostapdClients(getClientsEmpty); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
	if got, err := parseHostapdClients(getClientsOne); err != nil || len(got) != 1 || got[0] != "da:45:8e:f9:25:5e" {
		t.Fatalf("one: %v %v", got, err)
	}
	if _, err := parseHostapdClients(`{"clients": {"not-a-mac; reboot": {}}}`); err == nil {
		t.Fatal("a key that is not a MAC was accepted (it goes onto a ubus command line)")
	}
	if _, err := parseHostapdClients("garbage"); err == nil {
		t.Fatal("an unreadable answer was accepted")
	}
}

func kickRig(t *testing.T, addrOK bool) (*fakeRadio, radioSys, *[]string) {
	f := newFakeRadio(t)
	s := f.sys()
	order := &[]string{}
	s.dhcpReload = func() error { return nil }
	s.kernAddr = func() ([]string, error) {
		*order = append(*order, "kernAddr")
		if addrOK {
			return []string{"10.41.24.213"}, nil
		}
		return []string{"10.41.72.239"}, nil
	}
	s.apKick = func() (int, error) { *order = append(*order, "apKick"); return 1, nil }
	return f, s, order
}

func count(l []string, s string) int {
	n := 0
	for _, x := range l {
		if x == s {
			n++
		}
	}
	return n
}

func TestApplyKicksHotspotAfterAddrChange(t *testing.T) {
	_, s, order := kickRig(t, true)
	p := radioPlan{NetChanged: true, WantAddr: "10.41.24.213", All: []string{"radio0", "radio1"}}
	if err := radioStep(s, p, 30*time.Second); err != nil {
		t.Fatalf("radio step: %v", err)
	}
	if count(*order, "apKick") != 1 {
		t.Fatalf("an address change: hotspot kicks %d, want 1 (%v)", count(*order, "apKick"), *order)
	}
	if (*order)[len(*order)-1] != "apKick" || count(*order, "kernAddr") == 0 {
		t.Fatalf("the kick must come after the kernel has the new address: %v", *order)
	}
}

func TestApplyNoKickWithoutAddrChange(t *testing.T) {
	_, s, order := kickRig(t, true)
	p := radioPlan{FileChanged: true, All: []string{"radio0", "radio1"}} // a wireless-only change
	if err := radioStep(s, p, 30*time.Second); err != nil {
		t.Fatalf("radio step: %v", err)
	}
	if count(*order, "apKick") != 0 {
		t.Fatalf("no address change, yet the hotspot's phones were kicked: %v", *order)
	}
}

func TestApplyNoKickWhenAddrNotApplied(t *testing.T) {
	_, s, order := kickRig(t, false) // the kernel keeps the old address: the step fails, the change is rolled back
	p := radioPlan{NetChanged: true, WantAddr: "10.41.24.213", All: []string{"radio0", "radio1"}}
	if err := radioStep(s, p, 5*time.Second); err == nil {
		t.Fatal("the step passed with the old address on the kernel")
	}
	if count(*order, "apKick") != 0 {
		t.Fatalf("the phones were kicked for an address that never came up: %v", *order)
	}
}

func TestApplyKickFailureDoesNotFailTheStep(t *testing.T) {
	_, s, _ := kickRig(t, true)
	s.apKick = func() (int, error) { return 0, errors.New("ubus: hostapd not found") }
	p := radioPlan{NetChanged: true, WantAddr: "10.41.24.213", All: []string{"radio0", "radio1"}}
	if err := radioStep(s, p, 30*time.Second); err != nil {
		t.Fatalf("a failed kick failed the step (the address is applied; fail-open by design): %v", err)
	}
}

// #255 (seen on 6c89 2026-12-14, a claim on a node whose hotspot is off): `ubus list hostapd.*` with no hostapd object
// exits 4 ("Command failed: Not found", captured the same day on 6c89; 47ee with its AP up: rc 0, one object). That is
// "no hotspot", not a failure: 0 clients and no error, so the log line does not read like a fault. Any other non-zero
// exit stays an error. Negative control: on main 290a333f nodeAPKick has no exec seam and logs "ubus list: ubus: rc 4".
func TestAPKickNoHostapdIsNotAnError(t *testing.T) {
	defer func(o func(string, ...string) (int, string)) { apKickExec = o }(apKickExec)
	var calls []string
	apKickExec = func(name string, args ...string) (int, string) {
		calls = append(calls, strings.Join(args, " "))
		return 4, "Command failed: Not found\n"
	}
	if n, err := nodeAPKick(); n != 0 || err != nil {
		t.Fatalf("no hostapd: %d, %v; want 0, nil", n, err)
	}
	if len(calls) != 1 {
		t.Fatalf("calls %v, want only the list", calls)
	}
	apKickExec = func(name string, args ...string) (int, string) { return 1, "" }
	if _, err := nodeAPKick(); err == nil {
		t.Fatal("ubus list rc 1: want an error (only rc 4 means none)")
	}
}

func TestAPKickAsksEachClientOnce(t *testing.T) {
	defer func(o func(string, ...string) (int, string)) { apKickExec = o }(apKickExec)
	var dels []string
	apKickExec = func(name string, args ...string) (int, string) {
		switch {
		case len(args) == 2 && args[0] == "list":
			return 0, "hostapd.phy1-ap0\n"
		case len(args) == 3 && args[2] == "get_clients":
			return 0, `{"freq":5180,"clients":{"da:45:8e:f9:25:5e":{"auth":true}}}`
		case len(args) == 4 && args[2] == "del_client":
			dels = append(dels, args[3])
			return 0, ""
		}
		return 1, ""
	}
	n, err := nodeAPKick()
	if n != 1 || err != nil || len(dels) != 1 || !strings.Contains(dels[0], `"addr":"da:45:8e:f9:25:5e"`) || !strings.Contains(dels[0], `"ban_time":0`) {
		t.Fatalf("got %d, %v, %v", n, err, dels)
	}
}
