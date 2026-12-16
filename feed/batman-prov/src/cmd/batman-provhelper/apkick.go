package main

// #463 trace L2: after the node's address changes, the phones on its hotspot are asked to reconnect, so they ask for an
// address in the new range at once. Measured on 47ee + a Galaxy S20 (2026-12-13): left alone, the phone renews by
// unicast to the old address (nobody answers), broadcasts at T2 (~50 min into the 1 h lease), is NAKed, and Android
// then drops Wi-Fi by itself and did not rejoin. On a reconnect the phone's INIT-REBOOT request is NAKed and it falls
// back to DISCOVER (measured the same day, 14:52).
//
// The interface is hostapd's own ubus object per AP (OpenWrt hostapd ubus.c; methods captured on 47ee 2026-12-13:
// "get_clients":{} and "del_client":{"addr":"String","reason":"Integer","deauth":"Boolean","ban_time":"Integer"}).
// hostapd_cli is not on the image.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"batman-prov/provstore"
)

var (
	reHostapdObj = regexp.MustCompile(`^hostapd\.[A-Za-z0-9_.-]{1,15}$`)
	reMAC        = regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`)
)

// ubusNotFound is ubus's UBUS_STATUS_NOT_FOUND exit status: `ubus list <pattern>` that matches no object.
const ubusNotFound = 4

// apKickExec runs one ubus command (exit status, output) with the helper's time limit and clean environment; a test
// replaces it.
var apKickExec = func(name string, args ...string) (int, string) {
	return provstore.Exec(applyExecFor, cleanEnv, nil, name, args...)
}

// deauthLeaving is IEEE 802.11 reason 3 (the AP is leaving), what hostapd itself sends when an AP goes down.
const deauthLeaving = 3

// parseHostapdClients reads `ubus call hostapd.<dev> get_clients`: the client MACs (keys of "clients"). A key that is
// not a lower-case MAC is an error: it would go onto a ubus command line.
func parseHostapdClients(out string) ([]string, error) {
	var v struct {
		Clients map[string]json.RawMessage `json:"clients"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		return nil, errors.New("hostapd get_clients: not JSON")
	}
	macs := make([]string, 0, len(v.Clients))
	for k := range v.Clients {
		if !reMAC.MatchString(k) {
			return nil, errors.New("hostapd get_clients: a client key that is not a MAC")
		}
		macs = append(macs, k)
	}
	return macs, nil
}

// nodeAPKick deauthenticates every client of every hostapd AP of the node, without a ban. It returns how many were
// asked and the first error; one AP that fails does not stop the others.
func nodeAPKick() (int, error) {
	rc, out := apKickExec("/bin/ubus", "list", "hostapd.*")
	switch {
	case rc == ubusNotFound:
		// no hostapd object: the node runs no hotspot (seen on 6c89 2026-12-14: "Command failed: Not found", rc 4)
		return 0, nil
	case rc != 0:
		return 0, fmt.Errorf("ubus list: rc %d", rc)
	}
	n := 0
	var first error
	keep := func(e error) {
		if first == nil {
			first = e
		}
	}
	for _, obj := range strings.Fields(out) {
		if !reHostapdObj.MatchString(obj) {
			continue
		}
		rc, c := apKickExec("/bin/ubus", "call", obj, "get_clients")
		if rc != 0 {
			keep(fmt.Errorf("%s get_clients: rc %d", obj, rc))
			continue
		}
		macs, err := parseHostapdClients(c)
		if err != nil {
			keep(fmt.Errorf("%s: %v", obj, err))
			continue
		}
		for _, m := range macs {
			arg := fmt.Sprintf(`{"addr":"%s","reason":%d,"deauth":true,"ban_time":0}`, m, deauthLeaving)
			if rc, _ := apKickExec("/bin/ubus", "call", obj, "del_client", arg); rc != 0 {
				keep(fmt.Errorf("%s del_client: rc %d", obj, rc))
				continue
			}
			n++
		}
	}
	return n, first
}
