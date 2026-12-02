package converge

// S8 / N86 (docs/design/255-s8-carried.md §2; review r2 B m5): a generation written under a file schema above this
// image's is f5 too-new, not f5 broken — for auth.cbor and for cfg.cbor. Before S8 CopyGen wrapped the decoder's
// ErrSchemaTooNew with %v, so stage 1 answered "broken": that is what an S7 image answers for a schema-3 generation
// (run on main 17bf538's binary, recorded in the trace §10).

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"batman-prov/rstore"
)

func TestS8Stage1NewerSchemaIsTooNew(t *testing.T) {
	for _, name := range []string{"auth.cbor", "cfg.cbor"} {
		root, cfgPath := p5(t, "node-1")
		g := filepath.Dir(cfgPath)
		files := map[string][]byte{}
		for _, n := range []string{"auth.cbor", "cfg.cbor"} {
			b, err := os.ReadFile(filepath.Join(g, n))
			if err != nil {
				t.Fatal(err)
			}
			files[n] = b
		}
		// key 1 is the first entry of the map: header, key 01, the schema byte
		b := append([]byte(nil), files[name]...)
		if b[1] != 0x01 || b[2] != byte(rstore.Schema) {
			t.Fatalf("%s: unexpected head % x", name, b[:3])
		}
		b[2] = byte(rstore.Schema + 1)
		files[name] = b
		if err := os.WriteFile(filepath.Join(g, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
		nl := string(rune(10))
		man := []byte("parent factory" + nl + hexsum(files["auth.cbor"]) + " auth.cbor" + nl + hexsum(files["cfg.cbor"]) + " cfg.cbor" + nl)
		os.WriteFile(filepath.Join(g, "MANIFEST"), man, 0o600)
		body := "batman-r 1" + nl + "gen 3 " + hexsum(man) + nl
		os.WriteFile(filepath.Join(root, "v2", "HEAD"), []byte(body+"sum "+hexsum([]byte(body))[:16]+nl), 0o600)
		work := t.TempDir()
		var out bytes.Buffer
		rc := Stage1Child(root, work, func() (string, error) { return "node-1", nil }, &out)
		if rc != 0 || !strings.HasPrefix(out.String(), "f5 too-new ") {
			t.Fatalf("%s one schema ahead: rc %d out %q", name, rc, out.String())
		}
		if m, _ := os.ReadDir(work); len(m) != 0 {
			t.Fatalf("%s: copied a generation this image cannot read: %v", name, m)
		}
		if after, _ := os.ReadFile(filepath.Join(g, name)); !bytes.Equal(b, after) {
			t.Fatalf("%s: R was rewritten", name)
		}
	}
}

// This image reads what S7 wrote (file schema 2): valid, copied.
func TestS8Stage1ReadsSchema2(t *testing.T) {
	root, cfgPath := p5(t, "node-1")
	g := filepath.Dir(cfgPath)
	files := map[string][]byte{}
	for _, n := range []string{"auth.cbor", "cfg.cbor"} {
		b, _ := os.ReadFile(filepath.Join(g, n))
		b = append([]byte(nil), b...)
		b[2] = 2
		files[n] = b
		os.WriteFile(filepath.Join(g, n), b, 0o600)
	}
	nl := string(rune(10))
	man := []byte("parent factory" + nl + hexsum(files["auth.cbor"]) + " auth.cbor" + nl + hexsum(files["cfg.cbor"]) + " cfg.cbor" + nl)
	os.WriteFile(filepath.Join(g, "MANIFEST"), man, 0o600)
	body := "batman-r 1" + nl + "gen 3 " + hexsum(man) + nl
	os.WriteFile(filepath.Join(root, "v2", "HEAD"), []byte(body+"sum "+hexsum([]byte(body))[:16]+nl), 0o600)
	work := t.TempDir()
	var out bytes.Buffer
	if rc := Stage1Child(root, work, func() (string, error) { return "node-1", nil }, &out); rc != 0 || !strings.HasPrefix(out.String(), "valid ") {
		t.Fatalf("a schema-2 generation: rc %d out %q", rc, out.String())
	}
}
