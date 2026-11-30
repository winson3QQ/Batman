package rstore

// PR 3 B1 — the write side of R (docs/design/255-state-layout.md §7 steps 2–7, §3 generation numbers / keep set /
// lkg, §12 R format version). Trace: §5 "R 格式版本 n" (N17), §6 "只有 helper 寫 R" (the writer itself), N6 (power
// loss at every step: old or new generation, never broken; leftovers cleaned by the next commit). Written before
// the code (TDD, owner 2026-11-30).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func gens(t *testing.T, v2 string) []string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(v2, "gen-*"))
	var out []string
	for _, p := range m {
		out = append(out, filepath.Base(p))
	}
	sort.Strings(out)
	return out
}

func factoryRoot(t *testing.T, lastGen uint64) (string, string) {
	t.Helper()
	r, v2 := root(t)
	must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", fmt.Sprintf("factory %d", lastGen)), 0o600))
	return r, v2
}

func TestCommitFromFactory(t *testing.T) {
	r, v2 := factoryRoot(t, 0)
	g, err := Commit(r, goodAuth(), goodCfg())
	if err != nil || g != 1 {
		t.Fatalf("gen %d %v", g, err)
	}
	v := Stage1(r, live(testID, nil))
	if v.Code != Valid || v.Gen != 1 {
		t.Fatalf("after commit: %+v", v)
	}
	dst := t.TempDir()
	if err := CopyGen(r, 1, v.Sha, dst); err != nil {
		t.Fatalf("committed generation does not copy: %v", err)
	}
	a, _, _ := LoadWork(dst)
	if a.Root != goodAuth().Root {
		t.Fatal("auth content differs")
	}
	man, _ := os.ReadFile(filepath.Join(v2, "gen-1", "MANIFEST"))
	if !strings.HasPrefix(string(man), "parent "+sha256Hex([]byte("factory 0"))+"\n") {
		t.Fatalf("MANIFEST parent line: %q", strings.SplitN(string(man), "\n", 2)[0])
	}
	if _, err := os.Stat(filepath.Join(v2, ".stage")); err == nil {
		if m, _ := os.ReadDir(filepath.Join(v2, ".stage")); len(m) != 0 {
			t.Fatalf(".stage left: %v", m)
		}
	}
	for _, p := range []string{"HEAD", "gen-1", "gen-1/auth.cbor", "gen-1/MANIFEST"} {
		st, _ := os.Stat(filepath.Join(v2, p))
		if st.IsDir() && st.Mode().Perm() != 0o700 || !st.IsDir() && st.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v", p, st.Mode())
		}
	}
}

// §3: n = max(HEAD's N, last_gen, every gen-* on disk) + 1 — numbers only go up (an orphan or a TF-kept last_gen
// pushes it on).
func TestGenerationNumbers(t *testing.T) {
	r, v2 := factoryRoot(t, 7)
	if g, err := Commit(r, goodAuth(), goodCfg()); err != nil || g != 8 {
		t.Fatalf("after factory 7: gen %d %v", g, err)
	}
	mkGen(t, v2, 12, "orphan") // an orphan from a cut commit
	if g, err := Commit(r, goodAuth(), goodCfg()); err != nil || g != 13 {
		t.Fatalf("with an orphan gen-12: gen %d %v", g, err)
	}
	// the orphan was reclaimed (not in the keep set), the previous HEAD generation too (no lkg)
	if got := strings.Join(gens(t, v2), ","); got != "gen-13" {
		t.Fatalf("generations left %s", got)
	}
}

// §7 step 2 / §3 keep set: leftovers are removed, the HEAD generation and the lkg generation stay; identity, lkg,
// wtxn and .t16-progress are never touched; a leftover reset-progress goes once HEAD is a generation.
func TestCommitCleansAndKeeps(t *testing.T) {
	r, v2 := factoryRoot(t, 0)
	g1, _ := Commit(r, goodAuth(), goodCfg())
	must(t, SetLKG(r, g1)) // g1 proven (join-proof) while it was HEAD
	g2, _ := Commit(r, goodAuth(), goodCfg())
	must(t, os.MkdirAll(filepath.Join(v2, ".stage", "gen-99"), 0o700))
	must(t, os.WriteFile(filepath.Join(v2, "HEAD.tmp"), []byte("junk"), 0o600))
	must(t, os.WriteFile(filepath.Join(v2, "wtxn"), []byte("txn\n"), 0o600))
	must(t, os.WriteFile(filepath.Join(v2, ".t16-progress"), []byte("p\n"), 0o600))
	must(t, os.WriteFile(filepath.Join(v2, "reset-progress"), []byte("reset 1\n"), 0o600))
	g3, err := Commit(r, goodAuth(), goodCfg())
	if err != nil || g3 != g2+1 {
		t.Fatalf("gen %d %v", g3, err)
	}
	want := fmt.Sprintf("gen-%d,gen-%d", g1, g3) // lkg + HEAD; g2 reclaimed
	if got := strings.Join(gens(t, v2), ","); got != want {
		t.Fatalf("generations %s, want %s", got, want)
	}
	for _, p := range []string{"identity/node_id", "lkg", "wtxn", ".t16-progress"} {
		if _, err := os.Stat(filepath.Join(v2, p)); err != nil {
			t.Fatalf("%s touched: %v", p, err)
		}
	}
	for _, p := range []string{"HEAD.tmp", ".stage/gen-99", "reset-progress"} {
		if _, err := os.Lstat(filepath.Join(v2, p)); err == nil {
			t.Fatalf("%s left", p)
		}
	}
}

