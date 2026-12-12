package main

// #255 radio silence (255-silence-design-v3): the helper's side of the close.
//
//	T-N1  on air = a wireless interface is UP, or the kernel cannot be read (never "not on air" by default)
//	T-N2  §5.3: at helper start the close is done again only when the node should be silent, the verdict is valid
//	      and a radio is (or may be) up

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// silenceTree: one phy with one network device whose flags are `flags` ("" = no flags file).
func silenceTree(t *testing.T, flags string) string {
	t.Helper()
	root := t.TempDir()
	dev := filepath.Join(root, "sys/devices/platform/soc/x")
	for _, d := range []string{dev, filepath.Join(root, "sys/class/ieee80211/phy0"), filepath.Join(root, "sys/class/net/wlh0"),
		filepath.Join(root, "sys/class/net/eth0")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(dev, filepath.Join(root, "sys/class/ieee80211/phy0/device")); err != nil {
		t.Skipf("symlinks not available here: %v", err)
	}
	os.Symlink(filepath.Join(root, "sys/class/ieee80211/phy0"), filepath.Join(root, "sys/class/net/wlh0/phy80211"))
	os.WriteFile(filepath.Join(root, "sys/class/net/eth0/flags"), []byte("0x1003\n"), 0o644)
	if flags != "" {
		os.WriteFile(filepath.Join(root, "sys/class/net/wlh0/flags"), []byte(flags+"\n"), 0o644)
	}
	return root
}

func TestSilenceOnAir(t *testing.T) {
	if !silenceOnAir(silenceTree(t, "0x1003")) {
		t.Fatal("an UP wireless interface is not on air")
	}
	if silenceOnAir(silenceTree(t, "0x1002")) {
		t.Fatal("a wireless interface that exists but is down counts as on air (47ee: phy1-ap0 stays, operstate down)")
	}
	if !silenceOnAir(silenceTree(t, "")) {
		t.Fatal("a kernel that cannot be read counts as NOT on air — the owner would be told the node is silent")
	}
}

func TestSilenceLinksDown(t *testing.T) {
	var got []string
	sys := radioSys{
		kernPhys: func() ([]kernPhy, error) { return nil, errors.New("netifd does not answer") },
		linkDown: func(r, dev string) error { got = append(got, r+":"+dev); return nil },
	}
	if err := silenceLinksDown(sys, silenceTree(t, "0x1003")); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != ":wlh0" {
		t.Fatalf("link-down calls %v, want [:wlh0] (read from sysfs when netifd does not answer)", got)
	}
	got = nil
	sys.kernPhys = func() ([]kernPhy, error) {
		return []kernPhy{{Name: "phy0", Radio: "radio1", UpDevs: []string{"wlh0", "bad name"}}, {Name: "phy1", Radio: "radio0"}}, nil
	}
	if err := silenceLinksDown(sys, "/nonexistent"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "radio1:wlh0" {
		t.Fatalf("link-down calls %v, want [radio1:wlh0] (a name that may not go on a command line is skipped)", got)
	}
}

func TestSilenceRedoAtStart(t *testing.T) {
	for _, c := range []struct {
		name                  string
		want, onAir, degraded bool
		verdict               string
		redo                  bool
	}{
		{"silent, valid, a radio up", true, true, false, "valid", true},
		{"silent, valid, radios down (boot-silenced)", true, false, false, "valid", false},
		{"not silent", false, true, false, "valid", false},
		{"silent but f5: the rescue reboot stays", true, true, false, "f5", false},
		{"silent, no verdict this boot", true, true, false, "", false},
		// code review MINOR-1: a boot that only silences (unpersisted.cbor was broken) closes the gate even when no
		// radio is up yet — its uci is not "disabled", so the radios would still come up later in this boot
		{"degraded boot, radios not up yet", true, false, true, "valid", true},
		{"degraded boot, f5", true, false, true, "f5", false},
	} {
		if got := silenceRedoAtStart(c.want, c.verdict, c.onAir, c.degraded); got != c.redo {
			t.Errorf("%s: redo %v, want %v", c.name, got, c.redo)
		}
	}
}
