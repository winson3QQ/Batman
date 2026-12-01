package rstore

// SL-3 C1: the helper reads HEAD into memory (persisted) under helper.flock — the generation's files checked against
// HEAD and the MANIFEST, as CopyGen does — and C2 computes the next generation number before the commit so last_op
// can name it. Written before the code.

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSL3ReadHead(t *testing.T) {
	r, v2 := factoryRoot(t, 4)
	base, a, c, err := ReadHead(r)
	if err != nil || base != "factory 4" || a != nil || c != nil {
		t.Fatalf("factory: %q %v %v %v", base, a, c, err)
	}
	if n, err := NextGen(r); err != nil || n != 5 {
		t.Fatalf("next after factory 4: %d %v", n, err)
	}
	g, err := Commit(r, base, sl3Auth(), sl3Cfg())
	if err != nil || g != 5 {
		t.Fatal(g, err)
	}
	base, a, c, err = ReadHead(r)
	if err != nil || a == nil || c == nil || a.LastOp.Kind != "join" || c.Channel != "42" {
		t.Fatalf("gen: %q %+v %+v %v", base, a, c, err)
	}
	if b2, _ := HeadBase(r); b2 != base {
		t.Fatalf("ReadHead base %q, HeadBase %q", base, b2)
	}
	mkGen(t, v2, 9, "orphan")
	if n, _ := NextGen(r); n != 10 {
		t.Fatalf("next with an orphan gen-9: %d", n)
	}
	if g, _ := Commit(r, base, sl3Auth(), sl3Cfg()); g != 10 {
		t.Fatalf("Commit gave %d, NextGen said 10", g)
	}
	// a generation file changed after the commit: not read (fail closed)
	base, _, _, _ = ReadHead(r)
	os.WriteFile(filepath.Join(v2, "gen-10", "cfg.cbor"), []byte("x"), 0o600)
	if _, _, _, err := ReadHead(r); err == nil {
		t.Fatal("a changed generation was read")
	}
	_ = errors.New
}
