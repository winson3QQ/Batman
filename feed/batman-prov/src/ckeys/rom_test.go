package ckeys

// Trace: design §6.2 "bench rom：非 valid 時 dropbear 只收 lab 公鑰" and the bench / production split by the existing
// BATMAN_BENCH_TRUST stamp (release-key-254). Read from /rom only (the overlay is never an input). Written before the
// code (TDD, owner 2026-11-30).

import (
	"os"
	"path/filepath"
	"testing"
)

func romTree(t *testing.T, build, keys string) string {
	t.Helper()
	r := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(r, "etc"), 0o755))
	must(t, os.MkdirAll(filepath.Join(r, "usr/share/batman"), 0o755))
	if build != "" {
		must(t, os.WriteFile(filepath.Join(r, "etc/batman-build"), []byte(build), 0o644))
	}
	if keys != "" {
		must(t, os.WriteFile(filepath.Join(r, "usr/share/batman/lab-authorized-keys"), []byte(keys), 0o644))
	}
	return r
}

const lab = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIlab lab@bench\n"

func TestLoadRomBench(t *testing.T) {
	r, err := LoadRom(romTree(t, "BATMAN_VERSION=1.6.0.bench\nBATMAN_BENCH_TRUST=T\n", lab))
	if err != nil || !r.Bench || len(r.LabKeys) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestLoadRomProduction(t *testing.T) {
	for name, build := range map[string]string{
		"no stamp":      "BATMAN_VERSION=1.6.0\n",
		"other value":   "BATMAN_BENCH_TRUST=P\n",
		"commented":     "#BATMAN_BENCH_TRUST=T\n",
		"no build file": "",
	} {
		r, _ := LoadRom(romTree(t, build, lab))
		if r.Bench || len(r.LabKeys) != 0 {
			t.Errorf("%s: %+v (a production rom never carries lab keys into the doors)", name, r)
		}
	}
}

// One bad line → no lab keys at all (fail closed), and the error says so.
func TestLoadRomBadKeysFile(t *testing.T) {
	r, err := LoadRom(romTree(t, "BATMAN_BENCH_TRUST=T\n", lab+"command=\"sh\" ssh-ed25519 AAAA x\n"))
	if err == nil || len(r.LabKeys) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = LoadRom(romTree(t, "BATMAN_BENCH_TRUST=T\n", ""))
	if err == nil || len(r.LabKeys) != 0 {
		t.Fatalf("bench without a keys file: %+v %v (must be reported: the bench node would be unreachable)", r, err)
	}
	r, err = LoadRom(romTree(t, "BATMAN_BENCH_TRUST=T\n", "\n\n"))
	if err == nil || len(r.LabKeys) != 0 {
		t.Fatalf("bench with an empty keys file: %+v %v", r, err)
	}
}
