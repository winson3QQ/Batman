package main

// The radio step of a change applied without a reboot (#255, docs/design/255-radio-owner-design-v3.md §5.4) and the
// settle before the window (§5.2 A2). The wireless file is already written and read back: this makes the radios
// follow it and passes only on what netifd and the kernel both say. It never takes a radio down on the way to
// success, and "there was nothing to check" is not a pass.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"batman-prov/ckeys"
)

// radioStatus is one radio of `ubus call network.wireless status` (the fields this step reads).
type radioStatus struct {
	Up               bool `json:"up"`
	Pending          bool `json:"pending"`
	Disabled         bool `json:"disabled"`
	RetrySetupFailed bool `json:"retry_setup_failed"`
	Config           struct {
		Path string `json:"path"`
	} `json:"config"`
	Interfaces []radioIface `json:"interfaces"`
}

type radioIface struct {
	Section string `json:"section"`
	Ifname  string `json:"ifname"`
	Config  struct {
		Mode string `json:"mode"`
	} `json:"config"`
}

// parseWirelessStatus: an answer that is not netifd's shape, or lists no radio, is an error (never "all good").
func parseWirelessStatus(js []byte) (map[string]*radioStatus, error) {
	var st map[string]*radioStatus
	if err := json.Unmarshal(js, &st); err != nil {
		return nil, fmt.Errorf("wireless status: %v", err)
	}
	if len(st) == 0 {
		return nil, errors.New("wireless status: no radio")
	}
	for name, r := range st {
		if r == nil {
			return nil, fmt.Errorf("wireless status: %s is empty", name)
		}
	}
	return st, nil
}

// radioPlan is what the wireless file asks for, as written by the keys step.
type radioPlan struct {
	FileChanged bool              // the wireless file differs from the one before the window
	Enabled     []string          // E: the radios the file leaves enabled
	All         []string          // every radio of the file
	APRadio     string            // the radio of the AP the file names ("" = no AP)
	APSSID      string            // its SSID
	MeshRadio   string            // the radio of the mesh interface the file names ("" = none)
	KeyChanged  map[string]bool   // radios whose secret options this apply changed
	ConfBefore  map[string]string // their generated config's hash before the window
	// #463 (design v3 §5.5): this apply changed the node's address or phone range (network.ahwlan.* / dhcp.ahwlan.*):
	// netifd and dnsmasq are reloaded even when the wireless file is unchanged, and the step passes only when the
	// kernel's br-ahwlan has WantAddr ("" = not checked).
	NetChanged bool
	WantAddr   string
}

// radioSys is the node (tests give fakes).
type radioSys struct {
	status    func() (map[string]*radioStatus, error)
	reload    func() error                       // ubus call network reload
	wifiUp    func(radio string) error           // /sbin/wifi up <radio>
	ifSSID    func(dev string) (string, error)   // the SSID the kernel has on dev
	meshUp    func() bool                        // meshjoin_radio_up
	hardif    func(dev string) bool              // dev is a batman-adv hard interface
	confHash  func(radio string) (string, error) // hash of the radio's generated hostapd / supplicant config ("" none)
	kernPhys  func() ([]kernPhy, error)          // every wireless phy of the kernel, with its devices that are UP
	radioDown func(radio string) error           // ubus call network.wireless down
	linkDown  func(radio, dev string) error      // ip link set down (and iw del on the HaLow radio)
	// #463: dnsmasq reload; the IPv4 addresses on br-ahwlan (`ip -4 -o addr show dev br-ahwlan`). nil = not wired.
	dhcpReload func() error
	kernAddr   func() ([]string, error)
	// #463 trace L2: ask every client of the node's hotspots to reconnect (count asked, first error). nil = not wired.
	apKick func() (int, error)
	log    func(format string, a ...any) // nil = silent
	sleep     func(time.Duration)
	now       func() time.Time
}

// kernPhy is one wireless phy as the kernel has it. Radio is the netifd radio whose path is this phy's device, ""
// when no radio of the status owns it.
type kernPhy struct {
	Name   string
	Radio  string
	UpDevs []string
}

