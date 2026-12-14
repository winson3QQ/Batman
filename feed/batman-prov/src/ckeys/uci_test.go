package ckeys

// Trace: design §6.3 carried keys in uci — access (dropbear PasswordAuth / RootPasswordAuth on every section,
// system.ttylogin), wireless (mesh secret only for a member, AP once claimed, non-valid → secrets removed and the
// keyguard rule: mesh radio down / AP interface down; operator radio-off → every radio down, N11; F7 keeps the v1.6
// wireless), continuity (R overwrites only the bootstrap values 99-halow-identity makes: dhcpconfigured 0 / missing;
// values openmanetd reserved stay and are reported for the helper to commit, N31), write rule (equal → no write; N22),
// secrets never in argv or logs (N15). Sections are chosen by type and index, never by name. Written before the code
// (TDD, owner 2026-11-30).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"batman-prov/rstore"
)

// fakeUCI mimics `uci -q get` (value, or missing) and `uci batch` (set / delete / commit lines, values in single
// quotes) on a flat key map; section keys ("wireless.@wifi-iface[0]") hold the section type, as uci prints it.
type fakeUCI struct {
	m       map[string]string
	batches []string
	commits []string
	failGet string // a key with this prefix: `uci get` errors (a broken config file)
	// S8: a batch line with this prefix answers 0 but does not take; the n-th batch (1-based) fails as a whole
	dropLine  string
	failBatch int
}

func (f *fakeUCI) Get(k string) (string, bool, error) {
	if f.failGet != "" && strings.HasPrefix(k, f.failGet) {
		return "", false, errors.New("uci get: rc 2")
	}
	v, ok := f.m[k]
	return v, ok, nil
}

// Design §6 access keys "rpcd login" (security re-review #455 A m6): every rpcd login takes root's shadow field
// ($p$root), whatever a writer left there (a literal hash would be a second root password the lock-down misses).
func TestUCIRpcdLoginFollowsRoot(t *testing.T) {
	for _, code := range []string{"valid", "f5"} {
		u := node()
		u.m["rpcd.@login[0]"] = "login"
		u.m["rpcd.@login[0].username"] = "root"
		u.m["rpcd.@login[0].password"] = "$1$x$abcdefghijklmnopqrstuv"
		u.m["rpcd.@login[1]"] = "login"
		var d Desired
		if code == "valid" {
			d = member()
		} else {
			d, _ = Compute(code, nil, nil, Rom{})
		}
		apply(t, u, d)
		for _, k := range []string{"rpcd.@login[0].password", "rpcd.@login[1].password"} {
			if u.m[k] != "$p$root" {
				t.Errorf("%s: %s = %q", code, k, u.m[k])
			}
		}
	}
}

// Security re-review #455 (B MINOR-2): one config that uci cannot read must not stop the lock-down of the others —
// with dropbear unreadable the wireless secrets still go and the radios still go down; the error is still returned.
func TestUCILockBestEffortPerConfig(t *testing.T) {
	u := node()
	u.failGet = "dropbear."
	d, _ := Compute("f5", nil, nil, Rom{})
	_, err := ApplyUCI(u, d)
	if err == nil {
		t.Fatal("no error for the unreadable config")
	}
	for _, k := range []string{"wireless.@wifi-iface[0].key", "wireless.@wifi-iface[1].key"} {
		if _, ok := u.m[k]; ok {
			t.Errorf("%s kept", k)
		}
	}
	if u.m["wireless.radio1.disabled"] != "1" || u.m["wireless.@wifi-iface[0].disabled"] != "1" || u.m["system.@system[0].ttylogin"] != "1" {
		t.Errorf("not locked: radio1 %q ap %q tty %q", u.m["wireless.radio1.disabled"], u.m["wireless.@wifi-iface[0].disabled"], u.m["system.@system[0].ttylogin"])
	}
	// and the other way round: wireless unreadable, the doors are still shut
	u = node()
	u.failGet = "wireless."
	if _, err := ApplyUCI(u, d); err == nil {
		t.Fatal("no error for unreadable wireless")
	}
	if u.m["dropbear.@dropbear[0].PasswordAuth"] != "off" || u.m["system.@system[0].ttylogin"] != "1" {
		t.Errorf("doors open: %q %q", u.m["dropbear.@dropbear[0].PasswordAuth"], u.m["system.@system[0].ttylogin"])
	}
}

