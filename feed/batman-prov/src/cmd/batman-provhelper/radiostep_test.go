package main

// #255 runtime apply, the radio step A8 and the settle A2 (docs/design/255-radio-owner-design-v3.md §5.2, §5.4): after
// the keys were written and read back, the radios follow the wireless file without a reboot, and the step passes only
// on what netifd AND the kernel say — "nothing to check" never passes by itself.
// The status fixture is a capture of `ubus call network.wireless status` on the chip node (claimed, not a member, no
// AP; 2026-12-11), secrets and names never in it. Trace (255-radio-owner-trace.md): D4 (settle), D9.
// Written before the code.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeRadio struct {
	t       *testing.T
	st      map[string]*radioStatus
	calls   []string
	now     time.Time
	ssid    map[string]string
	meshOK  bool
	hardif  map[string]bool
	conf    map[string]string   // radio -> hash of its generated config
	upDevs  map[string][]string // radio -> netdevs UP in the kernel ("" = a phy no radio owns)
	confErr error
	kernErr error
	onUp    func(radio string)
	onLoad  func()
	onDown  func(radio, dev string)
}

func newFakeRadio(t *testing.T) *fakeRadio {
	b, err := os.ReadFile("testdata/wireless-status-claimed-nonmember.json")
	if err != nil {
		t.Fatal(err)
	}
	st, err := parseWirelessStatus(b)
	if err != nil {
		t.Fatal(err)
	}
	return &fakeRadio{t: t, st: st, now: time.Unix(5000, 0), ssid: map[string]string{}, hardif: map[string]bool{},
		conf: map[string]string{}, upDevs: map[string][]string{}}
}

func (f *fakeRadio) sys() radioSys {
	return radioSys{
		status: func() (map[string]*radioStatus, error) {
			f.calls = append(f.calls, "status")
			out := map[string]*radioStatus{}
			for k, v := range f.st {
				c := *v
				out[k] = &c
			}
			return out, nil
		},
		reload: func() error {
			f.calls = append(f.calls, "reload")
			if f.onLoad != nil {
				f.onLoad()
			}
			return nil
		},
		wifiUp: func(r string) error {
			f.calls = append(f.calls, "up:"+r)
			if f.onUp != nil {
				f.onUp(r)
			}
			return nil
		},
		ifSSID:   func(dev string) (string, error) { return f.ssid[dev], nil },
		meshUp:   func() bool { return f.meshOK },
		hardif:   func(dev string) bool { return f.hardif[dev] },
		confHash: func(r string) (string, error) { return f.conf[r], f.confErr },
		kernPhys: func() ([]kernPhy, error) {
			if f.kernErr != nil {
				return nil, f.kernErr
			}
			var out []kernPhy
			for r, devs := range f.upDevs {
				out = append(out, kernPhy{Name: "phy-of-" + r, Radio: r, UpDevs: devs})
			}
			return out, nil
		},
		radioDown: func(r string) error { f.calls = append(f.calls, "netifd-down:"+r); return nil },
		linkDown: func(r, dev string) error {
			f.calls = append(f.calls, "link-down:"+dev)
			if f.onDown != nil {
				f.onDown(r, dev)
			}
			return nil
		},
		sleep: func(d time.Duration) { f.now = f.now.Add(d) },
		now:   func() time.Time { return f.now },
	}
}

func (f *fakeRadio) n(prefix string) int {
	c := 0
	for _, s := range f.calls {
		if strings.HasPrefix(s, prefix) {
			c++
		}
	}
	return c
}