// A HEAD the writer cannot read is never written over (fail closed: F5 needs a person, not a silent overwrite).
func TestCommitRefusesUnreadableR(t *testing.T) {
	for name, setup := range map[string]func(v2 string){
		"no HEAD": func(v2 string) { os.Remove(filepath.Join(v2, "HEAD")) },
		"broken sum": func(v2 string) {
			os.WriteFile(filepath.Join(v2, "HEAD"), []byte("batman-r 1\nfactory 0\nsum 0000000000000000\n"), 0o600)
		},
		"newer format": func(v2 string) { os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 2", "factory 0"), 0o600) },
		"gen missing": func(v2 string) {
			os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", "gen 4 "+sumHex([]byte("x"))), 0o600)
		},
	} {
		r, v2 := factoryRoot(t, 0)
		setup(v2)
		before, _ := os.ReadFile(filepath.Join(v2, "HEAD"))
		if _, err := Commit(r, goodAuth(), goodCfg()); err == nil {
			t.Errorf("%s: committed", name)
		}
		after, _ := os.ReadFile(filepath.Join(v2, "HEAD"))
		if string(before) != string(after) {
			t.Errorf("%s: HEAD changed", name)
		}
	}
	// invalid content is refused before anything is written
	r, v2 := factoryRoot(t, 0)
	bad := goodAuth()
	bad.Root = "root:x"
	if _, err := Commit(r, bad, goodCfg()); err == nil {
		t.Fatal("invalid auth committed")
	}
	if len(gens(t, v2)) != 0 {
		t.Fatal("a generation was written for invalid content")
	}
}

// N6 (offline half): a power cut at every step boundary leaves R at the old or the new generation — never broken —
// and the next commit succeeds and cleans up. The fault hook stops the commit exactly there.
func TestCommitCutAtEveryStep(t *testing.T) {
	for _, step := range CommitSteps {
		t.Run(step, func(t *testing.T) {
			r, v2 := factoryRoot(t, 0)
			g1, err := Commit(r, goodAuth(), goodCfg())
			if err != nil {
				t.Fatal(err)
			}
			cut := errors.New("power cut")
			faultAt = func(s string) error {
				if s == step {
					return cut
				}
				return nil
			}
			defer func() { faultAt = nil }()
			_, err = Commit(r, goodAuth(), goodCfg())
			faultAt = nil
			if !errors.Is(err, cut) {
				t.Fatalf("the fault at %s did not stop the commit: %v", step, err)
			}
			v := Stage1(r, live(testID, nil))
			if v.Code != Valid || (v.Gen != g1 && v.Gen != g1+1) {
				t.Fatalf("after a cut at %s: %+v", step, v)
			}
			g3, err := Commit(r, goodAuth(), goodCfg())
			if err != nil {
				t.Fatalf("the next commit after a cut at %s: %v", step, err)
			}
			if v := Stage1(r, live(testID, nil)); v.Code != Valid || v.Gen != g3 {
				t.Fatalf("after recovery: %+v", v)
			}
			if got := strings.Join(gens(t, v2), ","); got != fmt.Sprintf("gen-%d", g3) {
				t.Fatalf("leftovers after recovery: %s", got)
			}
			if _, err := os.Lstat(filepath.Join(v2, "HEAD.tmp")); err == nil {
				t.Fatal("HEAD.tmp left after recovery")
			}
		})
	}
}

// lkg (§3, §12): one line, written only when it changes; points at a generation that exists.
func TestSetLKG(t *testing.T) {
	r, v2 := factoryRoot(t, 0)
	g, _ := Commit(r, goodAuth(), goodCfg())
	must(t, SetLKG(r, g))
	if b, _ := os.ReadFile(filepath.Join(v2, "lkg")); string(b) != fmt.Sprintf("%d\n", g) {
		t.Fatalf("lkg %q", b)
	}
	st1, _ := os.Stat(filepath.Join(v2, "lkg"))
	must(t, SetLKG(r, g))
	st2, _ := os.Stat(filepath.Join(v2, "lkg"))
	if !st1.ModTime().Equal(st2.ModTime()) || os.SameFile(st1, st2) == false {
		t.Fatal("lkg rewritten with the same value")
	}
	if err := SetLKG(r, g+5); err == nil {
		t.Fatal("lkg pointing at a missing generation accepted")
	}
}

// §7 step 2: reset-progress is removed only when HEAD is a generation. With HEAD at factory it is T8 / TF's own
// progress and must survive a commit (else stage 2 would run early and finish nothing).
func TestCommitKeepsResetProgressOnFactory(t *testing.T) {
	r, v2 := factoryRoot(t, 3)
	must(t, os.WriteFile(filepath.Join(v2, "reset-progress"), []byte("reset 4\n"), 0o600))
	if _, err := Commit(r, goodAuth(), goodCfg()); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(v2, "reset-progress")); err != nil || string(b) != "reset 4\n" {
		t.Fatalf("reset-progress removed or changed on a factory HEAD: %q %v", b, err)
	}
}