func (f *fakeUCI) Batch(s string) error {
	f.batches = append(f.batches, s)
	if f.failBatch != 0 && len(f.batches) == f.failBatch {
		return errors.New("uci batch: rc 1")
	}
	for _, l := range strings.Split(strings.TrimSuffix(s, "\n"), "\n") {
		if f.dropLine != "" && strings.HasPrefix(l, f.dropLine) {
			continue
		}
		switch {
		case strings.HasPrefix(l, "add_list "):
			kv := strings.SplitN(strings.TrimPrefix(l, "add_list "), "=", 2)
			if len(kv) != 2 || !strings.HasPrefix(kv[1], "'") || !strings.HasSuffix(kv[1], "'") {
				return fmt.Errorf("bad add_list line %q", l)
			}
			if cur, ok := f.m[kv[0]]; ok {
				f.m[kv[0]] = cur + " " + strings.Trim(kv[1], "'")
			} else {
				f.m[kv[0]] = strings.Trim(kv[1], "'")
			}
		case strings.HasPrefix(l, "set "):
			kv := strings.SplitN(strings.TrimPrefix(l, "set "), "=", 2)
			if len(kv) != 2 || !strings.HasPrefix(kv[1], "'") || !strings.HasSuffix(kv[1], "'") {
				return fmt.Errorf("bad set line %q", l)
			}
			f.m[kv[0]] = strings.Trim(kv[1], "'")
		case strings.HasPrefix(l, "delete "):
			k := strings.TrimPrefix(l, "delete ")
			delete(f.m, k)
			for o := range f.m { // a section goes with its options
				if strings.HasPrefix(o, k+".") {
					delete(f.m, o)
				}
			}
		case strings.HasPrefix(l, "commit "):
			f.commits = append(f.commits, strings.TrimPrefix(l, "commit "))
		default:
			return fmt.Errorf("unknown batch line %q", l)
		}
	}
	return nil
}

// node: dropbear x2, system, a morse radio with the mesh, the Pi radio with the onboarding AP (the fleet layout:
// radio0 = brcmfmac, radio1 = morse), bootstrap continuity values.
func node() *fakeUCI {
	return &fakeUCI{m: map[string]string{
		"dropbear.@dropbear[0]": "dropbear", "dropbear.@dropbear[0].PasswordAuth": "on", "dropbear.@dropbear[0].RootPasswordAuth": "on",
		"dropbear.@dropbear[1]": "dropbear", "dropbear.@dropbear[1].PasswordAuth": "off",
		"system.@system[0]": "system", "system.@system[0].ttylogin": "0", "system.@system[0].hostname": "BCM2711-47ee",
		"wireless.radio0": "wifi-device", "wireless.radio0.country": "US", "wireless.radio0.type": "mac80211",
		"wireless.radio1": "wifi-device", "wireless.radio1.country": "US", "wireless.radio1.channel": "42", "wireless.radio1.type": "morse",
		"wireless.@wifi-iface[0]": "wifi-iface", "wireless.@wifi-iface[0].mode": "ap", "wireless.@wifi-iface[0].device": "radio0",
		"wireless.@wifi-iface[0].ssid": "BCM2711-47ee", "wireless.@wifi-iface[0].key": rstore.Placeholder, "wireless.@wifi-iface[0].encryption": "psk2",
		"wireless.@wifi-iface[1]": "wifi-iface", "wireless.@wifi-iface[1].mode": "mesh", "wireless.@wifi-iface[1].device": "radio1",
		"wireless.@wifi-iface[1].key": rstore.Placeholder, "wireless.@wifi-iface[1].mesh_id": "openmanet",
		// radios are addressed by the name an interface's .device gives (the path relation), never a fixed name
		// a new overlay after its uci-defaults (meshpoint-1.8.0 via 94-batman-baseline, 99-halow-identity): the
		// bootstrap address, the factory DHCP range, lan still there
		"network.ahwlan": "interface", "network.ahwlan.ipaddr": "10.41.254.77", "network.ahwlan.proto": "static",
		"network.ahwlan.device": "br-ahwlan", "network.ahwlan.netmask": "255.255.0.0", "network.ahwlan.ip6assign": "64",
		"network.ahwlan.ip6ifaceid": "eui64", "network.ahwlan.ip6class": "local", "network.ahwlan.dns": "1.1.1.1",
		"network.lan": "interface", "network.lan.proto": "static",
		"dhcp.ahwlan": "dhcp", "dhcp.ahwlan.interface": "ahwlan", "dhcp.ahwlan.start": "100", "dhcp.ahwlan.limit": "150",
		"dhcp.ahwlan.leasetime": "12h", "dhcp.lan": "dhcp", "dhcp.lan.ignore": "1",
		"openmanetd.config.dhcpconfigured": "0",
	}}
}

