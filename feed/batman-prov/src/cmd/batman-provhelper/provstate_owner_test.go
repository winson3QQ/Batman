package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"batman-prov/boot"
	"batman-prov/provstore"
	"batman-prov/stage2"
)

// Security re-review r3 (#455 A MAJOR, reproduced on 47ee build 41): prov-state field 3 (last_known_state) is #255
// stage 2's witness of the state BEFORE this boot. A p5 rolled back to factory with an unclaimed v1 area must not be
// able to rewrite it through the v1 writers (99zz at S10 from 96's restore, the helper's reconcile at S89) — else
// stage 2 reads "unclaimed" and opens the node to any claimer (F1) instead of F5 factory-untrusted.
func TestProvStateWitnessKeptByV1Writers(t *testing.T) {
	const claimedLine = "0ld helper claimed claimed - today\n"
	decide := func(st string) stage2.Kind {
		return stage2.Decide(stage2.Inputs{Code: "factory-pending", P6Mounted: true,
			ProvState: func() ([]byte, error) { return os.ReadFile(filepath.Join(st, "prov-state")) }}).Kind
	}
	t.Run("99zz", func(t *testing.T) {
		st := t.TempDir()
		os.WriteFile(filepath.Join(st, "prov-state"), []byte(claimedLine), 0o600)
		firstbootProvState(st, "thisboot", "unclaimed", "0")
		b, _ := os.ReadFile(filepath.Join(st, "prov-state"))
		if f := strings.Fields(string(b)); len(f) != 6 || f[0] != "thisboot" || f[1] != "99zz" || f[2] != "claimed" || f[3] != "unclaimed" || f[5] != "0" {
			t.Fatalf("99zz line %q: want this boot, 99zz, field 3 kept (claimed), this boot's verdict and mesh_expect", b)
		}
		if k := decide(st); k != stage2.F5 {
			t.Fatalf("stage 2 after 99zz: %v, want F5", k)
		}
	})
	t.Run("99zz-new-card", func(t *testing.T) {
		st := t.TempDir()
		firstbootProvState(st, "thisboot", "unclaimed", "0")
		if _, err := os.Stat(filepath.Join(st, "prov-state")); !os.IsNotExist(err) {
			t.Fatalf("99zz created a prov-state on a new card (%v): stage 2 must see none -> F1", err)
		}
		if k := decide(st); k != stage2.F1 {
			t.Fatalf("stage 2 on a new card: %v, want F1", k)
		}
	})
	for _, code := range []string{"factory-pending", "f1", "f5", "valid"} {
		t.Run("reconcile-"+code, func(t *testing.T) {
			rd, st := settledRunDir(t, code), t.TempDir()
			os.WriteFile(filepath.Join(st, "prov-state"), []byte(claimedLine), 0o600)
			e := bootEnv(provstore.Paths{RunDir: rd, State: st})
			if e.OwnsLastKnown == nil || e.OwnsLastKnown() {
				t.Fatalf("%s: the reconcile owns field 3", code)
			}
			if k := decide(st); k != stage2.F5 {
				t.Fatalf("%s: stage 2 %v, want F5", code, k)
			}
		})
	}
	t.Run("reconcile-f7", func(t *testing.T) {
		e := bootEnv(provstore.Paths{RunDir: settledRunDir(t, "f7"), State: t.TempDir()})
		if e.OwnsLastKnown == nil || !e.OwnsLastKnown() {
			t.Fatal("f7: v1.6 still owns the state — the reconcile must write field 3")
		}
	})
	_ = boot.KeptLastKnown
}

// settledRunDir: a RUNDIR whose verdict is settled this boot with code
func settledRunDir(t *testing.T, code string) string {
	rd := t.TempDir()
	os.WriteFile(filepath.Join(rd, "verdict"), []byte("v1 "+bootID()+" "+code+"\n"), 0o600)
	os.WriteFile(filepath.Join(rd, "converged"), []byte(bootID()+"\n"), 0o600)
	return rd
}
