package main

// The composition of the carried keys in the helper (design §6.1, §6.3): valid reads the working copy, other verdicts
// never do; uci (doors) before files (root's field last); any failure is returned (converge locks down); the log
// holds no secret. Written before the code (TDD, owner 2026-11-30).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"batman-prov/ckeys"
	"batman-prov/provstore"
	"batman-prov/rstore"
)

type kcall struct {
	order []string
	logs  []string
}

func testKeys(c *kcall, loadErr, uciErr error) keyAppliers {
	rec := &provstore.Record{Generation: 1, State: provstore.Member, RadioManaged: true, ClaimedCounter: 1,
		Owners: []provstore.Owner{{Pub: make([]byte, 65), EncPub: make([]byte, 65), TagKey: make([]byte, 32)}},
		Net:    &provstore.Net{Config: []byte{0xd2}, Secrets: []byte{0xd2}, Version: 1, NetID: make([]byte, 16)}}
	rb, _ := rec.Encode()
	return keyAppliers{
		load: func() (*rstore.Auth, *rstore.Cfg, error) {
			c.order = append(c.order, "load")
			return &rstore.Auth{Record: rb, Root: "!", Mesh: &rstore.Mesh{Key: "SECRETmeshkey123", ID: "m"}},
				&rstore.Cfg{Country: "US", Channel: "42"}, loadErr
		},
		uci: func(d ckeys.Desired) (ckeys.UCIResult, error) {
			c.order = append(c.order, "uci")
			return ckeys.UCIResult{Changed: []string{"wireless.@wifi-iface[1].key"}}, uciErr
		},
		files: func(d ckeys.Desired) ([]string, error) {
			c.order = append(c.order, "files")
			return []string{"etc/dropbear/authorized_keys"}, nil
		},
		log: func(f string, a ...any) { c.logs = append(c.logs, fmt.Sprintf(f, a...)) },
	}
}