// reIfName: a network device name that may go on a command line.
var reIfName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,15}$`)

// radioErr: the radio step did not pass (F2).
type radioErr struct{ why string }

func (e *radioErr) Error() string { return e.why } // the caller names the step

func rfail(format string, a ...any) error { return &radioErr{fmt.Sprintf(format, a...)} }

const radioPoll = time.Second

// radioSettle is A2: every radio is settled in netifd (a setup in flight would be torn by what follows).
func radioSettle(s radioSys, limit time.Duration) error {
	end := s.now().Add(limit)
	for {
		st, err := s.status()
		if err == nil {
			var busy []string
			for name, r := range st {
				if r.Pending {
					busy = append(busy, name)
				}
			}
			if len(busy) == 0 {
				return nil
			}
			sort.Strings(busy)
			err = fmt.Errorf("pending: %s", strings.Join(busy, " "))
		}
		if !s.now().Before(end) {
			return rfail("not settled in %s (%v)", limit, err)
		}
		s.sleep(radioPoll)
	}
}

// radioStep is A8.
func radioStep(s radioSys, p radioPlan, limit time.Duration) error {
	end := s.now().Add(limit)
	if p.FileChanged || p.NetChanged {
		if err := s.reload(); err != nil {
			return rfail("network reload: %v", err)
		}
	}
	if p.NetChanged && s.dhcpReload != nil {
		if err := s.dhcpReload(); err != nil {
			return rfail("dnsmasq reload: %v", err)
		}
	}
	kicked := map[string]bool{}   // one `wifi up` per radio that is down
	rekicked := map[string]bool{} // one more per radio whose new secret is not in use yet
	var last error
	for {
		last = radioCheck(s, p, kicked, rekicked)
		if last == nil {
			break
		}
		if !s.now().Before(end) {
			return rfail("%v (after %s)", last, limit)
		}
		s.sleep(radioPoll)
	}
	if err := radioOff(s, p); err != nil {
		return err
	}
	if err := addrCheck(s, p, end); err != nil {
		return err
	}
	// #463 trace L2: the address is on the kernel now; the hotspot's phones still hold a lease from the old range and
	// would renew to the old address. A failed kick does not fail the step (fail-open): the address IS applied, and
	// the cost of a missed kick is the slow path the phones take by themselves.
	if p.NetChanged && s.apKick != nil {
		n, err := s.apKick()
		if s.log != nil {
			s.log("apply: address changed: %d hotspot client(s) asked to reconnect (%v)", n, err)
		}
	}
	return nil
}

// addrCheck (#463 design v3 §5.5, trace R6): the address R holds is on the kernel's br-ahwlan — read from the kernel,
// never from uci (a uci value that netifd never took would otherwise count as applied). Polled until the step's end.
func addrCheck(s radioSys, p radioPlan, end time.Time) error {
	if p.WantAddr == "" {
		return nil
	}
	if s.kernAddr == nil {
		return rfail("address %s not checked: no kernel reader", "R's")
	}
	var last error
	for {
		got, err := s.kernAddr()
		if err == nil {
			for _, a := range got {
				if a == p.WantAddr {
					return nil
				}
			}
			last = fmt.Errorf("br-ahwlan has %d other address(es)", len(got))
		} else {
			last = err
		}
		if !s.now().Before(end) {
			return rfail("the address R holds is not on br-ahwlan: %v", last)
		}
		s.sleep(radioPoll)
	}
}

// parseKernAddr reads `ip -4 -o addr show dev <dev>` (iproute2 6.11, captured on 47ee 2026-12-13): one line per
// address, "<n>: <dev>    inet <addr>/<len> ...". No line = no address (not an error); a line without an inet field
// is an error (an output we do not know).
func parseKernAddr(out string) ([]string, error) {
	var addrs []string
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		f := strings.Fields(l)
		i := 0
		for i < len(f) && f[i] != "inet" {
			i++
		}
		if i+1 >= len(f) {
			return nil, errors.New("ip addr: a line without an inet field")
		}
		a, _, ok := strings.Cut(f[i+1], "/")
		if ip, err := netip.ParseAddr(a); !ok || err != nil || !ip.Is4() {
			return nil, errors.New("ip addr: not an IPv4 address/prefix")
		}
		addrs = append(addrs, a)
	}
	return addrs, nil
}

// radioCheck is one round of points 2–4: nil = every enabled radio is where the file wants it.
func radioCheck(s radioSys, p radioPlan, kicked, rekicked map[string]bool) error {
	st, err := s.status()
	if err != nil {
		return err
	}
	for _, name := range p.Enabled {
		r := st[name]
		if r == nil {
			return fmt.Errorf("%s: netifd does not list it", name)
		}
		if r.Pending {
			return fmt.Errorf("%s: pending", name)
		}
		if !r.Up || r.RetrySetupFailed {
			if !kicked[name] {
				kicked[name] = true
				if err := s.wifiUp(name); err != nil {
					return fmt.Errorf("%s: wifi up: %v", name, err)
				}
			}
			return fmt.Errorf("%s: not up", name)
		}
		if p.KeyChanged[name] && !confChanged(s, p, name) {
			if !rekicked[name] {
				rekicked[name] = true
				if err := s.wifiUp(name); err != nil {
					return fmt.Errorf("%s: wifi up: %v", name, err)
				}
			}
			return fmt.Errorf("%s: its setup did not run again (the new secret is not in use)", name)
		}
	}
	if p.APRadio != "" && contains(p.Enabled, p.APRadio) {
		dev := ifaceOf(st[p.APRadio], "ap")
		if dev == "" {
			return errors.New("the AP has no interface")
		}
		if !reIfName.MatchString(dev) || p.APSSID == "" {
			return errors.New("the AP's interface name or the plan's SSID is not usable")
		}
		if got, err := s.ifSSID(dev); err != nil || got == "" || got != p.APSSID {
			return errors.New("the AP is not on the SSID of the plan") // never the values
		}
	}
	if p.MeshRadio != "" && contains(p.Enabled, p.MeshRadio) {
		dev := ifaceOf(st[p.MeshRadio], "mesh")
		if dev == "" || !reIfName.MatchString(dev) {
			return errors.New("the mesh has no interface")
		}
		if !s.meshUp() {
			return errors.New("the mesh is not up on its mesh id")
		}
		if !s.hardif(dev) {
			return errors.New("the mesh interface is not in batman-adv")
		}
	}
	return nil
}

// confChanged: the radio's generated config is proven to differ from the one before the window. A hash that could
// not be taken proves nothing.
func confChanged(s radioSys, p radioPlan, name string) bool {
	h, err := s.confHash(name)
	return err == nil && h != p.ConfBefore[name]
}

// radioOff is points 5 and 6, from the kernel's side: every wireless phy that is not an enabled radio's has no
// interface UP — a disabled radio's phy, and a phy no radio of netifd owns (then there is nothing to ask netifd to
// take down: it is a failure). The measured remedy (netifd down, link down) is tried once per disabled radio.
func radioOff(s radioSys, p radioPlan) error {
	phys, err := s.kernPhys()
	if err != nil {
		return rfail("kernel state not read: %v", err)
	}
	tried := false
	for _, ph := range phys {
		if len(ph.UpDevs) == 0 || (ph.Radio != "" && contains(p.Enabled, ph.Radio)) {
			continue
		}
		if ph.Radio == "" {
			return rfail("%s is no radio of the plan and has an interface up (%s)", ph.Name, strings.Join(ph.UpDevs, " "))
		}
		tried = true
		if err := s.radioDown(ph.Radio); err != nil {
			return rfail("%s: disabled but up; netifd down: %v", ph.Radio, err)
		}
		for _, d := range ph.UpDevs {
			if !reIfName.MatchString(d) {
				return rfail("%s: a device name that is not a plain name", ph.Radio)
			}
			if err := s.linkDown(ph.Radio, d); err != nil {
				return rfail("%s: disabled but %s is up; link down: %v", ph.Radio, d, err)
			}
		}
	}
	if !tried {
		return nil
	}
	if phys, err = s.kernPhys(); err != nil {
		return rfail("kernel state not read: %v", err)
	}
	for _, ph := range phys {
		if len(ph.UpDevs) > 0 && !(ph.Radio != "" && contains(p.Enabled, ph.Radio)) {
			return rfail("%s (%s): disabled but still up in the kernel (%s)", ph.Name, ph.Radio, strings.Join(ph.UpDevs, " "))
		}
	}
	return nil
}

func ifaceOf(r *radioStatus, mode string) string {
	if r == nil {
		return ""
	}
	for _, i := range r.Interfaces {
		if i.Config.Mode == mode && i.Ifname != "" {
			return i.Ifname
		}
	}
	return ""
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// ---- the plan, from the file -----------------------------------------------------------------------------------------

type radioPlanIn struct {
	Status     map[string]*radioStatus
	Get        func(key string) (string, bool) // a named uci get
	WantAP     bool                            // the keys step wrote an AP
	APSSID     string                          // its SSID, from the plan (never read back from the file)
	WantMesh   bool                            // the keys step wrote a mesh
	ShaBefore  string                          // the wireless file before the window
	ShaNow     string
	Changed    []string // the uci keys the keys step changed (names)
	ConfBefore map[string]string
}

var reRadioName = regexp.MustCompile(`^[A-Za-z0-9_]{1,32}$`)

const maxIfaces = 64

// buildRadioPlan reads what the wireless file asks for now.
func buildRadioPlan(in radioPlanIn) (radioPlan, error) {
	p := radioPlan{FileChanged: in.ShaBefore != in.ShaNow || in.ShaNow == "", KeyChanged: map[string]bool{},
		ConfBefore: in.ConfBefore}
	for _, k := range in.Changed {
		if strings.HasPrefix(k, "network.ahwlan.") || strings.HasPrefix(k, "dhcp.ahwlan.") {
			p.NetChanged = true // #463: the address or the phone range changed
		}
	}
	for name := range in.Status {
		if !reRadioName.MatchString(name) {
			return radioPlan{}, errors.New("radio: a radio name that is not a plain name")
		}
		p.All = append(p.All, name)
		if v, _ := in.Get("wireless." + name + ".disabled"); v != "1" {
			p.Enabled = append(p.Enabled, name)
		}
	}
	sort.Strings(p.All)
	sort.Strings(p.Enabled)
	// netifd's radios are the file's wifi-devices: one the file has and netifd has not loaded would be in neither list
	n := 0
	for ; n <= maxIfaces; n++ {
		if _, ok := in.Get(fmt.Sprintf("wireless.@wifi-device[%d]", n)); !ok {
			break
		}
	}
	if n != len(p.All) {
		return radioPlan{}, fmt.Errorf("radio: the wireless file has %d radios, netifd lists %d", n, len(p.All))
	}
	for i := 0; i < maxIfaces; i++ {
		s := fmt.Sprintf("wireless.@wifi-iface[%d]", i)
		if _, ok := in.Get(s); !ok {
			break
		}
		dev, _ := in.Get(s + ".device")
		if off, _ := in.Get(s + ".disabled"); off == "1" || !contains(p.All, dev) {
			continue
		}
		typ, _ := in.Get("wireless." + dev + ".type")
		switch mode, _ := in.Get(s + ".mode"); {
		case mode == "ap" && typ != "morse" && in.WantAP && p.APRadio == "":
			p.APRadio, p.APSSID = dev, in.APSSID
		case mode == "mesh" && typ == "morse" && in.WantMesh && p.MeshRadio == "":
			p.MeshRadio = dev
		}
	}
	if in.WantAP && in.APSSID == "" {
		return radioPlan{}, errors.New("radio: the plan has an AP without an SSID")
	}
	if in.WantAP && p.APRadio == "" {
		return radioPlan{}, errors.New("radio: the plan has an AP and the wireless file names none")
	}
	if in.WantMesh && p.MeshRadio == "" {
		return radioPlan{}, errors.New("radio: the plan has a mesh and the wireless file names none")
	}
	for _, k := range in.Changed {
		f := strings.Split(k, ".")
		if len(f) != 3 || f[0] != "wireless" || !ckeys.IsSecretOpt(f[2]) {
			continue
		}
		if dev, ok := in.Get("wireless." + f[1] + ".device"); ok && contains(p.All, dev) {
			p.KeyChanged[dev] = true
		}
	}
	return p, nil
}

// ---- what the kernel tools print -------------------------------------------------------------------------------------

// iwSSID: the ssid line of `iw dev <dev> info` ("" = none).
func iwSSID(out string) string {
	for _, l := range strings.Split(out, "\n") {
		if s, ok := strings.CutPrefix(l, "\tssid "); ok {
			return s
		}
	}
	return ""
}

// batctlHasIf: `batctl if` lists dev as an active hard interface.
func batctlHasIf(out, dev string) bool {
	for _, l := range strings.Split(out, "\n") {
		if l == dev+": active" {
			return true
		}
	}
	return false
}

// linkFlagsUp: IFF_UP in /sys/class/net/<dev>/flags.
func linkFlagsUp(s string) bool {
	v, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(s), "0x"), 16, 32)
	return err == nil && v&1 == 1
}
