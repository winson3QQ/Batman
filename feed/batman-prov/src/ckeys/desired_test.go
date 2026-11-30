package ckeys

// Trace: design §6.3 carried keys table (access / wireless / continuity, per verdict), §6.2 bench rom exception,
// §5.1 "factory-pending、F1、F5 的存取面相同", N8 (F7 trial: no public key works), N32 (mesh secret only for a member;
// AP once claimed), N11 (operator radio off survives), keyguard rule (placeholder → radio down) merged into converge.
// Written before the code (TDD, owner 2026-11-30).

import (
	"strings"
	"testing"

	"batman-prov/provstore"
	"batman-prov/rstore"
)

func rec(t *testing.T, state string) []byte {
	t.Helper()
	// the same shape as provstore's own round-trip fixture (owner keys 65 / 65 / 32 bytes, NetID 16)
	r := &provstore.Record{Generation: 3, State: state, RadioManaged: true, ClaimedCounter: 1}
	if state == provstore.Claimed || state == provstore.Member {
		r.Owners = []provstore.Owner{{Pub: make([]byte, 65), EncPub: make([]byte, 65), TagKey: make([]byte, 32)}}
	}
	if state == provstore.Member {
		r.Net = &provstore.Net{Config: []byte{0xd2}, Secrets: []byte{0xd2}, Version: 1, NetID: make([]byte, 16)}
	}
	b, err := r.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func auth(t *testing.T, state string) *rstore.Auth {
	return &rstore.Auth{
		Record:   rec(t, state),
		Root:     "$6$saltsaltsaltsalt$" + strings.Repeat("a", 86),
		SSHKeys:  []string{"ssh-ed25519 AAAAowner owner"},
		Mesh:     &rstore.Mesh{Key: "meshkey-0123456789", ID: "batmesh-1"},
		HostKeys: []rstore.HostKey{{Name: "dropbear_ed25519_host_key", Data: []byte{9}}},
		Cont:     &rstore.Cont{Hostname: "manet-1", IPAddr: "10.41.1.1", Proto: "static", DHCPConfigured: "1", ROIPConfigured: "0"},
	}
}

func cfg() *rstore.Cfg {
	return &rstore.Cfg{AP: &rstore.AP{SSID: "bat-1", Key: "apkey-01234567", Encryption: "psk2"}, Country: "US", Channel: "42"}
}

var prod = Rom{LabKeys: []string{"ssh-ed25519 AAAAlab lab"}} // a production rom never applies them (Bench false)
var bench = Rom{Bench: true, LabKeys: []string{"ssh-ed25519 AAAAlab lab"}}

// The access face every non-valid verdict shares (§5.1, §6.3).
func lockedAccess(t *testing.T, name string, d Desired, r Rom) {
	t.Helper()
	if d.Root != "!" {
		t.Errorf("%s: root %q", name, d.Root)
	}
	want := []string(nil)
	if r.Bench {
		want = r.LabKeys
	}
	if strings.Join(d.SSHKeys, "|") != strings.Join(want, "|") {
		t.Errorf("%s: ssh keys %v (want %v: lab keys on a bench rom only)", name, d.SSHKeys, want)
	}
	if d.PasswordAuth || d.RootPasswordAuth || !d.OMAuth || d.OMTerminal || d.OMSetup || !d.TTYLogin {
		t.Errorf("%s: doors %+v", name, d)
	}
	if d.Cont != nil || d.HostKeys != nil {
		t.Errorf("%s: continuity from R on a non-valid verdict", name)
	}
}

func TestNonValidIsLocked(t *testing.T) {
	for _, code := range []string{rstore.FactoryPending, "f1", rstore.F5} {
		for _, r := range []Rom{prod, bench} {
			d, err := Compute(code, nil, nil, r)
			if err != nil {
				t.Fatalf("%s: %v", code, err)
			}
			lockedAccess(t, code, d, r)
			if d.Wireless != Locked || d.Mesh != nil || d.AP != nil {
				t.Errorf("%s: wireless %v mesh %v ap %v", code, d.Wireless, d.Mesh, d.AP)
			}
		}
	}
}

// R content must not leak into a non-valid verdict even when the caller has it (e.g. stage 2 turning factory → f5).
func TestNonValidIgnoresR(t *testing.T) {
	d, err := Compute(rstore.F5, auth(t, provstore.Member), cfg(), prod)
	if err != nil {
		t.Fatal(err)
	}
	lockedAccess(t, "f5 with R", d, prod)
	if d.Mesh != nil || d.AP != nil {
		t.Fatal("secrets on f5")
	}
}

// N8: during the F7 trial no public key works and the wireless follows the v1.6 record (converge does not touch it).
func TestF7TrialKeepsWirelessLocksAccess(t *testing.T) {
	d, err := Compute(rstore.F7, nil, nil, prod)
	if err != nil {
		t.Fatal(err)
	}
	lockedAccess(t, "f7", d, prod)
	if d.Wireless != Keep {
		t.Fatalf("wireless %v", d.Wireless)
	}
}

func TestValidMember(t *testing.T) {
	a := auth(t, provstore.Member)
	d, err := Compute(rstore.Valid, a, cfg(), bench)
	if err != nil {
		t.Fatal(err)
	}
	if d.Root != a.Root || strings.Join(d.SSHKeys, "|") != a.SSHKeys[0] {
		t.Fatalf("access %+v (bench lab keys must not be added to a valid node)", d)
	}
	if d.PasswordAuth || d.RootPasswordAuth || !d.OMAuth || d.OMTerminal || d.OMSetup || !d.TTYLogin {
		t.Fatalf("doors %+v", d)
	}
	if d.Wireless != FromR || d.Mesh == nil || d.Mesh.Key != a.Mesh.Key || d.AP == nil || d.RadioOff {
		t.Fatalf("wireless %+v", d)
	}
	if d.Country != "US" || d.Channel != "42" || d.Cont == nil || len(d.HostKeys) != 1 {
		t.Fatalf("cfg / continuity %+v", d)
	}
}

// N32: a claimed node that is not a member has no mesh secret; its AP is on.
func TestValidClaimedNotMember(t *testing.T) {
	a := auth(t, provstore.Claimed)
	d, err := Compute(rstore.Valid, a, cfg(), prod)
	if err != nil {
		t.Fatal(err)
	}
	if d.Mesh != nil {
		t.Fatal("mesh secret on a non-member")
	}
	if d.AP == nil || d.Wireless != FromR {
		t.Fatalf("AP %+v", d)
	}
}

// N11: the operator's radio-off is carried (the secrets stay, the radios stay down).
func TestValidEMCON(t *testing.T) {
	a := auth(t, provstore.Member)
	a.EMCON = true
	d, err := Compute(rstore.Valid, a, cfg(), prod)
	if err != nil || !d.RadioOff {
		t.Fatalf("%+v %v", d, err)
	}
}

// A valid verdict without usable R content, or with a record that is not claimed / member, is an error: converge
// then locks down (f5 internal), never "valid with no keys".
func TestValidNeedsR(t *testing.T) {
	if _, err := Compute(rstore.Valid, nil, cfg(), prod); err == nil {
		t.Error("valid without auth accepted")
	}
	if _, err := Compute(rstore.Valid, auth(t, provstore.Member), nil, prod); err == nil {
		t.Error("valid without cfg accepted")
	}
	for _, st := range []string{provstore.Unclaimed, provstore.Legacy} {
		if _, err := Compute(rstore.Valid, auth(t, st), cfg(), prod); err == nil {
			t.Errorf("valid with a %s record accepted", st)
		}
	}
	a := auth(t, provstore.Member)
	a.Record = []byte{0xa0}
	if _, err := Compute(rstore.Valid, a, cfg(), prod); err == nil {
		t.Error("valid with an undecodable record accepted")
	}
	if _, err := Compute("open", nil, nil, prod); err == nil {
		t.Error("unknown verdict accepted")
	}
}