func TestKeysValidOrder(t *testing.T) {
	c := &kcall{}
	if err := testKeys(c, nil, nil).apply(rstore.Verdict{Code: rstore.Valid, Gen: 1}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(c.order, ",") != "load,uci,files" {
		t.Fatalf("order %v", c.order)
	}
	for _, l := range c.logs {
		if strings.Contains(l, "SECRET") {
			t.Fatalf("secret in log: %q", l)
		}
	}
}

// N5 (trace §6 "converge 是承載鍵最終寫入者", harness sl-drift-255): a changed key is logged as a `drift` line
// naming the keys / files, never a value; nothing changed = no drift line.
func TestKeysDriftLine(t *testing.T) {
	c := &kcall{}
	if err := testKeys(c, nil, nil).apply(rstore.Verdict{Code: rstore.Valid, Gen: 1}); err != nil {
		t.Fatal(err)
	}
	j := strings.Join(c.logs, "\n")
	if !strings.Contains(j, "drift") || !strings.Contains(j, "wireless.@wifi-iface[1].key") || !strings.Contains(j, "etc/dropbear/authorized_keys") {
		t.Fatalf("no drift line naming the keys: %q", j)
	}
	c = &kcall{}
	k := testKeys(c, nil, nil)
	k.uci = func(ckeys.Desired) (ckeys.UCIResult, error) { return ckeys.UCIResult{}, nil }
	k.files = func(ckeys.Desired) ([]string, error) { return nil, nil }
	if err := k.apply(rstore.Verdict{Code: "f1"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(c.logs, "\n"), "drift") {
		t.Fatalf("drift logged without a change: %q", c.logs)
	}
}

// converge runs at S11, before logd: its log goes to RUNDIR/converge.log (root 0600, appended, never through a
// symlink) — the file sl-drift-255 reads.
func TestConvergeLogFile(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "converge.log")
	lg := fileLogger(p, nil)
	lg("verdict %s", "f7")
	lg("drift: uci [%s]", "x")
	b, err := os.ReadFile(p)
	if err != nil || string(b) != "verdict f7\ndrift: uci [x]\n" {
		t.Fatalf("%q %v", b, err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
	q := filepath.Join(d, "c2.log")
	target := filepath.Join(d, "elsewhere")
	os.WriteFile(target, []byte("keep\n"), 0o644)
	os.Symlink(target, q)
	fileLogger(q, nil)("x")
	if b, _ := os.ReadFile(target); string(b) != "keep\n" {
		t.Fatalf("wrote through a symlink: %q", b)
	}
}

// Security review #455 S3: on a locked verdict the files (root's field, authorized_keys) are written even when the
// uci step failed; the error is still returned (converge records f5 internal).
func TestKeysLockedFilesEvenIfUCIFails(t *testing.T) {
	c := &kcall{}
	err := testKeys(c, nil, errors.New("uci batch failed")).apply(rstore.Verdict{Code: rstore.F5, Reason: "internal"})
	if err == nil || strings.Join(c.order, ",") != "uci,files" {
		t.Fatalf("err=%v order=%v", err, c.order)
	}
	// valid keeps the strict order: a uci failure stops before the files (the lock-down then runs)
	c = &kcall{}
	if err := testKeys(c, nil, errors.New("uci")).apply(rstore.Verdict{Code: rstore.Valid}); err == nil || strings.Join(c.order, ",") != "load,uci" {
		t.Fatalf("valid: err=%v order=%v", err, c.order)
	}
}

func TestKeysNonValidNeverLoads(t *testing.T) {
	for _, code := range []string{rstore.FactoryPending, "f1", rstore.F5} {
		c := &kcall{}
		if err := testKeys(c, nil, nil).apply(rstore.Verdict{Code: code}); err != nil {
			t.Fatal(err)
		}
		if strings.Join(c.order, ",") != "uci,files" {
			t.Fatalf("%s: order %v", code, c.order)
		}
	}
}

func TestKeysFailuresReturned(t *testing.T) {
	c := &kcall{}
	if err := testKeys(c, errors.New("no work copy"), nil).apply(rstore.Verdict{Code: rstore.Valid}); err == nil || len(c.order) != 1 {
		t.Fatalf("load failure: %v %v", err, c.order)
	}
	c = &kcall{}
	// a locked verdict writes the files even after a uci failure (security review #455 S3), and still reports it
	if err := testKeys(c, nil, errors.New("uci")).apply(rstore.Verdict{Code: "f1"}); err == nil || strings.Join(c.order, ",") != "uci,files" {
		t.Fatalf("uci failure: %v %v", err, c.order)
	}
}

// #255 ② (2026-12-17): the boot run (S11, before the helper at S89: no other writer of these files) sweeps put's
// leftover temp files before it writes; the runtime appliers (re-converge, s89) never sweep — a live helper may be
// inside put. A sweep failure is logged and never stops the boot's keys. Names only in the log.
func TestKeysBootSweepsTemps(t *testing.T) {
	c := &kcall{}
	k := testKeys(c, nil, nil)
	k.sweep = func() ([]string, error) {
		c.order = append(c.order, "sweep")
		return []string{"etc/.ck-shadow.123"}, nil
	}
	if err := k.apply(rstore.Verdict{Code: rstore.Valid, Gen: 1}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(c.order, ",") != "sweep,load,uci,files" {
		t.Fatalf("order %v", c.order)
	}
	if j := strings.Join(c.logs, "\n"); !strings.Contains(j, "etc/.ck-shadow.123") {
		t.Fatalf("removed names not logged: %q", j)
	}

	c = &kcall{}
	k = testKeys(c, nil, nil)
	k.sweep = func() ([]string, error) { return nil, errors.New("sweep failed") }
	if err := k.apply(rstore.Verdict{Code: "f1"}); err != nil {
		t.Fatalf("a sweep failure stopped the keys: %v", err)
	}
	if j := strings.Join(c.logs, "\n"); !strings.Contains(j, "sweep failed") {
		t.Fatalf("sweep failure not logged: %q", j)
	}

	if bootKeys(t.TempDir(), func(string, ...any) {}).sweep == nil {
		t.Fatal("the boot applier does not sweep")
	}
	if nodeKeys(t.TempDir()).sweep != nil {
		t.Fatal("the runtime applier sweeps (a live helper may be inside put)")
	}
}
