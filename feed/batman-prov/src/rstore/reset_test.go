package rstore

// #255 ⑦ owner factory reset (docs/design/255-owner-reset.md §3.3, §3.4, §6; trace 255-owner-reset-trace.md R9, R21,
// R23, R29, R40, R43): the three writes of a reset — the commit (reset-progress, then HEAD gen N -> factory N: the
// single commit point), the reclaim of every generation at the next boot, and the removal of reset-progress last.
// Written before the code.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const resetBoot = "0b6c1c9e-1f3a-4c55-9d8e-2a7b3c4d5e6f"

// claimedRoot: R with one committed generation (gen 1).
func claimedRoot(t *testing.T) (string, string, string) {
	t.Helper()
	r, v2 := factoryRoot(t, 0)
	if _, err := cm(r, goodAuth(), goodCfg()); err != nil {
		t.Fatal(err)
	}
	base, err := HeadBase(r)
	must(t, err)
	return r, v2, base
}

// R9: reset-progress first, then HEAD; HEAD's line 2 becomes "factory N" with a good sum; S11 reads it as
// factory-pending with a reset to finish. The generation stays on disk until the finisher reclaims it.
func TestResetCommit(t *testing.T) {
	r, v2, base := claimedRoot(t)
	lg, err := ResetCommit(r, base, resetBoot)
	if err != nil || lg != 1 {
		t.Fatalf("ResetCommit: %d %v", lg, err)
	}
	if b, _ := os.ReadFile(filepath.Join(v2, "HEAD")); string(b) != string(head("batman-r 1", "factory 1")) {
		t.Fatalf("HEAD %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(v2, "reset-progress")); string(b) != "batman-reset 1\nkind owner\nboot "+resetBoot+"\n" {
		t.Fatalf("reset-progress %q", b)
	}
	if st, _ := os.Stat(filepath.Join(v2, "reset-progress")); st.Mode().Perm() != 0o600 {
		t.Fatalf("reset-progress mode %v", st.Mode())
	}
	v := Stage1(r, live(testID, nil))
	if v.Code != FactoryPending || !v.ResetPending || v.LastGen != 1 {
		t.Fatalf("stage 1 after the reset commit: %+v", v)
	}
	if b, a, c, err := ReadHead(r); err != nil || b != "factory 1" || a != nil || c != nil {
		t.Fatalf("ReadHead: %q %v %v %v", b, a, c, err)
	}
	if g := gens(t, v2); len(g) != 1 || g[0] != "gen-1" {
		t.Fatalf("generations after the commit (the finisher reclaims them): %v", g)
	}
	for _, p := range []string{"HEAD.tmp", "reset-progress.tmp"} {
		if fileExists(filepath.Join(v2, p)) {
			t.Fatalf("%s left", p)
		}
	}
}

// Only a claimed generation is reset; a moved HEAD is stale (compare and swap, as Commit).
func TestResetCommitRefuses(t *testing.T) {
	r, v2 := factoryRoot(t, 3)
	if _, err := ResetCommit(r, "factory 3", resetBoot); err == nil {
		t.Fatal("a factory HEAD was reset")
	}
	if fileExists(filepath.Join(v2, "reset-progress")) {
		t.Fatal("reset-progress written on a refused reset")
	}
	r, v2, base := claimedRoot(t)
	if _, err := cm(r, goodAuth(), goodCfg()); err != nil { // HEAD moves to gen 2
		t.Fatal(err)
	}
	if _, err := ResetCommit(r, base, resetBoot); !errors.Is(err, ErrStale) {
		t.Fatalf("stale base: %v", err)
	}
	if fileExists(filepath.Join(v2, "reset-progress")) {
		t.Fatal("reset-progress written on a stale reset")
	}
	must(t, os.WriteFile(filepath.Join(v2, "HEAD"), []byte("garbage\n"), 0o600))
	if _, err := ResetCommit(r, base, resetBoot); err == nil {
		t.Fatal("a broken HEAD was written over")
	}
}

// R40 / §6: a cut before the HEAD rename leaves the node claimed (stage 1 valid, the same generation); the next
// commit removes what the cut left (reset-progress, its tmp, HEAD.tmp). A cut at any step, then the reset again.
func TestResetCommitCutAtEveryStep(t *testing.T) {
	for _, st := range ResetSteps {
		t.Run(st, func(t *testing.T) {
			r, v2, base := claimedRoot(t)
			faultAt = func(s string) error {
				if s == st {
					return errors.New("cut")
				}
				return nil
			}
			_, err := ResetCommit(r, base, resetBoot)
			faultAt = nil
			if err == nil {
				t.Fatal("the cut commit returned no error")
			}
			if v := Stage1(r, live(testID, nil)); v.Code != Valid || v.Gen != 1 {
				t.Fatalf("after a cut at %s the node is not claimed any more: %+v", st, v)
			}
			// the order: by the time HEAD.tmp is written reset-progress is in place
			if st == "reset-head-tmp" || st == "reset-head-rename" {
				if !fileExists(filepath.Join(v2, "reset-progress")) {
					t.Fatalf("cut at %s: reset-progress is not there yet (it must be written before HEAD)", st)
				}
			}
			// R21: an ordinary commit cleans up
			if _, err := cm(r, goodAuth(), goodCfg()); err != nil {
				t.Fatal(err)
			}
			for _, p := range []string{"reset-progress", "reset-progress.tmp", "HEAD.tmp"} {
				if fileExists(filepath.Join(v2, p)) {
					t.Fatalf("cut at %s: %s survived the next commit", st, p)
				}
			}
			// and the reset still works afterwards
			base2, _ := HeadBase(r)
			if lg, err := ResetCommit(r, base2, resetBoot); err != nil || lg != 2 {
				t.Fatalf("reset after the cut: %d %v", lg, err)
			}
		})
	}
}

// R23: the finisher's reclaim removes every generation and every leftover; identity/, HEAD and reset-progress stay.
// It runs only on a factory HEAD.
func TestResetReclaim(t *testing.T) {
	r, v2, base := claimedRoot(t)
	if err := ResetReclaim(r); err == nil {
		t.Fatal("reclaim ran on a claimed HEAD")
	}
	if g := gens(t, v2); len(g) != 1 {
		t.Fatalf("a refused reclaim removed generations: %v", g)
	}
	if _, err := ResetCommit(r, base, resetBoot); err != nil {
		t.Fatal(err)
	}
	mkGen(t, v2, 9, "orphan")
	must(t, os.MkdirAll(filepath.Join(v2, ".stage", "gen-10"), 0o700))
	must(t, os.WriteFile(filepath.Join(v2, "HEAD.tmp"), []byte("x"), 0o600))
	must(t, os.WriteFile(filepath.Join(v2, "reset-progress.tmp"), []byte("x"), 0o600))
	must(t, EnsureIdentity(r, testID))
	for i := 0; i < 2; i++ { // twice: every step can be done again (R43)
		if err := ResetReclaim(r); err != nil {
			t.Fatalf("reclaim %d: %v", i, err)
		}
		if g := gens(t, v2); len(g) != 0 {
			t.Fatalf("generations left: %v", g)
		}
		for _, p := range []string{".stage", "HEAD.tmp", "reset-progress.tmp"} {
			if fileExists(filepath.Join(v2, p)) {
				t.Fatalf("%s left", p)
			}
		}
		for _, p := range []string{"HEAD", "reset-progress", "identity/node_id"} {
			if !fileExists(filepath.Join(v2, p)) {
				t.Fatalf("%s removed by the reclaim", p)
			}
		}
	}
	if v := Stage1(r, live(testID, nil)); v.Code != FactoryPending || !v.ResetPending {
		t.Fatalf("after the reclaim: %+v", v)
	}
}

// R29: reset-progress goes last; without it the node is plain factory-pending (stage 2 then opens it). Removing it
// twice is not an error; it is removed only on a factory HEAD.
func TestResetDone(t *testing.T) {
	r, v2, base := claimedRoot(t)
	must(t, os.WriteFile(filepath.Join(v2, "reset-progress"), []byte("x"), 0o600))
	if err := ResetDone(r); err == nil {
		t.Fatal("ResetDone ran on a claimed HEAD")
	}
	must(t, os.Remove(filepath.Join(v2, "reset-progress")))
	if _, err := ResetCommit(r, base, resetBoot); err != nil {
		t.Fatal(err)
	}
	must(t, ResetReclaim(r))
	must(t, ResetDone(r))
	must(t, ResetDone(r))
	v := Stage1(r, live(testID, nil))
	if v.Code != FactoryPending || v.ResetPending || v.LastGen != 1 {
		t.Fatalf("after ResetDone: %+v", v)
	}
	// the next claim takes a higher number than anything the old owner had (numbers only go up)
	if g, err := cm(r, goodAuth(), goodCfg()); err != nil || g != 2 {
		t.Fatalf("claim after the reset: gen %d %v", g, err)
	}
}

// S8 (private trace) / §18: reset-progress holds no secret and nothing of the owner — three fixed lines.
func TestResetProgressHoldsNoOwnerData(t *testing.T) {
	r, v2, base := claimedRoot(t)
	if _, err := ResetCommit(r, base, resetBoot); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(v2, "reset-progress"))
	l := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(l) != 3 || l[0] != "batman-reset 1" || l[1] != "kind owner" || l[2] != "boot "+resetBoot {
		t.Fatalf("reset-progress lines: %q", l)
	}
}
