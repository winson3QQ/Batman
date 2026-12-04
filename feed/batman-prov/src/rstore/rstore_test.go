package rstore

// N3 (docs/design/255-state-layout-trace.md §2): the stage-1 verdict from R alone. Each case builds a p5 root in a
// temp dir; read errors are injected through readFile. Written before the code (TDD, owner 2026-11-30).

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

const testID = "node-0123456789abcdef"

func sumHex(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// mkGen writes gen-<n> (auth.cbor, cfg.cbor, MANIFEST) and returns sha256(MANIFEST).
func mkGen(t *testing.T, v2 string, n uint64, parent string) string {
	t.Helper()
	d := filepath.Join(v2, fmt.Sprintf("gen-%d", n))
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	auth, cfg := []byte("auth-"+fmt.Sprint(n)), []byte("cfg-"+fmt.Sprint(n))
	must(t, os.WriteFile(filepath.Join(d, "auth.cbor"), auth, 0o600))
	must(t, os.WriteFile(filepath.Join(d, "cfg.cbor"), cfg, 0o600))
	man := []byte(fmt.Sprintf("parent %s\n%s auth.cbor\n%s cfg.cbor\n", parent, sumHex(auth), sumHex(cfg)))
	must(t, os.WriteFile(filepath.Join(d, "MANIFEST"), man, 0o600))
	return sumHex(man)
}

// head renders HEAD with a correct sum line.
func head(version, line2 string) []byte {
	body := version + "\n" + line2 + "\n"
	return []byte(body + "sum " + sumHex([]byte(body))[:16] + "\n")
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// root makes a p5 root with /v2/identity/node_id = testID.
func root(t *testing.T) (string, string) {
	t.Helper()
	r := t.TempDir()
	v2 := filepath.Join(r, "v2")
	must(t, os.MkdirAll(filepath.Join(v2, "identity"), 0o700))
	must(t, os.WriteFile(filepath.Join(v2, "identity", "node_id"), []byte(testID+"\n"), 0o600))
	return r, v2
}

func live(id string, err error) func() (string, error) {
	return func() (string, error) { return id, err }
}

func TestValidGen(t *testing.T) {
	r, v2 := root(t)
	s := mkGen(t, v2, 7, "factory")
	must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", fmt.Sprintf("gen 7 %s", s)), 0o600))
	v := Stage1(r, live(testID, nil))
	if v.Code != Valid || v.Gen != 7 {
		t.Fatalf("want valid gen 7, got %+v", v)
	}
}

// Security re-review #455 (A m1 / B MINOR-1): p5 comes from a card someone may have had in their hands. Stage 1 runs
// as root and must not follow a symlink, block on a FIFO or read a huge file: each is f5 unreadable, promptly.
func TestHostileFilesAreUnreadable(t *testing.T) {
	stage := func(t *testing.T, r string) Verdict {
		t.Helper()
		ch := make(chan Verdict, 1)
		go func() { ch <- Stage1(r, live(testID, nil)) }()
		select {
		case v := <-ch:
			return v
		case <-time.After(3 * time.Second):
			t.Fatal("stage 1 blocked")
		}
		return Verdict{}
	}
	valid := func(t *testing.T) (string, string) {
		r, v2 := root(t)
		s := mkGen(t, v2, 7, "factory")
		must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", fmt.Sprintf("gen 7 %s", s)), 0o600))
		return r, v2
	}
	t.Run("symlinked HEAD", func(t *testing.T) {
		r, v2 := valid(t)
		must(t, os.Rename(filepath.Join(v2, "HEAD"), filepath.Join(r, "elsewhere")))
		must(t, os.Symlink(filepath.Join(r, "elsewhere"), filepath.Join(v2, "HEAD")))
		if v := stage(t, r); v.Code != F5 || v.Reason != ReasonUnreadable {
			t.Fatalf("got %+v", v)
		}
	})
	t.Run("huge generation file", func(t *testing.T) {
		r, v2 := valid(t)
		f, err := os.OpenFile(filepath.Join(v2, "gen-7", "auth.cbor"), os.O_WRONLY|os.O_TRUNC, 0)
		must(t, err)
		must(t, f.Truncate(64<<20)) // sparse
		f.Close()
		if v := stage(t, r); v.Code != F5 || v.Reason != ReasonUnreadable {
			t.Fatalf("got %+v", v)
		}
	})
}

func TestFactoryIsPending(t *testing.T) {
	r, v2 := root(t)
	must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", "factory 0"), 0o600))
	v := Stage1(r, live(testID, nil))
	if v.Code != FactoryPending || v.LastGen != 0 {
		t.Fatalf("want factory-pending, got %+v", v)
	}
}

func TestF5Cases(t *testing.T) {
	cases := []struct {
		name   string
		setup  func(t *testing.T, r, v2 string)
		liveID func() (string, error)
		reason string
	}{
		{"no HEAD, no v1.6 meta", func(t *testing.T, r, v2 string) {}, live(testID, nil), ReasonMissing},
		{"sum wrong", func(t *testing.T, r, v2 string) {
			s := mkGen(t, v2, 3, "factory")
			b := []byte(fmt.Sprintf("batman-r 1\ngen 3 %s\nsum 0000000000000000\n", s))
			must(t, os.WriteFile(filepath.Join(v2, "HEAD"), b, 0o600))
		}, live(testID, nil), ReasonBroken},
		{"bit flip in line 1", func(t *testing.T, r, v2 string) {
			s := mkGen(t, v2, 3, "factory")
			must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-s 1", fmt.Sprintf("gen 3 %s", s)), 0o600))
		}, live(testID, nil), ReasonBroken},
		{"too new", func(t *testing.T, r, v2 string) {
			must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 2", "gen 3 x"), 0o600))
		}, live(testID, nil), ReasonTooNew},
		{"MANIFEST sha mismatch", func(t *testing.T, r, v2 string) {
			mkGen(t, v2, 3, "factory")
			must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", "gen 3 "+sumHex([]byte("other"))), 0o600))
		}, live(testID, nil), ReasonBroken},
		{"file listed in MANIFEST changed", func(t *testing.T, r, v2 string) {
			s := mkGen(t, v2, 3, "factory")
			must(t, os.WriteFile(filepath.Join(v2, "gen-3", "cfg.cbor"), []byte("tampered"), 0o600))
			must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", fmt.Sprintf("gen 3 %s", s)), 0o600))
		}, live(testID, nil), ReasonBroken},
		{"HEAD points at a missing generation", func(t *testing.T, r, v2 string) {
			must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", "gen 9 "+sumHex([]byte("x"))), 0o600))
		}, live(testID, nil), ReasonBroken},
		{"identity mismatch", func(t *testing.T, r, v2 string) {
			s := mkGen(t, v2, 3, "factory")
			must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", fmt.Sprintf("gen 3 %s", s)), 0o600))
		}, live("node-other", nil), ReasonIdentity},
		{"identity unreadable", func(t *testing.T, r, v2 string) {
			s := mkGen(t, v2, 3, "factory")
			must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", fmt.Sprintf("gen 3 %s", s)), 0o600))
		}, live("", errors.New("chip did not answer")), ReasonIdentityLost},
		// SL-2 re-freeze 2026-12-01: no conversion any more; a prov.meta this image cannot parse (v=2) is F5 broken
		{"too-new prov.meta without HEAD", func(t *testing.T, r, v2 string) {
			must(t, os.WriteFile(filepath.Join(r, "prov.meta"), []byte("v=2 state=claimed gen=4 sha="+sumHex([]byte("a"))+" rm=1\n"), 0o600))
		}, live(testID, nil), ReasonBroken},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, v2 := root(t)
			c.setup(t, r, v2)
			v := Stage1(r, c.liveID)
			if v.Code != F5 || v.Reason != c.reason {
				t.Fatalf("want f5 %s, got %+v", c.reason, v)
			}
		})
	}
}

