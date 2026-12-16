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
	// a plain file in /sys/class/net (the bonding driver's `bonding_masters`) is not a device: it must not make the
	// kernel "unreadable" — a silenced node would be shown as transmitting, and the runtime applier would fail
	plain := silenceTree(t, "0x1002")
	if err := os.WriteFile(filepath.Join(plain, "sys/class/net/bonding_masters"), []byte("bond0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if silenceOnAir(plain) {
		t.Fatal("a plain file in /sys/class/net made a node with its radios down count as on air")
	}
	// code review MINOR-2: flags that do not parse, and a sysfs that is not there, are "cannot be read" too
	if !silenceOnAir(silenceTree(t, "zz")) {
		t.Fatal("unparsable flags count as down")
	}
	if !silenceOnAir(filepath.Join(t.TempDir(), "no-such-root")) {
		t.Fatal("a missing /sys/class/net counts as no radio up")
	}
}

// the radio of each phy comes from uci (its path), never from netifd: with netifd not answering, the HaLow device
// still gets its radio (the link-down deletes it by radio type) — 47ee 2026-12-13: with netifd stopped the radios
// stayed on air for 65 s after silence.enter
func TestSilenceRadiosFromUCI(t *testing.T) {
	root := silenceTree(t, "0x1003")
	get := func(k string) (string, bool, error) {
		switch k {
		case "wireless.radio1.path":
			return "platform/soc/x", true, nil
		case "wireless.radio0.path":
			return "platform/soc/other", true, nil
		}
		return "", false, nil
	}
	st := silenceRadios(get)
	if len(st) != 2 || st["radio1"].Config.Path != "platform/soc/x" {
		t.Fatalf("radios from uci: %v", st)
	}
	phys, err := nodeKernPhys(root, st)
	if err != nil || len(phys) != 1 || phys[0].Radio != "radio1" {
		t.Fatalf("phys %+v (%v), want phy0 = radio1", phys, err)
	}
	// uci not readable: no radio names, the devices are still found (and only set down)
	bad := silenceRadios(func(string) (string, bool, error) { return "", false, errors.New("uci") })
	if len(bad) != 0 {
		t.Fatalf("unreadable uci gave radios %v", bad)
	}
}

func TestSilenceLinksDown(t *testing.T) {
	var got []string
	down := func(r, dev string) error { got = append(got, r+":"+dev); return nil }
	root := silenceTree(t, "0x1003")
	// no radio known (uci unreadable): the device is still set down
	if err := silenceLinksDown(down, root, nil); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != ":wlh0" {
		t.Fatalf("link-down calls %v, want [:wlh0]", got)
	}
	got = nil
	st := map[string]*radioStatus{"radio1": {}}
	st["radio1"].Config.Path = "platform/soc/x"
	if err := silenceLinksDown(down, root, st); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "radio1:wlh0" {
		t.Fatalf("link-down calls %v, want [radio1:wlh0] (the radio from uci, without asking netifd)", got)
	}
	// review of the follow-ups MINOR-1: uci names two radios for one phy (a config fault) — the radio is then not
	// known, but the links still go down
	got = nil
	two := map[string]*radioStatus{"radio0": {}, "radio1": {}}
	two["radio0"].Config.Path, two["radio1"].Config.Path = "platform/soc/x", "soc/x"
	if err := silenceLinksDown(down, root, two); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != ":wlh0" {
		t.Fatalf("two uci radios on one phy: link-down calls %v, want [:wlh0]", got)
	}
	// a kernel that cannot be read is an error, not "nothing to do"
	if err := silenceLinksDown(down, filepath.Join(t.TempDir(), "no-such-root"), nil); err == nil {
		t.Fatal("no error for a sysfs that is not there")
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