// The capture parses, and the fields the step reads are the ones netifd gives.
func TestParseWirelessStatus(t *testing.T) {
	f := newFakeRadio(t)
	r0, r1 := f.st["radio0"], f.st["radio1"]
	if r0 == nil || r1 == nil || !r0.Up || r0.Pending || r0.Disabled || r0.RetrySetupFailed || r1.Up || !r1.Disabled ||
		!strings.HasSuffix(r0.Config.Path, "mmc1:0001:1") || len(r0.Interfaces) != 0 {
		t.Fatalf("radio0 %+v radio1 %+v", r0, r1)
	}
	if _, err := parseWirelessStatus([]byte(`{"radio0": 3}`)); err == nil {
		t.Fatal("a status that is not the netifd shape parsed")
	}
	if _, err := parseWirelessStatus([]byte(`{}`)); err == nil {
		t.Fatal("a status without radios parsed")
	}
	var ifc radioStatus
	js := `{"up":true,"interfaces":[{"section":"s","ifname":"phy0-ap0","config":{"mode":"ap"}}]}`
	if json.Unmarshal([]byte(js), &ifc) != nil || ifc.Interfaces[0].Ifname != "phy0-ap0" || ifc.Interfaces[0].Config.Mode != "ap" {
		t.Fatalf("interface fields %+v", ifc)
	}
}

// A2: every radio settled (pending=false) within the limit; one that stays pending fails.
func TestRadioSettle(t *testing.T) {
	f := newFakeRadio(t)
	if err := radioSettle(f.sys(), 20*time.Second); err != nil {
		t.Fatal(err)
	}
	f.st["radio1"].Pending = true
	start := f.now
	if err := radioSettle(f.sys(), 20*time.Second); err == nil {
		t.Fatal("settled with a radio pending")
	}
	if el := f.now.Sub(start); el < 20*time.Second || el > 22*time.Second {
		t.Fatalf("waited %s", el)
	}
}

// The claim: the file did not change (the AP radio stays enabled without an interface, the HaLow radio disabled) —
// no reload, no wifi up, the enabled radio is verified up, the disabled one verified down in the kernel.
func TestRadioStepClaim(t *testing.T) {
	f := newFakeRadio(t)
	f.upDevs["radio0"] = []string{"wlan0"} // the enabled radio's own device is up: never taken down
	p := radioPlan{Enabled: []string{"radio0"}, All: []string{"radio0", "radio1"}}
	if err := radioStep(f.sys(), p, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if f.n("reload") != 0 || f.n("up:") != 0 || f.n("netifd-down") != 0 || f.n("link-down") != 0 {
		t.Fatalf("calls %v", f.calls)
	}
}

// §5.4 point 1: reload only when the wireless file changed.
func TestRadioStepReloadsOnlyOnAChange(t *testing.T) {
	f := newFakeRadio(t)
	p := radioPlan{FileChanged: true, Enabled: []string{"radio0"}, All: []string{"radio0", "radio1"}}
	if err := radioStep(f.sys(), p, 30*time.Second); err != nil || f.n("reload") != 1 {
		t.Fatalf("%v %v", err, f.calls)
	}
}

// §5.4 point 3: an enabled radio that is down, or whose setup was refused, gets one `wifi up` of its own; never a
// `wifi down` on the way.
func TestRadioStepBringsUpWhatIsDown(t *testing.T) {
	for name, set := range map[string]func(r *radioStatus){
		"down":               func(r *radioStatus) { r.Up = false },
		"retry_setup_failed": func(r *radioStatus) { r.RetrySetupFailed = true },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeRadio(t)
			set(f.st["radio0"])
			f.onUp = func(r string) { f.st[r].Up, f.st[r].RetrySetupFailed = true, false }
			p := radioPlan{Enabled: []string{"radio0"}, All: []string{"radio0", "radio1"}}
			if err := radioStep(f.sys(), p, 30*time.Second); err != nil {
				t.Fatal(err)
			}
			if f.n("up:radio0") != 1 || f.n("up:radio1") != 0 || f.n("netifd-down") != 0 {
				t.Fatalf("calls %v", f.calls)
			}
		})
	}
}

