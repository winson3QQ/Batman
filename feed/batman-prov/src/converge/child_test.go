package converge

// The child side of stage 1 (design §4 "在子程序裡跑", §6.1 working copy): prints the verdict line; on valid it first
// copies the generation into work; a copy that fails is a failed child (non-zero, nothing printed), so the parent
// writes f5 internal instead of a valid verdict without keys.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"batman-prov/provstore"
	"batman-prov/rstore"
)

func hexsum(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// p5 builds a root with a valid gen-3 (claimed record) and identity id.
func p5(t *testing.T, id string) (root string, cfgPath string) {
	t.Helper()
	root = t.TempDir()
	v2 := filepath.Join(root, "v2")
	g := filepath.Join(v2, "gen-3")
	for _, d := range []string{g, filepath.Join(v2, "identity")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	rec := &provstore.Record{Generation: 3, State: provstore.Claimed, RadioManaged: true, ClaimedCounter: 1,
		Owners: []provstore.Owner{{Pub: make([]byte, 65), EncPub: make([]byte, 65), TagKey: make([]byte, 32)}}}
	rb, err := rec.Encode()
	if err != nil {
		t.Fatal(err)
	}
	a := &rstore.Auth{Record: rb, Root: "!"}
	c := &rstore.Cfg{Country: "US", Channel: "42"}
	ab, err := a.Encode()
	if err != nil {
		t.Fatal(err)
	}
	cb, err := c.Encode()
	if err != nil {
		t.Fatal(err)
	}
	man := []byte("parent factory\n" + hexsum(ab) + " auth.cbor\n" + hexsum(cb) + " cfg.cbor\n")
	for n, b := range map[string][]byte{"auth.cbor": ab, "cfg.cbor": cb, "MANIFEST": man} {
		if err := os.WriteFile(filepath.Join(g, n), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	body := "batman-r 1\ngen 3 " + hexsum(man) + "\n"
	head := body + "sum " + hexsum([]byte(body))[:16] + "\n"
	os.WriteFile(filepath.Join(v2, "HEAD"), []byte(head), 0o600)
	os.WriteFile(filepath.Join(v2, "identity", "node_id"), []byte(id+"\n"), 0o600)
	return root, filepath.Join(g, "cfg.cbor")
}

func TestStage1ChildValidCopies(t *testing.T) {
	root, _ := p5(t, "node-1")
	work := t.TempDir()
	var out bytes.Buffer
	rc := Stage1Child(root, work, func() (string, error) { return "node-1", nil }, &out)
	if rc != 0 || out.String() != FormatChildLine(rstore.Verdict{Code: rstore.Valid, Gen: 3}) {
		t.Fatalf("rc %d out %q", rc, out.String())
	}
	if _, _, err := rstore.LoadWork(work); err != nil {
		t.Fatalf("working copy: %v", err)
	}
}

func TestStage1ChildNonValidCopiesNothing(t *testing.T) {
	root, _ := p5(t, "node-1")
	work := t.TempDir()
	var out bytes.Buffer
	rc := Stage1Child(root, work, func() (string, error) { return "node-2", nil }, &out)
	if rc != 0 || !strings.HasPrefix(out.String(), "f5 identity ") {
		t.Fatalf("rc %d out %q", rc, out.String())
	}
	if m, _ := os.ReadDir(work); len(m) != 0 {
		t.Fatalf("copied on f5: %v", m)
	}
}

// Security re-review #455 (A m3): a generation whose hashes match but whose content does not decode is broken R, the
// same every time: f5 broken, not a child failure (f5 internal, retried every 60 s for the whole boot).
func TestStage1ChildUndecodableGenIsBroken(t *testing.T) {
	root, cfgPath := p5(t, "node-1")
	g := filepath.Dir(cfgPath)
	bad := []byte("not cbor")
	if err := os.WriteFile(cfgPath, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	ab, _ := os.ReadFile(filepath.Join(g, "auth.cbor"))
	man := []byte("parent factory\n" + hexsum(ab) + " auth.cbor\n" + hexsum(bad) + " cfg.cbor\n")
	os.WriteFile(filepath.Join(g, "MANIFEST"), man, 0o600)
	body := "batman-r 1\ngen 3 " + hexsum(man) + "\n"
	os.WriteFile(filepath.Join(root, "v2", "HEAD"), []byte(body+"sum "+hexsum([]byte(body))[:16]+"\n"), 0o600)
	work := t.TempDir()
	var out bytes.Buffer
	rc := Stage1Child(root, work, func() (string, error) { return "node-1", nil }, &out)
	if rc != 0 || !strings.HasPrefix(out.String(), "f5 broken ") {
		t.Fatalf("rc %d out %q", rc, out.String())
	}
	if m, _ := os.ReadDir(work); len(m) != 0 {
		t.Fatalf("copied a broken generation: %v", m)
	}
}

// The generation changes between the verdict and the copy (or cannot be copied): the child fails, prints nothing.
func TestStage1ChildCopyFailureFailsChild(t *testing.T) {
	root, _ := p5(t, "node-1")
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "auth.cbor"), []byte("x"), 0o600); err != nil {
		t.Fatal(err) // O_EXCL makes CopyGen fail
	}
	var out bytes.Buffer
	rc := Stage1Child(root, work, func() (string, error) { return "node-1", nil }, &out)
	if rc == 0 || out.Len() != 0 {
		t.Fatalf("rc %d out %q", rc, out.String())
	}
	if _, err := ParseChildLine(out.String()); err == nil {
		t.Fatal("parent would accept this child's output")
	}
	_ = fmt.Sprint
}
