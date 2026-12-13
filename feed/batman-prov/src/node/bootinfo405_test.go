//go:build test405

package node

// #405 T15 (trace docs/design/405-trace.md rows C5, C6, S12, D3): the real `batman-slot bootinfo` output on a
// new-format card, one file per slot state, recorded by tests/405/bootinfo-405.sh into $BI_DIR, fed to parseBootinfo.
// Each <state>.want holds "bad=<0|1> bootcfg=<64 hex> verified=<- | 64 hex + boot id>". Without $BI_DIR, or with
// no state in it, this FAILS (nothing checked is not a pass).

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestBootinfoReal405(t *testing.T) {
	d := os.Getenv("BI_DIR")
	if d == "" {
		t.Fatal("BI_DIR not set: run tests/405/bootinfo-405.sh")
	}
	wants, _ := filepath.Glob(filepath.Join(d, "*.want"))
	sort.Strings(wants)
	if len(wants) == 0 {
		t.Fatalf("no state in %s", d)
	}
	for _, w := range wants {
		name := strings.TrimSuffix(filepath.Base(w), ".want")
		t.Run(name, func(t *testing.T) {
			wb, err := os.ReadFile(w)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{}
			for _, kv := range strings.Fields(strings.TrimSpace(string(wb))) {
				k, v, _ := strings.Cut(kv, "=")
				want[k] = v
			}
			// verified may hold a space ("<hex> <boot id>"): take everything after "verified="
			if _, v, ok := strings.Cut(strings.TrimSpace(string(wb)), "verified="); ok {
				want["verified"] = v
			}
			out, err := os.ReadFile(filepath.Join(d, name+".out"))
			if err != nil {
				t.Fatal(err)
			}
			si, ok := parseBootinfo(string(out))
			if !ok {
				t.Fatalf("parseBootinfo refused the output:\n%s", out)
			}
			if got := map[bool]string{true: "1", false: "0"}[si.Bad]; got != want["bad"] {
				t.Errorf("bad=%s, want %s", got, want["bad"])
			}
			if si.BootCfg != want["bootcfg"] {
				t.Errorf("bootcfg=%s, want %s", si.BootCfg, want["bootcfg"])
			}
			wv := want["verified"]
			if wv == "-" {
				wv = ""
			}
			if si.Verified != wv {
				t.Errorf("verified=%q, want %q", si.Verified, wv)
			}
			if si.Distroconfig != "" {
				t.Errorf("something after --: %q (the new format has nothing there)", si.Distroconfig)
			}
		})
	}
}