// §5.4 point 4: within the limit every enabled radio is up, settled and not failed — else the step fails (F2).
func TestRadioStepFailsWhenARadioStaysDown(t *testing.T) {
	f := newFakeRadio(t)
	f.st["radio0"].Up = false
	p := radioPlan{Enabled: []string{"radio0"}, All: []string{"radio0", "radio1"}}
	start := f.now
	if err := radioStep(f.sys(), p, 30*time.Second); err == nil {
		t.Fatal("passed with the enabled radio down")
	}
	if el := f.now.Sub(start); el < 30*time.Second || el > 33*time.Second {
		t.Fatalf("gave up after %s", el)
	}
	if n := f.n("up:radio0"); n != 1 {
		t.Fatalf("%d `wifi up` of the radio that stays down, want exactly 1", n)
	}
	// a radio the plan enables that netifd does not know is a failure, not "nothing to check"
	f = newFakeRadio(t)
	p = radioPlan{Enabled: []string{"radio0", "radio7"}, All: []string{"radio0", "radio1", "radio7"}}
	if err := radioStep(f.sys(), p, 30*time.Second); err == nil {
		t.Fatal("passed with an enabled radio netifd does not list")
	}
}

// §5.4 point 4, the AP: its interface carries the plan's SSID in the kernel.
func TestRadioStepAP(t *testing.T) {
	mk := func() (*fakeRadio, radioPlan) {
		f := newFakeRadio(t)
		f.st["radio0"].Interfaces = []radioIface{{Ifname: "phy1-ap0"}}
		f.st["radio0"].Interfaces[0].Config.Mode = "ap"
		return f, radioPlan{FileChanged: true, Enabled: []string{"radio0"}, All: []string{"radio0", "radio1"},
			APRadio: "radio0", APSSID: "want-ssid"}
	}
	f, p := mk()
	f.ssid["phy1-ap0"] = "want-ssid"
	if err := radioStep(f.sys(), p, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	f, p = mk()
	f.ssid["phy1-ap0"] = "the-old-ssid"
	if err := radioStep(f.sys(), p, 30*time.Second); err == nil {
		t.Fatal("passed with the old SSID on the air")
	}
	// an AP that is not beaconing has no ssid line, and a plan without an SSID is no plan: "" never equals ""
	f, p = mk()
	p.APSSID = ""
	if err := radioStep(f.sys(), p, 30*time.Second); err == nil {
		t.Fatal("passed with an empty SSID on both sides")
	}
	f, p = mk()
	f.st["radio0"].Interfaces[0].Ifname = "phy1-ap0; reboot"
	f.ssid["phy1-ap0; reboot"] = "want-ssid"
	if err := radioStep(f.sys(), p, 30*time.Second); err == nil {
		t.Fatal("an interface name with shell characters reached a command")
	}
	f, p = mk()
	f.st["radio0"].Interfaces = nil
	f.ssid[""] = "want-ssid" // whatever a lookup without a device answers
	if err := radioStep(f.sys(), p, 30*time.Second); err == nil {
		t.Fatal("passed with no AP interface")
	}
}

// §5.4 point 4, the mesh: meshjoin_radio_up AND the mesh interface is a batman-adv hardif.
func TestRadioStepMesh(t *testing.T) {
	mk := func() (*fakeRadio, radioPlan) {
		f := newFakeRadio(t)
		r := f.st["radio1"]
		r.Up, r.Disabled = true, false
		r.Interfaces = []radioIface{{Ifname: "morse0"}}
		r.Interfaces[0].Config.Mode = "mesh"
		return f, radioPlan{FileChanged: true, Enabled: []string{"radio0", "radio1"}, All: []string{"radio0", "radio1"},
			MeshRadio: "radio1"}
	}
	f, p := mk()
	f.meshOK, f.hardif["morse0"] = true, true
	if err := radioStep(f.sys(), p, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	f, p = mk()
	f.meshOK = true
	if err := radioStep(f.sys(), p, 30*time.Second); err == nil {
		t.Fatal("passed with the mesh interface outside batman-adv")
	}
	f, p = mk()
	f.hardif["morse0"] = true
	if err := radioStep(f.sys(), p, 30*time.Second); err == nil {
		t.Fatal("passed with the mesh not up on its mesh id")
	}
}

// §5.4 point 4, the new secret is in use: a radio whose key options changed must show a setup that ran again (its
// generated config changed); one more `wifi up` is tried, then it is a failure.
func TestRadioStepKeyChangeNeedsANewSetup(t *testing.T) {
	mk := func() (*fakeRadio, radioPlan) {
		f := newFakeRadio(t)
		f.conf["radio0"] = "h1"
		return f, radioPlan{FileChanged: true, Enabled: []string{"radio0"}, All: []string{"radio0", "radio1"},
			KeyChanged: map[string]bool{"radio0": true}, ConfBefore: map[string]string{"radio0": "h1"}}
	}
	f, p := mk()
	f.onLoad = func() { f.conf["radio0"] = "h2" }
	if err := radioStep(f.sys(), p, 30*time.Second); err != nil || f.n("up:") != 0 {
		t.Fatalf("%v %v", err, f.calls)
	}
	f, p = mk()
	f.onUp = func(string) { f.conf["radio0"] = "h2" }
	if err := radioStep(f.sys(), p, 30*time.Second); err != nil || f.n("up:radio0") != 1 {
		t.Fatalf("the extra wifi up: %v %v", err, f.calls)
	}
	f, p = mk()
	if err := radioStep(f.sys(), p, 30*time.Second); err == nil || f.n("up:radio0") != 1 {
		t.Fatalf("passed with the old generated config: %v %v", err, f.calls)
	}
	// a hash that could not be taken proves nothing (security review: "unreadable" read as "changed")
	f, p = mk()
	f.conf["radio0"], f.confErr = "", errors.New("ubus timed out")
	if err := radioStep(f.sys(), p, 30*time.Second); err == nil {
		t.Fatal("an unreadable generated config counted as a new setup")
	}
}

// §5.4 points 5 and 6: a radio the plan disables must have no interface UP in the kernel, whatever netifd says; the
// measured remedy is tried once, and a device that stays up is a failure. Also with no radio enabled at all.
func TestRadioStepDisabledRadioMustBeDownInTheKernel(t *testing.T) {
	f := newFakeRadio(t)
	f.upDevs["radio1"] = []string{"morse0"}
	f.onDown = func(r, dev string) { f.upDevs[r] = nil }
	p := radioPlan{Enabled: []string{"radio0"}, All: []string{"radio0", "radio1"}}
	if err := radioStep(f.sys(), p, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if f.n("netifd-down:radio1") != 1 || f.n("link-down:morse0") != 1 || f.n("netifd-down:radio0") != 0 {
		t.Fatalf("calls %v", f.calls)
	}
	f = newFakeRadio(t)
	f.upDevs["radio1"] = []string{"morse0"}
	if err := radioStep(f.sys(), p, 30*time.Second); err == nil {
		t.Fatal("passed with a disabled radio still up in the kernel")
	}
	// silence: nothing enabled — the check of what is down still runs
	f = newFakeRadio(t)
	f.st["radio0"].Up, f.st["radio0"].Disabled = false, true
	f.upDevs["radio0"] = []string{"wlan0"}
	p = radioPlan{All: []string{"radio0", "radio1"}}
	if err := radioStep(f.sys(), p, 30*time.Second); err == nil {
		t.Fatal("an empty plan passed without looking at the kernel")
	}
	var e *radioErr
	if !errors.As(radioStep(f.sys(), p, 30*time.Second), &e) {
		t.Fatal("not a radioErr")
	}
	// security review (MAJOR): a phy that is no radio of netifd — a radio whose path does not match, or one netifd
	// never listed — with an interface up is a failure: there is nothing to ask netifd to take down
	f = newFakeRadio(t)
	f.upDevs[""] = []string{"wlan7"}
	p = radioPlan{Enabled: []string{"radio0"}, All: []string{"radio0", "radio1"}}
	if err := radioStep(f.sys(), p, 30*time.Second); err == nil || f.n("link-down") != 0 {
		t.Fatalf("passed with an unowned phy up: %v %v", err, f.calls)
	}
	// the kernel could not be read: never "nothing is up"
	f = newFakeRadio(t)
	f.kernErr = errors.New("sysfs")
	if err := radioStep(f.sys(), p, 30*time.Second); err == nil {
		t.Fatal("passed without reading the kernel")
	}
}

// The plan of the radio step is read from the wireless file as the keys step left it (named uci gets) and from
// netifd's list of radios — never from what netifd had applied before.
func TestBuildRadioPlan(t *testing.T) {
	f := newFakeRadio(t)
	uci := map[string]string{
		"wireless.@wifi-device[0]":         "wifi-device",
		"wireless.@wifi-device[1]":         "wifi-device",
		"wireless.radio0.type":             "mac80211",
		"wireless.radio1.type":             "morse",
		"wireless.radio1.disabled":         "1",
		"wireless.@wifi-iface[0]":          "wifi-iface",
		"wireless.@wifi-iface[0].device":   "radio0",
		"wireless.@wifi-iface[0].mode":     "ap",
		"wireless.@wifi-iface[0].ssid":     "whatever-the-file-says", // the plan's SSID is the plan's, not this
		"wireless.@wifi-iface[1]":          "wifi-iface",
		"wireless.@wifi-iface[1].device":   "radio1",
		"wireless.@wifi-iface[1].mode":     "mesh",
		"wireless.@wifi-iface[1].disabled": "1",
	}
	get := func(k string) (string, bool) { v, ok := uci[k]; return v, ok }
	in := radioPlanIn{Status: f.st, Get: get, WantAP: true, APSSID: "want-ssid", WantMesh: false, ShaBefore: "a", ShaNow: "b",
		Changed:    []string{"wireless.@wifi-iface[0].key", "wireless.@wifi-iface[0].ssid", "dropbear.@dropbear[0].PasswordAuth"},
		ConfBefore: map[string]string{"radio0": "h1"}}
	p, err := buildRadioPlan(in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(p.All, ",") != "radio0,radio1" || strings.Join(p.Enabled, ",") != "radio0" || !p.FileChanged ||
		p.APRadio != "radio0" || p.APSSID != "want-ssid" || p.MeshRadio != "" || !p.KeyChanged["radio0"] ||
		len(p.KeyChanged) != 1 || p.ConfBefore["radio0"] != "h1" {
		t.Fatalf("plan %+v", p)
	}
	// the file is as before: no reload; an SSID change alone is not a key change
	in.ShaNow, in.Changed = "a", []string{"wireless.@wifi-iface[0].ssid"}
	if p, _ = buildRadioPlan(in); p.FileChanged || len(p.KeyChanged) != 0 {
		t.Fatalf("plan %+v", p)
	}
	// an interface the file disables is not an interface of the plan
	in.WantMesh = true
	if _, err := buildRadioPlan(in); err == nil {
		t.Fatal("a disabled mesh interface was taken as the plan's mesh")
	}
	// a member: the mesh interface enabled
	delete(uci, "wireless.radio1.disabled")
	delete(uci, "wireless.@wifi-iface[1].disabled")
	in.WantMesh = true
	if p, _ = buildRadioPlan(in); p.MeshRadio != "radio1" || strings.Join(p.Enabled, ",") != "radio0,radio1" {
		t.Fatalf("plan %+v", p)
	}
	// the plan wants an AP / a mesh and the file names none: an error, not a plan with nothing to check
	in.WantAP = true
	delete(uci, "wireless.@wifi-iface[0].mode")
	if _, err := buildRadioPlan(in); err == nil {
		t.Fatal("a plan with an AP and no AP interface in the file")
	}
	uci["wireless.@wifi-iface[0].mode"] = "ap"
	uci["wireless.@wifi-iface[1].mode"] = "sta"
	if _, err := buildRadioPlan(in); err == nil {
		t.Fatal("a plan with a mesh and no mesh interface in the file")
	}
	// the file has a radio netifd has not loaded (or the other way round): no plan
	uci["wireless.@wifi-iface[1].mode"] = "mesh"
	uci["wireless.@wifi-device[2]"] = "wifi-device"
	if _, err := buildRadioPlan(in); err == nil {
		t.Fatal("a plan although the file and netifd disagree about the radios")
	}
	delete(uci, "wireless.@wifi-device[2]")
	if _, err := buildRadioPlan(in); err != nil {
		t.Fatal(err)
	}
	// an AP without an SSID in the plan
	in.APSSID = ""
	if _, err := buildRadioPlan(in); err == nil {
		t.Fatal("a plan with an AP and no SSID")
	}
	in.APSSID = "want-ssid"
	// a radio name that is not a plain name never reaches a command line
	in.Status = map[string]*radioStatus{"radio0; reboot": {}}
	in.WantAP, in.WantMesh = false, false
	if _, err := buildRadioPlan(in); err == nil {
		t.Fatal("a radio name with shell characters was accepted")
	}
}

// What the kernel tools print (captured on the chip node, 2026-12-11).
func TestRadioParsers(t *testing.T) {
	iw := "Interface phy1-ap0\n\tifindex 9\n\twdev 0x100000003\n\taddr 88:a2:9e:b5:6c:8a\n\tssid my net 5\n\ttype AP\n\tchannel 36 (5180 MHz), width: 80 MHz, center1: 5210 MHz\n"
	if got := iwSSID(iw); got != "my net 5" {
		t.Fatalf("ssid %q", got)
	}
	if got := iwSSID("Interface wlan0\n\tifindex 4\n\ttype managed\n"); got != "" {
		t.Fatalf("ssid of an interface without one: %q", got)
	}
	bat := "morse0: active\nwlan9: inactive\n"
	if !batctlHasIf(bat, "morse0") || batctlHasIf(bat, "morse") || batctlHasIf(bat, "wlan0") || batctlHasIf("", "morse0") ||
		batctlHasIf(bat, "wlan9") {
		t.Fatal("batctl if parsing")
	}
	if !linkFlagsUp("0x1003\n") || linkFlagsUp("0x1002\n") || linkFlagsUp("") || linkFlagsUp("zz") {
		t.Fatal("link flags")
	}
}

// The kernel's side of "which radios are up", read from sysfs: every phy, the radio that owns it by netifd's path
// rule, its devices that are UP. A phy nobody owns is listed as such; what cannot be read is an error.
func TestNodeKernPhys(t *testing.T) {
	root := t.TempDir()
	mk := func(p string) string {
		d := filepath.Join(root, p)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	link := func(target, name string) {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	spi := mk("sys/devices/platform/soc/fe204000.spi/spi_master/spi0/spi0.0")
	mmc := mk("sys/devices/platform/soc/fe300000.mmcnr/mmc_host/mmc1/mmc1:0001/mmc1:0001:1")
	usb := mk("sys/devices/platform/usb/1-1")
	for phy, dev := range map[string]string{"phy0": spi, "phy1": mmc, "phy2": usb} {
		mk("sys/class/ieee80211/" + phy)
		link(dev, "sys/class/ieee80211/"+phy+"/device")
	}
	netdev := func(name, phy, flags string) {
		mk("sys/class/net/" + name)
		if phy != "" {
			link(filepath.Join(root, "sys/class/ieee80211", phy), "sys/class/net/"+name+"/phy80211")
		}
		os.WriteFile(filepath.Join(root, "sys/class/net", name, "flags"), []byte(flags+"\n"), 0o644)
	}
	netdev("morse0", "phy0", "0x1003")
	netdev("wlan0", "phy1", "0x1002")
	netdev("wlan7", "phy2", "0x1003")
	netdev("eth0", "", "0x1003")
	f := newFakeRadio(t)
	phys, err := nodeKernPhys(root, f.st)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range phys {
		got[p.Name] = p.Radio + ":" + strings.Join(p.UpDevs, ",")
	}
	if got["phy0"] != "radio1:morse0" || got["phy1"] != "radio0:" || got["phy2"] != ":wlan7" || len(got) != 3 {
		t.Fatalf("phys %v", got)
	}
	// a radio without a path owns no phy: its phy shows as nobody's
	f.st["radio1"].Config.Path = ""
	phys, _ = nodeKernPhys(root, f.st)
	for _, p := range phys {
		if p.Name == "phy0" && (p.Radio != "" || len(p.UpDevs) != 1) {
			t.Fatalf("phy0 %+v", p)
		}
	}
	// a device whose flags cannot be read is an error, not "down"
	os.Remove(filepath.Join(root, "sys/class/net/morse0/flags"))
	if _, err := nodeKernPhys(root, f.st); err == nil {
		t.Fatal("an unreadable device counted as down")
	}
}
