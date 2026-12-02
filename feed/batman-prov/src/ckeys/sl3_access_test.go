package ckeys

// SL-3 S4 §7: at runtime the helper writes exactly two things from R's effective state — root's /etc/shadow field and
// root's authorized_keys — with the same write rule as S11 (equal → no write; else tmp → fsync → rename; symlinks
// refused). Nothing else (openmanetd, host keys, uci) is touched. §4 leave: the HaLow radio to take down is the one
// the plan names (the first mesh interface on a morse radio). Written before the code.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSL3ApplyAccess(t *testing.T) {
	f := tree(t)
	om0 := rd(t, f, "etc/openmanetd/config.yml")
	const h = "$6$salt$" + "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789./abcdefghijklmnopqrstuvwxyz0123"
	if err := f.ApplyAccess(h, []string{"ssh-ed25519 AAAAlab lab", "ssh-ed25519 AAAAnew new"}); err != nil {
		t.Fatal(err)
	}
	if got := rd(t, f, "etc/dropbear/authorized_keys"); got != "ssh-ed25519 AAAAlab lab\nssh-ed25519 AAAAnew new\n" {
		t.Fatalf("authorized_keys %q", got)
	}
	sh := rd(t, f, "etc/shadow")
	if !strings.HasPrefix(sh, "root:"+h+":19000:") || !strings.Contains(sh, "daemon:*:0:0:99999:7:::\n") {
		t.Fatalf("shadow %q", sh)
	}
	if rd(t, f, "etc/openmanetd/config.yml") != om0 {
		t.Fatal("openmanetd config touched")
	}
	// no keys = an empty file; "!" = no password
	if err := f.ApplyAccess("!", nil); err != nil {
		t.Fatal(err)
	}
	if rd(t, f, "etc/dropbear/authorized_keys") != "" || !strings.HasPrefix(rd(t, f, "etc/shadow"), "root:!:") {
		t.Fatal("removal not written")
	}
	// equal → no write (mtime kept)
	p := filepath.Join(f.Root, "etc/dropbear/authorized_keys")
	st0, _ := os.Stat(p)
	if err := f.ApplyAccess("!", nil); err != nil {
		t.Fatal(err)
	}
	if st1, _ := os.Stat(p); !os.SameFile(st0, st1) {
		t.Fatal("an equal authorized_keys was rewritten")
	}
	// a symlinked authorized_keys is refused, not followed
	os.Remove(p)
	other := filepath.Join(t.TempDir(), "x")
	os.WriteFile(other, []byte("keep\n"), 0o600)
	os.Symlink(other, p)
	if err := f.ApplyAccess("!", []string{"ssh-ed25519 AAAAz z"}); err == nil {
		t.Fatal("wrote through a symlink")
	}
	if b, _ := os.ReadFile(other); string(b) != "keep\n" {
		t.Fatal("the symlink target changed")
	}
}

func TestSL3MeshRadio(t *testing.T) {
	u := node()
	if r, err := MeshRadio(u); err != nil || r != "radio1" {
		t.Fatalf("%q %v", r, err)
	}
	u = node()
	u.m["wireless.@wifi-iface[1].mode"] = "ap"
	if _, err := MeshRadio(u); err == nil {
		t.Fatal("a radio without a mesh interface")
	}
}
