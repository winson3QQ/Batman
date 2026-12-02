package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"batman-prov/stage2"
)

// Security re-review r3 (#455 A MAJOR, reproduced on 47ee build 41): prov-state field 3 (last_known_state) is #255
// stage 2's witness of the state BEFORE this boot. SL-3 S7: the only prov-state writer left at boot is the helper's
// R-fed writeProvState (boot.Run and 99zz are gone); it keeps field 3 and never creates the line — else stage 2 reads
// a witness made from this boot and opens the node to any claimer (F1) instead of F5 factory-untrusted.
func TestProvStateWitnessKeptByTheBootWriter(t *testing.T) {
	const claimedLine = "0ld helper claimed claimed - today\n"
	decide := func(st string) stage2.Kind {
		return stage2.Decide(stage2.Inputs{Code: "factory-pending", P6Mounted: true,
			ProvState: func() ([]byte, error) { return os.ReadFile(filepath.Join(st, "prov-state")) }}).Kind
	}
	st := t.TempDir()
	os.WriteFile(filepath.Join(st, "prov-state"), []byte(claimedLine), 0o600)
	v, me := provStateOf("f1", "", func() string { return "" })
	if err := writeProvState(st, "thisboot", v, me); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(st, "prov-state"))
	if f := strings.Fields(string(b)); len(f) != 6 || f[0] != "thisboot" || f[1] != "helper" || f[2] != "claimed" || f[3] != "unclaimed" || f[5] != "0" {
		t.Fatalf("line %q: want this boot, helper, field 3 kept (claimed), this boot's verdict and mesh_expect", b)
	}
	if k := decide(st); k != stage2.F5 {
		t.Fatalf("stage 2 after the boot writer: %v, want F5", k)
	}

	empty := t.TempDir()
	if err := writeProvState(empty, "thisboot", "unclaimed", "0"); err == nil {
		t.Fatal("no error without a line")
	}
	if _, err := os.Stat(filepath.Join(empty, "prov-state")); !os.IsNotExist(err) {
		t.Fatalf("created a prov-state on a new card (%v): stage 2 must see none -> F1", err)
	}
	if k := decide(empty); k != stage2.F1 {
		t.Fatalf("stage 2 on a new card: %v, want F1", k)
	}
	for _, bad := range []string{"", "a b c\n", "a helper claimed claimed - today\nextra\n", "a helper claimed claimed - today"} {
		os.WriteFile(filepath.Join(empty, "prov-state"), []byte(bad), 0o600)
		if _, ok := keptLastKnown(filepath.Join(empty, "prov-state")); ok {
			t.Fatalf("keptLastKnown accepted %q", bad)
		}
		if err := writeProvState(empty, "thisboot", "unclaimed", "0"); err == nil {
			t.Fatalf("writeProvState accepted the malformed line %q", bad)
		}
		if b, _ := os.ReadFile(filepath.Join(empty, "prov-state")); string(b) != bad {
			t.Fatalf("malformed line %q rewritten to %q: it must be left as it is", bad, b)
		}
	}
}

// D3: fields 4 / 6 from this boot's settled R verdict and R's record (autocommit's OTA gate reads them)
func TestProvStateFromR(t *testing.T) {
	key := func(k string) func() string { return func() string { return k } }
	for _, tc := range []struct{ code, state, key, v, me string }{
		{"f1", "", "", "unclaimed", "0"},
		{"valid", "member", "k", "member", "radio"},
		{"valid", "claimed", "realkey", "claimed", "today"},
		{"valid", "claimed", placeholder, "claimed", "0"},
		{"factory-pending", "", "", "unknown(factory-pending)", "today"},
		{"f5", "claimed", "", "unknown(f5)", "today"},
		{"valid", "", "", "unknown(valid)", "today"},
	} {
		if v, me := provStateOf(tc.code, tc.state, key(tc.key)); v != tc.v || me != tc.me {
			t.Fatalf("%+v: got %s %s", tc, v, me)
		}
	}
}

// settledRunDir: a RUNDIR whose verdict is settled this boot with code
func settledRunDir(t *testing.T, code string) string {
	rd := t.TempDir()
	os.WriteFile(filepath.Join(rd, "verdict"), []byte("v1 "+bootID()+" "+code+"\n"), 0o600)
	os.WriteFile(filepath.Join(rd, "converged"), []byte(bootID()+"\n"), 0o600)
	return rd
}