// EIO on HEAD must be "unreadable" (F5), never "missing" or factory (the F2-B class: unreadable read as absent).
func TestEIOIsUnreadableNotMissing(t *testing.T) {
	r, v2 := root(t)
	must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", "factory 0"), 0o600))
	old := readFile
	defer func() { readFile = old }()
	readFile = func(p string) ([]byte, error) {
		if filepath.Base(p) == "HEAD" {
			return nil, &os.PathError{Op: "read", Path: p, Err: syscall.EIO}
		}
		return old(p)
	}
	v := Stage1(r, live(testID, nil))
	if v.Code != F5 || v.Reason != ReasonUnreadable {
		t.Fatalf("want f5 unreadable, got %+v", v)
	}
}

// Design §5 (SL-2 re-freeze 2026-12-01, T16 dropped): no HEAD but a v1.6 record on p5 -> factory-pending; the v1.6
// record is never read for state (stage 2 still checks the p6 witness). No HEAD and no v1.6 record stays F5 missing
// (F2: wiping p5 must not make a node claimable).
func TestV16LayoutIsFactoryPending(t *testing.T) {
	r, _ := root(t)
	must(t, os.WriteFile(filepath.Join(r, "prov.meta"), []byte("v=1 state=claimed gen=4 sha="+sumHex([]byte("a"))+" rm=1\n"), 0o600))
	v := Stage1(r, live(testID, nil))
	if v.Code != FactoryPending || v.LastGen != 0 {
		t.Fatalf("want factory-pending (v1.6 record not carried over), got %+v", v)
	}
}