func member() Desired {
	return Desired{
		Root: "!", OMAuth: true, TTYLogin: true, Wireless: FromR,
		Mesh: &rstore.Mesh{Key: "meshkey-0123456789", ID: "batmesh-1"},
		AP:   &rstore.AP{SSID: "bat-1", Encryption: "psk2"}, APKey: "apkey-01234567",
		Country: "US", Channel: "42",
		Cont: &rstore.Cont{Hostname: "manet-1", Addr: &rstore.Addr{IPAddr: "10.41.12.1", DHCPStart: 116}},
	}
}

func apply(t *testing.T, u *fakeUCI, d Desired) UCIResult {
	t.Helper()
	r, err := ApplyUCI(u, d)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestUCIAccessDoors(t *testing.T) {
	u := node()
	apply(t, u, member())
	for _, k := range []string{"dropbear.@dropbear[0].PasswordAuth", "dropbear.@dropbear[0].RootPasswordAuth", "dropbear.@dropbear[1].PasswordAuth", "dropbear.@dropbear[1].RootPasswordAuth"} {
		if u.m[k] != "off" {
			t.Errorf("%s = %q", k, u.m[k])
		}
	}
	if u.m["system.@system[0].ttylogin"] != "1" {
		t.Errorf("ttylogin %q", u.m["system.@system[0].ttylogin"])
	}
}

func TestUCIValidMember(t *testing.T) {
	u := node()
	r := apply(t, u, member())
	want := map[string]string{
		"wireless.@wifi-iface[1].key": "meshkey-0123456789", "wireless.@wifi-iface[1].mesh_id": "batmesh-1",
		"wireless.@wifi-iface[0].key": "apkey-01234567", "wireless.@wifi-iface[0].ssid": "bat-1", "wireless.@wifi-iface[0].encryption": "psk2",
	}
	for k, v := range want {
		if u.m[k] != v {
			t.Errorf("%s = %q, want %q", k, u.m[k], v)
		}
	}
	for _, k := range []string{"wireless.radio1.disabled", "wireless.@wifi-iface[0].disabled"} {
		if _, ok := u.m[k]; ok {
			t.Errorf("%s still set", k)
		}
	}
	// secrets never in the result (it is what gets logged): key names only
	for _, c := range r.Changed {
		if strings.Contains(c, "meshkey") || strings.Contains(c, "apkey") {
			t.Fatalf("a secret in the change list: %q", c)
		}
	}
}

// N32: claimed, not a member → no mesh secret, mesh radio down; the AP is up.
func TestUCIClaimedNotMember(t *testing.T) {
	u := node()
	d := member()
	d.Mesh = nil
	apply(t, u, d)
	if _, ok := u.m["wireless.@wifi-iface[1].key"]; ok {
		t.Error("mesh key kept on a non-member")
	}
	if u.m["wireless.radio1.disabled"] != "1" {
		t.Error("mesh radio not down")
	}
	if u.m["wireless.@wifi-iface[0].key"] != "apkey-01234567" {
		t.Error("AP not applied")
	}
}

// Non-valid: every secret removed, mesh radio and AP interface down (the keyguard rule), placeholder included.
func TestUCILocked(t *testing.T) {
	for _, code := range []string{"factory-pending", "f1", "f5"} {
		u := node()
		u.m["wireless.@wifi-iface[1].key"] = "a-real-old-mesh-key"
		d, _ := Compute(code, nil, nil, Rom{})
		apply(t, u, d)
		for _, k := range []string{"wireless.@wifi-iface[0].key", "wireless.@wifi-iface[1].key"} {
			if _, ok := u.m[k]; ok {
				t.Errorf("%s: %s kept", code, k)
			}
		}
		if u.m["wireless.radio1.disabled"] != "1" || u.m["wireless.@wifi-iface[0].disabled"] != "1" {
			t.Errorf("%s: radios %q %q", code, u.m["wireless.radio1.disabled"], u.m["wireless.@wifi-iface[0].disabled"])
		}
		if u.m["dropbear.@dropbear[0].PasswordAuth"] != "off" {
			t.Errorf("%s: password auth on", code)
		}
	}
}

// The applier does not trust secrets outside FromR: a locked Desired that still carries a mesh / AP value removes
// them anyway (defence against a caller mixing verdicts).
func TestUCILockedIgnoresCarriedSecrets(t *testing.T) {
	u := node()
	d := member()
	d.Wireless = Locked
	d.Cont = nil
	apply(t, u, d)
	if _, ok := u.m["wireless.@wifi-iface[1].key"]; ok {
		t.Error("mesh key applied while locked")
	}
	if _, ok := u.m["wireless.@wifi-iface[0].key"]; ok {
		t.Error("AP key applied while locked")
	}
	if u.m["wireless.radio1.disabled"] != "1" {
		t.Error("mesh radio up while locked")
	}
}

// N11: operator radio-off → every radio down, secrets kept (turning it back on needs no re-entry of keys).
func TestUCIRadioOff(t *testing.T) {
	u := node()
	d := member()
	d.RadioOff = true
	apply(t, u, d)
	if u.m["wireless.radio0.disabled"] != "1" || u.m["wireless.radio1.disabled"] != "1" {
		t.Fatal("a radio is up under radio-off")
	}
	if u.m["wireless.@wifi-iface[1].key"] != "meshkey-0123456789" {
		t.Fatal("mesh secret dropped under radio-off")
	}
	d.RadioOff = false
	apply(t, u, d)
	if _, ok := u.m["wireless.radio0.disabled"]; ok {
		t.Fatal("radio0 stayed down after radio-off was cleared")
	}
}

// N31: bootstrap continuity values are replaced by R's; values openmanetd reserved are kept and reported. (S8: the
// cases are in carried_test.go.)
func TestUCIContinuity(t *testing.T) {
	u := node()
	r := apply(t, u, member())
	if u.m["network.ahwlan.ipaddr"] != "10.41.12.1" || u.m["system.@system[0].hostname"] != "manet-1" || u.m["openmanetd.config.dhcpconfigured"] != "1" {
		t.Fatalf("bootstrap not replaced: %v", u.m)
	}
	if len(r.ContDrift) != 0 {
		t.Fatalf("drift on a bootstrap overlay: %v", r.ContDrift)
	}
	// #463 design v3 §5.4: R is the only source of the address — a different IP on a reserved overlay is written back
	// to R's value on the next boot (no drift for the address); the hostname keeps the S8 rule (reported, not written)
	u.m["network.ahwlan.ipaddr"] = "10.41.99.1"
	u.m["system.@system[0].hostname"] = "renamed"
	r = apply(t, u, member())
	if u.m["network.ahwlan.ipaddr"] != "10.41.12.1" {
		t.Fatal("R's address was not written over a reserved overlay")
	}
	if strings.Join(r.ContDrift, ",") != "system.@system[0].hostname" || u.m["system.@system[0].hostname"] != "renamed" {
		t.Fatalf("drift %v hostname %q", r.ContDrift, u.m["system.@system[0].hostname"])
	}
}

// N22: a second apply writes nothing (no batch at all).
func TestUCIIdempotent(t *testing.T) {
	u := node()
	apply(t, u, member())
	n := len(u.batches)
	r := apply(t, u, member())
	if len(u.batches) != n || len(r.Changed) != 0 {
		t.Fatalf("second apply wrote: %v", r.Changed)
	}
	d, _ := Compute("f1", nil, nil, Rom{})
	apply(t, u, d)
	n = len(u.batches)
	apply(t, u, d)
	if len(u.batches) != n {
		t.Fatal("second locked apply wrote")
	}
}

// Only the configs that changed are committed.
func TestUCICommitsOnlyChanged(t *testing.T) {
	u := node()
	apply(t, u, member())
	u.commits = nil
	u.m["dropbear.@dropbear[1].PasswordAuth"] = "on"
	apply(t, u, member())
	sort.Strings(u.commits)
	if strings.Join(u.commits, ",") != "dropbear" {
		t.Fatalf("commits %v", u.commits)
	}
}

// RealUCI against a stub with the real tool's format (47ee, 2026-11-30: `uci get` prints "1\n" = 31 0a; 2026-12-01:
// a missing option, section or config is rc 1 with "uci: Entry not found" on stderr; a section prints its type).
// Batch gets the script on stdin and the secret never reaches argv.
func TestRealUCIFormat(t *testing.T) {
	dir := t.TempDir()
	stub := filepath.Join(dir, "uci")
	log := filepath.Join(dir, "argv")
	in := filepath.Join(dir, "stdin")
	must(t, os.WriteFile(stub, []byte(`#!/bin/sh
echo "$*" >> `+log+`
case "$*" in
"get system.@system[0].ttylogin") printf '1\n' ;;
"get dropbear.@dropbear[0]") printf 'dropbear\n' ;;
"get broken.x.y") exit 2 ;;
"batch") cat > `+in+` ;;
*) echo "uci: Entry not found" >&2; exit 1 ;;
esac
`), 0o755))
	u := RealUCI{Bin: stub, Env: []string{"PATH=/usr/bin:/bin"}, Timeout: 5 * time.Second}
	if v, ok, err := u.Get("system.@system[0].ttylogin"); v != "1" || !ok || err != nil {
		t.Fatalf("value: %q %v %v", v, ok, err)
	}
	if v, ok, err := u.Get("dropbear.@dropbear[0]"); v != "dropbear" || !ok || err != nil {
		t.Fatalf("section: %q %v %v", v, ok, err)
	}
	if _, ok, err := u.Get("system.@system[0].nope"); ok || err != nil {
		t.Fatalf("missing: %v %v", ok, err)
	}
	if _, _, err := u.Get("broken.x.y"); err == nil {
		t.Fatal("rc 2 taken as missing")
	}
	if err := u.Batch("set wireless.@wifi-iface[1].key='meshkey-0123456789'\ncommit wireless\n"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(in); !strings.Contains(string(b), "meshkey-0123456789") {
		t.Fatal("batch script not on stdin")
	}
	if b, _ := os.ReadFile(log); strings.Contains(string(b), "meshkey") {
		t.Fatal("a secret in argv")
	}
}

// Security review #455 S3: locking down is best effort — an interface whose radio does not resolve (a stale
// section after a hardware or card change) does not stop the rest: every other secret is removed and the good mesh
// radio goes down, with no error. (On valid such a section is still an error: converge then locks down.)
func TestUCILockedSkipsBadSection(t *testing.T) {
	u := node()
	u.m["wireless.@wifi-iface[1].key"] = "a-real-mesh-key"
	u.m["wireless.@wifi-iface[2]"] = "wifi-iface"
	u.m["wireless.@wifi-iface[2].mode"] = "mesh"
	u.m["wireless.@wifi-iface[2].device"] = "radio9" // no such wifi-device
	u.m["wireless.@wifi-iface[2].key"] = "another-real-key"
	d, _ := Compute("f5", nil, nil, Rom{})
	if _, err := ApplyUCI(u, d); err != nil {
		t.Fatalf("lock-down stopped on a bad section: %v", err)
	}
	for _, k := range []string{"wireless.@wifi-iface[1].key", "wireless.@wifi-iface[2].key", "wireless.@wifi-iface[0].key"} {
		if _, ok := u.m[k]; ok {
			t.Errorf("%s kept on f5", k)
		}
	}
	if u.m["wireless.radio1.disabled"] != "1" {
		t.Error("the good mesh radio stayed up")
	}
	if _, err := ApplyUCI(node2(u), member()); err == nil {
		t.Error("valid with a bad section must be an error (converge locks down)")
	}
}

func node2(u *fakeUCI) *fakeUCI {
	c := &fakeUCI{m: map[string]string{}}
	for k, v := range u.m {
		c.m[k] = v
	}
	return c
}

// A member whose node has no mesh interface cannot be applied: error (converge locks down), not a silent no-mesh.
func TestUCIMemberWithoutMeshIface(t *testing.T) {
	u := node()
	for k := range u.m {
		if strings.HasPrefix(k, "wireless.@wifi-iface[1]") {
			delete(u.m, k)
		}
	}
	if _, err := ApplyUCI(u, member()); err == nil {
		t.Fatal("member applied without a mesh interface")
	}
}
