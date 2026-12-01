package rstore

// SL-3 S3, found on 47ee (build 47): nothing wrote /v2/identity/node_id, and stage 1 makes a generation without it F5
// identity — a new card's claim would lock the node at the next boot. The first commit (the claim) writes it when
// absent; it is never written over. Written before the code.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureIdentity(t *testing.T) {
	r, v2 := factoryRoot(t, 0)
	os.RemoveAll(filepath.Join(v2, "identity"))
	if err := EnsureIdentity(r, "abc123"); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(v2, "identity", "node_id")
	b, err := os.ReadFile(p)
	st, _ := os.Stat(p)
	dt, _ := os.Stat(filepath.Join(v2, "identity"))
	if err != nil || string(b) != "abc123\n" || st.Mode().Perm() != 0o600 || dt.Mode().Perm() != 0o700 {
		t.Fatalf("%q %v %v %v", b, err, st.Mode(), dt.Mode())
	}
	// never written over
	if err := EnsureIdentity(r, "other"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "abc123\n" {
		t.Fatalf("written over: %q", b)
	}
	// a committed generation with it reads valid with the file identity
	g, err := Commit(r, "factory 0", sl3Auth(), sl3Cfg())
	if err != nil {
		t.Fatal(err)
	}
	if v := Stage1(r, func() (string, error) { return "abc123", nil }); v.Code != Valid || v.Gen != g {
		t.Fatalf("stage 1: %+v", v)
	}
	if err := EnsureIdentity(r, ""); err == nil {
		t.Fatal("an empty identity was accepted")
	}
}
