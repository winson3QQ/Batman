package node

// settings.set (docs/design/254-p3-impl.md §3.3, D9 / D14 / D20): one setting per call, owner-op verified by
// ownerOpVerb. Key 2 = the HaLow country (only while not in a network, radio managed); key 20 = the phone AP
// {1: ssid, 2: passphrase} (radio managed). halow-setkey does the change and goes back to the previous state itself
// when it does not read back or persist (its --rollback). Key 1 stays rename-pending until U5 (D8); keys 10-13 ->
// E_UNSUPPORTED reason 7 (the channel goes through network/update). On success the settings cache is re-read and
// the applied settings are the answer.

import (
	"strings"

	"batman-prov/cbor"
)

// reason codes (CDDL reason-code; 254-p3-impl §3.1-8)
const (
	ReasonNoCapability = 7  // this hardware has no such setting / parameter
	ReasonBadValue     = 13 // a value refused (or not read back: the node went back to the previous one)
	ReasonCountryJoin  = 14 // the country changes only while not in a network
	ReasonLegacy       = 20 // a legacy node (radio not app-managed, D20)
	ReasonNoMeshRadio  = 29 // claim: no mesh interface on a HaLow radio — it will not go away by itself (#255)
	// ssh_keys/set: not known to be persisted, may be partly applied — the same set may be sent again (329-sshkeys-cut
	// §3.4). Same number as the helper error code EInput, a different namespace.
	ReasonSSHUnpersisted = 25
)

// setkey's P3 exit codes (halow-setkey --rollback): 0 set (or already that value), 2 refused, 3 not read back
// (restored), 4 not persisted (restored), 5 busy (lock / staged changes / .txn / netifd not settled), 6 the restore did
// not verify (design D-6: setkeyResult); anything else = outcome unknown
func setkeyErr(rc int, what string) *Error {
	switch rc {
	case 0:
		return nil
	case 2, 3:
		return failR(EInput, ReasonBadValue, "%s: halow-setkey rc %d (value refused / not read back, previous value back)", what, rc)
	case 4:
		return fail(EStorage, "%s: halow-setkey rc 4 (not persisted, previous value back)", what)
	case 5:
		return fail(EBusy, "%s: halow-setkey rc 5 (busy)", what)
	}
	return fail(EApply, "%s: halow-setkey rc %d (outcome unknown — re-read settings)", what, rc)
}

// the phone AP's values, as halow-setkey checks them (§3.3 F46): ssid 1-32 of [A-Za-z0-9 ._~+=,:@%^*-] without a blank
// at either end, passphrase 12-63 of the same set without the blank
const apChars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._~+=,:@%^*-"

func apCharsOnly(s string, blank bool) bool {
	for _, c := range s {
		if !(c == ' ' && blank) && !strings.ContainsRune(apChars, c) {
			return false
		}
	}
	return true
}

func apSSIDOK(s string) bool {
	return len(s) >= 1 && len(s) <= 32 && s[0] != ' ' && s[len(s)-1] != ' ' && apCharsOnly(s, true)
}

func apPassOK(s string) bool { return len(s) >= 12 && len(s) <= 63 && apCharsOnly(s, false) }

func isCountryCode(s string) bool {
	return len(s) == 2 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'A' && s[1] <= 'Z'
}

// settingsArg: settings/set's one setting, its value checked — key 2 the country, key 20 the phone AP {ssid, passphrase}.
func settingsArg(body cbor.Map) (key uint64, cc, ssid, pass string, e *Error) {
	var val any
	count := 0
	for _, en := range body {
		k, ok := en.K.(uint64)
		if !ok {
			if sk, _ := en.K.(string); sk == "hostname" {
				return 0, "", "", "", fail(EUnsupported, "rename-pending") // P1's answer to a rename by name, kept (P-U7)
			}
			return 0, "", "", "", failR(EInput, ReasonBadValue, "settings.set: a text key")
		}
		switch {
		case k == 31: // the owner-op
			continue
		case k == 1:
			return 0, "", "", "", fail(EUnsupported, "rename-pending") // P-U7 / D8: no rename before U5
		case k >= 10 && k <= 13:
			return 0, "", "", "", failR(EUnsupported, ReasonNoCapability, "settings.set: key %d (the channel goes through network/update)", k)
		case k == 2 || k == 20:
			key, val = k, en.V
			count++
		default:
			continue // unknown uint keys are ignored (CDDL * uint => any)
		}
	}
	if count != 1 {
		return 0, "", "", "", failR(EInput, ReasonBadValue, "settings.set: exactly one of keys 2 / 20 (got %d)", count)
	}
	if key == 2 {
		s, ok := val.(string)
		if !ok || !isCountryCode(s) {
			return 0, "", "", "", failR(EInput, ReasonBadValue, "settings.set: country must be two capital letters")
		}
		return key, s, "", "", nil
	}
	m, ok := val.(cbor.Map)
	if !ok {
		return 0, "", "", "", failR(EInput, ReasonBadValue, "settings.set: key 20 must be {1: ssid, 2: passphrase}")
	}
	sv, _ := m.Get(1)
	pv, _ := m.Get(2)
	s1, ok1 := sv.(string)
	s2, ok2 := pv.(string)
	if !ok1 || !ok2 {
		return 0, "", "", "", failR(EInput, ReasonBadValue, "settings.set: key 20 must be {1: ssid, 2: passphrase}")
	}
	if !apSSIDOK(s1) || !apPassOK(s2) {
		return 0, "", "", "", failR(EInput, ReasonBadValue, "settings.set: the phone AP's ssid / passphrase outside the allowed set or length")
	}
	return key, "", s1, s2, nil
}