func TestNoHeadNoV16StaysMissing(t *testing.T) {
	r, _ := root(t)
	v := Stage1(r, live(testID, nil))
	if v.Code != F5 || v.Reason != ReasonMissing {
		t.Fatalf("want f5 missing, got %+v", v)
	}
}

// A leftover /v2/.t16-progress (T16 dropped) changes nothing: it is neither read for state nor a reason to resume.
func TestStrayT16ProgressIsIgnored(t *testing.T) {
	r, v2 := root(t)
	must(t, os.WriteFile(filepath.Join(v2, ".t16-progress"), []byte("v16-bad\n"), 0o600))
	must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", "factory 0"), 0o600))
	if v := Stage1(r, live(testID, nil)); v.Code != FactoryPending {
		t.Fatalf("want factory-pending, got %+v", v)
	}
	r2, v22 := root(t)
	must(t, os.WriteFile(filepath.Join(v22, ".t16-progress"), []byte("v16-bad\n"), 0o600))
	must(t, os.WriteFile(filepath.Join(r2, "prov.meta"), []byte("v=1 state=claimed gen=4 sha="+sumHex([]byte("a"))+" rm=1\n"), 0o600))
	if v := Stage1(r2, live(testID, nil)); v.Code != FactoryPending {
		t.Fatalf("want factory-pending, got %+v", v)
	}
}

