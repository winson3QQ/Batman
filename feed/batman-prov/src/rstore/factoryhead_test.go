package rstore

// T1 / T2 (trace §4: "T2 第一次開機 | N18"): the card image writes R's factory HEAD on p5
// (scripts/r-factory-head.sh, called by scripts/build-ab-image.sh). Stage 1 must read what that script writes as
// factory-pending (last_gen 0), and the script must refuse a partition that already holds R. The script runs with
// the system sh; written before the script (TDD, owner 2026-11-30).

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func factoryScript(t *testing.T) string {
	t.Helper()
	_, here, _, _ := runtime.Caller(0)
	p := filepath.Join(filepath.Dir(here), "..", "..", "..", "..", "scripts", "r-factory-head.sh")
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("no %s: %v", p, err)
	}
	return p
}

func TestFactoryHeadScript(t *testing.T) {
	s := factoryScript(t)
	mp := t.TempDir()
	if out, err := exec.Command("sh", s, mp).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	v := Stage1(mp, live(testID, nil))
	if v.Code != FactoryPending || v.LastGen != 0 || v.ResetPending {
		t.Fatalf("a new card reads %+v, want factory-pending last_gen 0", v)
	}
	st, err := os.Stat(filepath.Join(mp, "v2", "HEAD"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("HEAD %v %v", st, err)
	}
	if _, err := os.Stat(filepath.Join(mp, "v2", "HEAD.tmp")); err == nil {
		t.Fatal("HEAD.tmp left")
	}
	// a partition that already holds R is never written over
	if err := exec.Command("sh", s, mp).Run(); err == nil {
		t.Fatal("second run accepted (would overwrite R)")
	}
	mp2 := t.TempDir()
	os.Symlink("/nonexistent", filepath.Join(mp2, "v2"))
	if err := exec.Command("sh", s, mp2).Run(); err == nil {
		t.Fatal("a v2 symlink accepted")
	}
}
