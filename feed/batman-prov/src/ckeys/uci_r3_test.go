package ckeys

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Security re-review r3 (#455 B MINOR-3): `uci get` returns rc 1 both for a missing entry and for a config it cannot
// parse (47ee 2026-12-01, uci -c on a temp confdir: missing -> rc 1 "uci: Entry not found"; unterminated quote ->
// rc 1 "uci: Parse error (EOF with unterminated ') at line 2, byte 19"). Only "Entry not found" is missing; any other
// rc 1 is an error, so a broken config is reported (f5 internal) instead of "no sections, locked down".
func TestRealUCIParseErrorIsNotMissing(t *testing.T) {
	dir := t.TempDir()
	stub := filepath.Join(dir, "uci")
	// like the real tool, -q silences the message (and leaves the rc)
	must(t, os.WriteFile(stub, []byte(`#!/bin/sh
q=0; [ "$1" = -q ] && { q=1; shift; }
msg(){ [ $q = 1 ] || echo "$1" >&2; }
case "$*" in
"get wireless.@wifi-iface[0]") msg "uci: Parse error (EOF with unterminated ') at line 2, byte 19"; exit 1 ;;
"get system.@system[0].ttylogin") printf '1\n' ;;
*) msg "uci: Entry not found"; exit 1 ;;
esac
`), 0o755))
	u := RealUCI{Bin: stub, Env: []string{"PATH=/usr/bin:/bin"}, Timeout: 5 * time.Second}
	if _, ok, err := u.Get("system.@system[0].nope"); ok || err != nil {
		t.Fatalf("Entry not found: ok=%v err=%v, want missing", ok, err)
	}
	if v, ok, err := u.Get("system.@system[0].ttylogin"); v != "1" || !ok || err != nil {
		t.Fatalf("value: %q %v %v", v, ok, err)
	}
	if _, _, err := u.Get("wireless.@wifi-iface[0]"); err == nil {
		t.Fatal("a parse error taken as a missing entry")
	}
	d, _ := Compute("f5", nil, nil, Rom{})
	if _, err := ApplyUCI(u, d); err == nil || !strings.Contains(err.Error(), "wireless") {
		t.Fatalf("lock-down over an unparsable wireless: %v, want a wireless error", err)
	}
}

// Security re-review r3 (#455 A m5): locking down removes every secret a mesh / AP interface can hold (key,
// sae_password, key1..key4), and a mesh interface whose radio does not resolve is disabled itself (the AP already
// was): no carried secret stays on the air.
func TestUCILockedRemovesEverySecret(t *testing.T) {
	u := node()
	extra := []string{"sae_password", "key1", "key2", "key3", "key4"}
	for _, s := range []string{"wireless.@wifi-iface[0].", "wireless.@wifi-iface[1]."} {
		for _, o := range extra {
			u.m[s+o] = "old-secret-" + o
		}
	}
	u.m["wireless.@wifi-iface[2]"] = "wifi-iface"
	u.m["wireless.@wifi-iface[2].mode"] = "mesh"
	u.m["wireless.@wifi-iface[2].device"] = "radio9"
	u.m["wireless.@wifi-iface[2].key"] = "stale-mesh-key"
	u.m["wireless.@wifi-iface[2].sae_password"] = "stale-sae"
	d, _ := Compute("f1", nil, nil, Rom{})
	if _, err := ApplyUCI(u, d); err != nil {
		t.Fatal(err)
	}
	for k, v := range u.m {
		if strings.HasPrefix(k, "wireless.@wifi-iface[") && (strings.Contains(v, "old-secret") || strings.HasPrefix(v, "stale-")) {
			t.Errorf("%s kept on f1", k)
		}
	}
	if u.m["wireless.@wifi-iface[2].disabled"] != "1" {
		t.Error("mesh interface with an unresolved radio not disabled")
	}
}