// Design §5.2: while T8 / TF finishes (reset-progress in R) stage 2 must not run. Stage 1 reports it with
// factory-pending; an unreadable reset-progress counts as present (stage 2 then waits: locked, never F1 early).
// With HEAD on a generation a leftover reset-progress is not reported (the commit clears it, design §7).
func TestResetPending(t *testing.T) {
	r, v2 := root(t)
	must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", "factory 4"), 0o600))
	if v := Stage1(r, live(testID, nil)); v.Code != FactoryPending || v.ResetPending {
		t.Fatalf("no reset-progress: %+v", v)
	}
	must(t, os.WriteFile(filepath.Join(v2, "reset-progress"), []byte("reset 3\n"), 0o600))
	if v := Stage1(r, live(testID, nil)); v.Code != FactoryPending || !v.ResetPending || v.LastGen != 4 {
		t.Fatalf("reset-progress: %+v", v)
	}
	old := readFile
	defer func() { readFile = old }()
	readFile = func(p string) ([]byte, error) {
		if filepath.Base(p) == "reset-progress" {
			return nil, &os.PathError{Op: "read", Path: p, Err: syscall.EIO}
		}
		return old(p)
	}
	if v := Stage1(r, live(testID, nil)); v.Code != FactoryPending || !v.ResetPending {
		t.Fatalf("EIO on reset-progress must count as present: %+v", v)
	}
	readFile = old
	r2, v22 := root(t)
	s := mkGen(t, v22, 2, "factory")
	must(t, os.WriteFile(filepath.Join(v22, "HEAD"), head("batman-r 1", fmt.Sprintf("gen 2 %s", s)), 0o600))
	must(t, os.WriteFile(filepath.Join(v22, "reset-progress"), []byte("reset 1\n"), 0o600))
	if v := Stage1(r2, live(testID, nil)); v.Code != Valid || v.ResetPending {
		t.Fatalf("valid with a leftover reset-progress: %+v", v)
	}
}

func TestOrphanGenerationDoesNotChangeVerdict(t *testing.T) {
	r, v2 := root(t)
	must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", "factory 0"), 0o600))
	mkGen(t, v2, 1, "factory") // claim interrupted between gen rename and HEAD rename
	v := Stage1(r, live(testID, nil))
	if v.Code != FactoryPending {
		t.Fatalf("an orphan gen must not change the verdict (want factory-pending), got %+v", v)
	}
}

// #255 chip backend (docs/design/255-chip-backend.md §3.2, trace T5): the live identity is consulted only for a
// claimed generation. A new or unclaimed card (factory HEAD), a card with no HEAD and a broken HEAD get their
// verdict without the chip being asked — the boot of an unclaimed chip node must not wait for, or depend on, the chip.
func TestStage1AsksLiveIDOnlyForAClaimedGeneration(t *testing.T) {
	asked := 0
	live := func() (string, error) { asked++; return testID, nil }
	// factory HEAD
	r := t.TempDir()
	v2 := filepath.Join(r, "v2")
	must(t, os.MkdirAll(v2, 0o700))
	must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", "factory 0"), 0o600))
	if v := Stage1(r, live); v.Code != FactoryPending || asked != 0 {
		t.Fatalf("factory HEAD: verdict %+v, live identity asked %d times", v, asked)
	}
	// no HEAD at all, and a HEAD that does not parse
	if v := Stage1(t.TempDir(), live); v.Code != F5 || asked != 0 {
		t.Fatalf("no HEAD: verdict %+v, asked %d", v, asked)
	}
	must(t, os.WriteFile(filepath.Join(v2, "HEAD"), []byte("garbage\n"), 0o600))
	if v := Stage1(r, live); v.Code != F5 || asked != 0 {
		t.Fatalf("broken HEAD: verdict %+v, asked %d", v, asked)
	}
	// control: a claimed generation does ask, exactly once
	r2 := t.TempDir()
	v22 := filepath.Join(r2, "v2")
	must(t, os.MkdirAll(v22, 0o700))
	s := mkGen(t, v22, 3, "factory")
	must(t, os.WriteFile(filepath.Join(v22, "HEAD"), head("batman-r 1", fmt.Sprintf("gen 3 %s", s)), 0o600))
	must(t, os.MkdirAll(filepath.Join(v22, "identity"), 0o700))
	must(t, os.WriteFile(filepath.Join(v22, "identity", "node_id"), []byte(testID+"\n"), 0o600))
	if v := Stage1(r2, live); v.Code != Valid || asked != 1 {
		t.Fatalf("claimed generation: verdict %+v, live identity asked %d times, want valid and 1", v, asked)
	}
}
