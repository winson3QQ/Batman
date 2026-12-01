package ckeys

import (
	"os"
	"path/filepath"
	"testing"
)

// SL-2 §6.1 read-back: a dry Files reports what Apply would change and writes nothing (content, owner, mode).
func TestFilesDryReportsWithoutWriting(t *testing.T) {
	root := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(root, "etc/config"), 0o755))
	w := filepath.Join(root, pWireless)
	must(t, os.WriteFile(w, []byte("config wifi-device 'radio0'\n"), 0o644))
	f := Files{Root: root, UID: os.Getuid(), GID: os.Getgid(), Dry: true}
	changed, err := f.secure(pWireless)
	if err != nil || !changed {
		t.Fatalf("dry secure of a 0644 file: changed=%v err=%v, want true", changed, err)
	}
	if st, _ := os.Stat(w); st.Mode().Perm() != 0o644 {
		t.Fatalf("dry secure changed the mode to %v", st.Mode().Perm())
	}
	changed, err = f.put(pWireless, []byte("other\n"))
	if err != nil || !changed {
		t.Fatalf("dry put of different content: changed=%v err=%v, want true", changed, err)
	}
	if b, _ := os.ReadFile(w); string(b) != "config wifi-device 'radio0'\n" {
		t.Fatalf("dry put wrote: %q", b)
	}
	if es, _ := os.ReadDir(filepath.Dir(w)); len(es) != 1 {
		t.Fatalf("dry put left %d entries", len(es))
	}
}
