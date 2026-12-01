package main

import (
	"os"
	"path/filepath"
	"testing"
)

// SL-2 implementation security review F4: the wireless gate lives in /lib/netifd/netifd-wireless.sh and
// /usr/lib/batman/gate.sh; an overlay copy that differs from /rom (opkg upgrade, a stray write) removes the gate with
// nothing noticing. The read-back fails then (the node locks down: no secrets in the file, nothing to bring up).
func TestHooksMustMatchRom(t *testing.T) {
	d := t.TempDir()
	live, rom := filepath.Join(d, "live.sh"), filepath.Join(d, "rom.sh")
	stagedMust(t, os.WriteFile(rom, []byte("gate\n"), 0o644))
	old := hookFiles
	t.Cleanup(func() { hookFiles = old })
	hookFiles = [][2]string{{live, rom}}
	stagedMust(t, os.WriteFile(live, []byte("gate\n"), 0o644))
	if err := checkHooks(); err != nil {
		t.Fatalf("identical: %v", err)
	}
	stagedMust(t, os.WriteFile(live, []byte("no gate\n"), 0o644))
	if err := checkHooks(); err == nil {
		t.Fatal("a hook that differs from /rom passed")
	}
	os.Remove(live)
	if err := checkHooks(); err == nil {
		t.Fatal("a missing hook passed")
	}
	// no /rom copy (a pre-#255 rom): nothing to compare, not an error
	hookFiles = [][2]string{{live, filepath.Join(d, "absent")}}
	if err := checkHooks(); err != nil {
		t.Fatalf("no rom copy: %v", err)
	}
}

func TestNodeHooksListed(t *testing.T) {
	want := map[string]bool{"/lib/netifd/netifd-wireless.sh": false, "/usr/lib/batman/gate.sh": false}
	for _, h := range hookFiles {
		if _, ok := want[h[0]]; ok && h[1] == "/rom"+h[0] {
			want[h[0]] = true
		}
	}
	for f, ok := range want {
		if !ok {
			t.Errorf("%s not compared with /rom", f)
		}
	}
}
