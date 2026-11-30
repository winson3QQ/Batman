package stage2

// Design §6.2 "guardian 的補啟動" (review v6 A B1): on a new-overlay boot the guardians are started only once, at S10,
// where the gate refuses them; the S89 helper starts every guardian that is enabled (an S link), not running and
// has no firstload latch (firstload starts those itself, v6 A m1 / B m5). Only for a verdict the gate allows
// payloads on (valid, f7). Written before the code (TDD, owner 2026-11-30).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tree(t *testing.T) (root, rundir string) {
	t.Helper()
	root = t.TempDir()
	rundir = filepath.Join(root, "run")
	for _, d := range []string{"etc/init.d", "etc/rc.d", "run"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"batman-payload-ots", "batman-payload-cam", "batman-payload-off", "batman-payload-run", "dropbear", "batman-ots-firstload"} {
		os.WriteFile(filepath.Join(root, "etc/init.d", n), []byte("#!/bin/sh\n"), 0o755)
	}
	for _, n := range []string{"S99batman-payload-ots", "S99batman-payload-cam", "S99batman-payload-run", "S19dropbear"} {
		os.Symlink("../init.d/"+strings.TrimPrefix(n, n[:3]), filepath.Join(root, "etc/rc.d", n))
	}
	// cam has a firstload latch this boot
	os.WriteFile(filepath.Join(rundir, "batman-firstload-cam.latch"), nil, 0o600)
	return root, rundir
}

func TestGuardiansToStart(t *testing.T) {
	root, rd := tree(t)
	running := func(n string) bool { return n == "batman-payload-run" }
	got := GuardiansToStart(root, rd, "valid", running)
	if strings.Join(got, ",") != "batman-payload-ots" {
		t.Fatalf("got %v: want only the enabled, not running, unlatched guardian (ots); not cam (latch), off (not enabled), run (running), not other services", got)
	}
	if got := GuardiansToStart(root, rd, "f7", running); strings.Join(got, ",") != "batman-payload-ots" {
		t.Fatalf("f7: %v", got)
	}
	for _, c := range []string{"factory-pending", "f1", "f5"} {
		if got := GuardiansToStart(root, rd, c, running); len(got) != 0 {
			t.Fatalf("%s: %v (the gate refuses payloads there)", c, got)
		}
	}
}

// A symlinked latch or init in an unexpected place does not count; only regular init scripts named
// batman-payload-<tenant> with a plain tenant name are considered.
func TestGuardiansIgnoresOddNames(t *testing.T) {
	root, rd := tree(t)
	os.WriteFile(filepath.Join(root, "etc/init.d", "batman-payload-a b"), []byte("x"), 0o755)
	os.Symlink("../init.d/batman-payload-a b", filepath.Join(root, "etc/rc.d", "S99batman-payload-a b"))
	got := GuardiansToStart(root, rd, "valid", func(string) bool { return false })
	if strings.Join(got, ",") != "batman-payload-ots,batman-payload-run" {
		t.Fatalf("got %v", got)
	}
}
