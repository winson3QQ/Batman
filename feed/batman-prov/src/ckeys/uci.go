package ckeys

// The uci carried keys (design §6.3): dropbear's doors, system.ttylogin, the wireless secrets and radio states, and
// the continuity values. Read key by key (`uci get`; never `uci show`, which prints every secret), written only
// where different through ONE `uci batch` on stdin (secrets never in argv), committing only the configs that changed
// (libuci locks the file while it commits). Sections are chosen by type and index; a radio is the one an interface's
// .device names. The returned change list carries key names only: it is what gets logged.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"batman-prov/rstore"
)

// UCI is the part of uci converge uses.
type UCI interface {
	Get(key string) (value string, ok bool, err error) // uci get: rc 1 "Entry not found" = missing
	Batch(script string) error                         // uci batch, script on stdin
}

// UCIResult: the keys changed, the continuity keys where the overlay holds a non-bootstrap value that differs
// from R (kept; the helper commits them to R, design §6.3 "延續類的規則"), and the hostname the caller must also
// write to the kernel ("" = none): S10 already set the kernel's from the overlay's old value (S8 §5).
type UCIResult struct {
	Changed   []string
	ContDrift []string
	Hostname  string
}

const maxSections = 64

var reDev = regexp.MustCompile(`^[A-Za-z0-9_]{1,32}$`)

// uciPlan: err is fatal (a valid Desired that cannot be applied as a whole); bad holds the configs uci could not
// read. A bad config gets no further lines, the others are still planned and committed: locking down is best effort
// per config (security re-review #455 B MINOR-2); ApplyUCI still returns the read errors.
type uciPlan struct {
	u       UCI
	lines   []string
	changed []string
	cfgs    map[string]bool
	err     error
	bad     map[string]error
}

func cfgOf(k string) string { return strings.SplitN(k, ".", 2)[0] }

// stop: nothing more to plan for config c.
func (p *uciPlan) stop(c string) bool { return p.err != nil || p.bad[c] != nil }

func (p *uciPlan) get(k string) (string, bool) {
	if p.stop(cfgOf(k)) {
		return "", false
	}
	v, ok, err := p.u.Get(k)
	if err != nil {
		p.bad[cfgOf(k)] = err
		return "", false
	}
	return v, ok
}

func (p *uciPlan) note(k string) {
	p.changed = append(p.changed, k)
	p.cfgs[cfgOf(k)] = true
}

func (p *uciPlan) set(k, v string) {
	if cur, ok := p.get(k); p.stop(cfgOf(k)) || (ok && cur == v) {
		return
	}
	if strings.ContainsAny(v, "'\n\x00") {
		p.err = fmt.Errorf("ckeys: unquotable value for %s", k) // validated upstream; never reached on good input
		return
	}
	p.lines = append(p.lines, "set "+k+"='"+v+"'")
	p.note(k)
}

// setList makes k a list with the single entry v (openmanetd and meshpoint write ip6class with add_list; `uci get`
// prints a one-entry list like an option, so an equal value is left as it is).
func (p *uciPlan) setList(k, v string) {
	cur, ok := p.get(k)
	if p.stop(cfgOf(k)) || (ok && cur == v) {
		return
	}
	if ok {
		p.lines = append(p.lines, "delete "+k)
	}
	p.lines = append(p.lines, "add_list "+k+"='"+v+"'")
	p.note(k)
}

func (p *uciPlan) del(k string) {
	if _, ok := p.get(k); p.stop(cfgOf(k)) || !ok {
		return
	}
	p.lines = append(p.lines, "delete "+k)
	p.note(k)
}

// sections lists "<config>.@<type>[i]" that exist.
func (p *uciPlan) sections(config, typ string) []string {
	var out []string
	for i := 0; i < maxSections; i++ {
		s := fmt.Sprintf("%s.@%s[%d]", config, typ, i)
		if _, ok := p.get(s); !ok {
			return out
		}
		out = append(out, s)
	}
	// more sections than walked: never a silent stop (a section past the limit would keep its secrets) — fail closed
	if _, ok := p.get(fmt.Sprintf("%s.@%s[%d]", config, typ, maxSections)); ok {
		p.bad[config] = fmt.Errorf("more than %d %s sections", maxSections, typ)
	}
	return out
}

func onoff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// ApplyUCI writes the uci carried keys of d.
func ApplyUCI(u UCI, d Desired) (UCIResult, error) {
	p := &uciPlan{u: u, cfgs: map[string]bool{}, bad: map[string]error{}}
	// access
	for _, s := range p.sections("dropbear", "dropbear") {
		p.set(s+".PasswordAuth", onoff(d.PasswordAuth))
		p.set(s+".RootPasswordAuth", onoff(d.RootPasswordAuth))
	}
	if d.TTYLogin {
		p.set("system.@system[0].ttylogin", "1")
	}
	// rpcd login (design §6 access keys): root's shadow field, never a password of its own
	for _, s := range p.sections("rpcd", "login") {
		p.set(s+".password", "$p$root")
	}
	wireless(p, d)
	var drift []string
	var host string
	mark, addr := false, false
	if d.Cont != nil {
		drift, addr, mark, host = continuity(p, d)
	}
	if p.err != nil {
		return UCIResult{}, p.err
	}
	if len(p.bad) > 0 && d.Wireless == FromR {
		return UCIResult{}, p.badErr() // valid: all or nothing (the caller locks down)
	}
	res := UCIResult{Changed: p.changed, ContDrift: drift, Hostname: host}
	var berr error
	if len(p.lines) > 0 {
		cfgs := make([]string, 0, len(p.cfgs))
		for c := range p.cfgs {
			cfgs = append(cfgs, c)
		}
		sort.Strings(cfgs)
		script := strings.Join(p.lines, "\n") + "\n"
		for _, c := range cfgs {
			script += "commit " + c + "\n"
		}
		berr = u.Batch(script)
	}
	if err := errors.Join(berr, p.badErr()); err != nil {
		return res, err
	}
	if _, plan := u.(interface{ planOnly() }); addr && !plan {
		// step 2 (S8 §5; #463 design v3 §5.4: on EVERY boot, not only on a bootstrap overlay): every address key reads
		// back; the marker only after that. A power cut or a failure before this leaves the previous values, and the
		// next boot applies again.
		if err := readBackAddr(u, d.Cont.Addr); err != nil {
			return res, err
		}
		if mark {
			if err := markReserved(u); err != nil {
				return res, err
			}
			res.Changed = append(res.Changed, kMarker)
		}
	}
	return res, nil
}

// addrKeys: what openmanetd's address reservation leaves in uci for a (options; the list and the two deleted
// sections are handled beside it).
func addrKeys(a *rstore.Addr) [][2]string {
	return [][2]string{
		{kProto, "static"},
		{"network.ahwlan.device", "br-ahwlan"},
		{kIPAddr, a.IPAddr},
		{kNetmask, ContNetmask},
		{"network.ahwlan.ip6assign", "64"},
		{"network.ahwlan.ip6ifaceid", "eui64"},
		{kDHCP, "dhcp"},
		{"dhcp.ahwlan.interface", "ahwlan"},
		{kStart, strconv.FormatUint(a.DHCPStart, 10)},
		{kLimit, ContDHCPLimit},
		{"dhcp.ahwlan.leasetime", "1h"}, // #463 design v3 §5.2: a phone's new MAC per AP holds an address 1 h, not 12
		{"dhcp.ahwlan.force", "1"},
	}
}

const kIP6Class = "network.ahwlan.ip6class"

// readBackAddr reads every address key back (and that lan's two sections are gone). An error names a key, never a
// value.
func readBackAddr(u UCI, a *rstore.Addr) error {
	want := append(addrKeys(a), [2]string{kIP6Class, "local"})
	for _, kv := range want {
		v, ok, err := u.Get(kv[0])
		if err != nil {
			return err
		}
		if !ok || v != kv[1] {
			return fmt.Errorf("ckeys: carried address read-back: %s", kv[0])
		}
	}
	for _, k := range []string{kLanNet, kLanDHCP} {
		if _, ok, err := u.Get(k); err != nil {
			return err
		} else if ok {
			return fmt.Errorf("ckeys: carried address read-back: %s still there", k)
		}
	}
	return nil
}

// markReserved writes the marker (after readBackAddr) and reads it back.
func markReserved(u UCI) error {
	if err := u.Batch("set " + kMarker + "='1'\ncommit openmanetd\n"); err != nil {
		return err
	}
	if v, _, err := u.Get(kMarker); err != nil {
		return err
	} else if v != "1" {
		return fmt.Errorf("ckeys: carried address read-back: %s", kMarker)
	}
	return nil
}

// badErr: the configs uci could not read, in a fixed order; nil when none.
func (p *uciPlan) badErr() error {
	cs := make([]string, 0, len(p.bad))
	for c := range p.bad {
		cs = append(cs, c)
	}
	sort.Strings(cs)
	var errs []error
	for _, c := range cs {
		errs = append(errs, fmt.Errorf("ckeys: uci %s unreadable: %w", c, p.bad[c]))
	}
	return errors.Join(errs...)
}

func wireless(p *uciPlan, d Desired) {
	fromR := d.Wireless == FromR
	haveMesh := fromR && d.Mesh != nil
	haveAP := fromR && d.AP != nil
	var devs []string
	seen := map[string]bool{}
	meshDev := map[string]bool{}
	meshIfaces := 0
	apNamed := false
	for _, s := range p.sections("wireless", "wifi-iface") {
		mode, _ := p.get(s + ".mode")
		dev, _ := p.get(s + ".device")
		if p.stop("wireless") {
			return
		}
		if mode == "sta" {
			continue // the field uplink: not a carried key (design §6), left as it is
		}
		if typ, _ := p.get("wireless." + dev); !reDev.MatchString(dev) || typ != "wifi-device" {
			if p.stop("wireless") {
				return
			}
			if fromR {
				p.err = fmt.Errorf("ckeys: %s names radio %q that is not a wifi-device", s, dev)
				return
			}
			// locking down is best effort (security review #455 S3): this section's secrets go and, its radio not
			// being nameable, the interface itself goes down (r3 A m5); the other sections are still locked
			delSecrets(p, s)
			p.set(s+".disabled", "1")
			continue
		}
		if !seen[dev] {
			seen[dev] = true
			devs = append(devs, dev)
		}
		// allowlist (SL-2 §6.1): every non-sta interface is off and without secrets unless R names it — R names one
		// mesh interface (the first) and one AP (the first on a non-HaLow radio; morse.sh adds an AP to a new morse
		// section, which R never names)
		switch {
		case mode == "mesh" && meshIfaces == 0 && radioType(p, dev) == "morse":
			meshIfaces++
			meshDev[dev] = true
			if haveMesh {
				delSecretsExcept(p, s, "key")
				p.set(s+".key", d.Mesh.Key)
				p.set(s+".mesh_id", d.Mesh.ID)
				p.set(s+".encryption", "sae")
				p.del(s + ".disabled")
			} else {
				delSecrets(p, s)
				p.set(s+".disabled", "1")
			}
		case mode == "ap" && !apNamed && radioType(p, dev) != "morse":
			apNamed = true
			if haveAP {
				delSecretsExcept(p, s, "key")
				p.set(s+".ssid", d.AP.SSID)
				p.set(s+".key", d.APKey)
				p.set(s+".encryption", d.AP.Encryption)
				p.del(s + ".disabled")
			} else {
				delSecrets(p, s)
				p.set(s+".disabled", "1")
			}
		default:
			delSecrets(p, s)
			p.set(s+".disabled", "1")
		}
	}
	// wifi-station / wifi-vlan: R never uses them; their secrets go in every verdict (SL-2 §6.1)
	for _, typ := range []string{"wifi-station", "wifi-vlan"} {
		for _, s := range p.sections("wireless", typ) {
			delSecrets(p, s)
		}
	}
	if haveMesh && meshIfaces == 0 && !p.stop("wireless") {
		p.err = errors.New("ckeys: a member node without a mesh interface")
		return
	}
	for _, dev := range devs {
		base := "wireless." + dev
		if d.RadioOff || (meshDev[dev] && !haveMesh) {
			p.set(base+".disabled", "1")
		} else {
			p.del(base + ".disabled")
		}
		if !fromR {
			continue
		}
		p.set(base+".country", d.Country)
		if meshDev[dev] {
			p.set(base+".channel", d.Channel)
			if d.TxPower == "" {
				p.del(base + ".txpower")
			} else {
				p.set(base+".txpower", d.TxPower)
			}
		}
	}
}

// radioType: the wifi-device's type option ("morse", "mac80211"); "" when unset or unreadable.
func radioType(p *uciPlan, dev string) string {
	t, _ := p.get("wireless." + dev + ".type")
	return t
}

// secretOpts: every option of a wifi-iface / wifi-station / wifi-vlan that can hold a secret or a credential — the
// config_add_* names of the image's hostapd.sh / netifd-wireless.sh (probes rc-probe26) plus sae_password and the
// *_file forms. Locked or unnamed: all removed; on an interface R names, all but the one R writes (SL-2 implementation
// security review F2: a value planted by an earlier writer must not survive S11).
var secretOpts = []string{"key", "key1", "key2", "key3", "key4", "sae_password", "sae_password_file", "password",
	"wpa_psk_file", "auth_secret", "acct_secret", "dae_secret", "ppsk", "priv_key", "priv_key2", "priv_key_pwd",
	"priv_key2_pwd", "private_key", "private_key_passwd", "multi_ap_backhaul_key", "wps_pin", "identity",
	"anonymous_identity"}

// IsSecretOpt: opt is one of the options that can hold a secret or a credential (secretOpts).
func IsSecretOpt(opt string) bool {
	for _, o := range secretOpts {
		if o == opt {
			return true
		}
	}
	return false
}

func delSecrets(p *uciPlan, s string) { delSecretsExcept(p, s, "") }

// delSecretsExcept removes every secret option of s but keep.
func delSecretsExcept(p *uciPlan, s, keep string) {
	for _, o := range secretOpts {
		if o != keep {
			p.del(s + "." + o)
		}
	}
}

// continuity (S8 §5; #463 design v3 §5.4): R is the only source of the node's address. On every boot the whole address
// group of R (AddrOK) is written over whatever the overlay holds — a bootstrap overlay or one reserved already — and
// read back by ApplyUCI (addr = true); the marker is written after that when it is not 1 yet (mark = true). An address
// group that fails AddrOK is treated as absent: nothing is written (the helper's back-fill derives one; an address is
// not a door). The hostname keeps the S8 rule: put back on a bootstrap overlay only; on a reserved one a difference is
// reported (the carried commit makes R's hostname follow the running overlay).
func continuity(p *uciPlan, d Desired) (drift []string, addr, mark bool, host string) {
	c := d.Cont
	dh, ok := p.get(kMarker)
	if p.stop("openmanetd") {
		return nil, false, false, ""
	}
	reserved := ok && dh != "0"
	if c.Hostname != "" {
		if reserved {
			if v, ok := p.get(kHostname); !ok || v != c.Hostname {
				drift = append(drift, kHostname)
			}
		} else {
			p.set(kHostname, c.Hostname)
			host = c.Hostname
		}
	}
	if !AddrOK(c.Addr) {
		return drift, false, false, host
	}
	for _, kv := range addrKeys(c.Addr) {
		p.set(kv[0], kv[1])
	}
	p.setList(kIP6Class, "local")
	p.del(kLanNet)
	p.del(kLanDHCP)
	return drift, true, dh != "1", host
}

// RealUCI runs /sbin/uci with a clean environment and a deadline.
type RealUCI struct {
	Bin     string
	Env     []string
	Timeout time.Duration
	// Free reports the bytes free where uci commits (the overlay); with MinFree > 0 a batch is not run below it or
	// when Free fails (SL-2 §6.1, r6 A M2: a commit on a full overlay can leave a 0-byte config). nil = no check.
	Free    func() (uint64, error)
	MinFree uint64
}

// DryUCI reads through Inner and never runs a batch (the S11 read-back, SL-2 §6.1): a batch it is handed means the
// plan was not empty.
type DryUCI struct{ Inner UCI }

func (d DryUCI) Get(k string) (string, bool, error) { return d.Inner.Get(k) }

// ErrPlanNotEmpty: the read-back found something left to write (DryUCI was handed a batch).
var ErrPlanNotEmpty = errors.New("ckeys: read-back: plan not empty")

// Batch never runs the script (it holds secrets) and never echoes it.
func (d DryUCI) Batch(string) error { return ErrPlanNotEmpty }

// NodeUCI is the node's uci.
var NodeUCI = RealUCI{Bin: "/sbin/uci", Env: []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C"}, Timeout: 30 * time.Second,
	Free: func() (uint64, error) { return freeBytes("/etc/config") }, MinFree: 256 << 10}

// freeBytes: bytes available to an unprivileged writer on the filesystem holding dir (statfs Bavail; root's reserve
// is not counted, so the check errs on the safe side).
func freeBytes(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return st.Bavail * uint64(st.Bsize), nil
}

func (r RealUCI) run(stdin []byte, args ...string) ([]byte, []byte, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), r.Timeout)
	defer cancel()
	c := exec.CommandContext(ctx, r.Bin, args...)
	c.Env = r.Env
	c.Stdin = bytes.NewReader(stdin)
	var out, errb bytes.Buffer
	c.Stdout, c.Stderr = &out, &errb
	err := c.Run()
	if ctx.Err() != nil {
		return nil, nil, -1, ctx.Err()
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return out.Bytes(), errb.Bytes(), ee.ExitCode(), nil
	}
	if err != nil {
		return nil, nil, -1, err
	}
	return out.Bytes(), errb.Bytes(), 0, nil
}

// uciNotFound is the one message uci gives for a missing option, section or config. uci prefixes every message with
// argv[0] as invoked (cli.c:686): "/sbin/uci: Entry not found" on the node, "uci: Entry not found" from a shell (N43
// golden, recorded from the image's uci under qemu: testdata/uci-contract-golden.tsv). A config it cannot parse is
// rc 1 too, with "<argv0>: Parse error ...", so Get runs WITHOUT -q and tells them apart. The message is never put in
// an error (it could quote the file).
const uciNotFound = ": Entry not found"

// Get: uci prints the value and a newline; rc 1 with "Entry not found" is missing; any other failure is an error.
func (r RealUCI) Get(k string) (string, bool, error) {
	out, stderr, rc, err := r.run(nil, "get", k)
	switch {
	case err != nil:
		return "", false, err
	case rc == 1 && isNotFound(string(stderr)):
		return "", false, nil
	case rc != 0:
		return "", false, fmt.Errorf("uci get %s: rc %d (not %q)", k, rc, uciNotFound)
	}
	return strings.TrimSuffix(string(out), "\n"), true, nil
}

// isNotFound: exactly one line "<argv0>: Entry not found" (argv0 without spaces).
func isNotFound(stderr string) bool {
	l := strings.TrimSuffix(stderr, "\n")
	if strings.Contains(l, "\n") || !strings.HasSuffix(l, uciNotFound) {
		return false
	}
	a0 := strings.TrimSuffix(l, uciNotFound)
	return a0 != "" && !strings.ContainsAny(a0, " \t:")
}

// Batch never echoes the script (it holds secrets) in its error.
func (r RealUCI) Batch(script string) error {
	if r.Free != nil && r.MinFree > 0 {
		free, err := r.Free()
		if err != nil {
			return fmt.Errorf("uci batch: free space unknown (%v): not committing", err)
		}
		if free < r.MinFree {
			return fmt.Errorf("uci batch: %d bytes free, %d needed: not committing", free, r.MinFree)
		}
	}
	_, _, rc, err := r.run([]byte(script), "batch")
	if err != nil {
		return err
	}
	if rc != 0 {
		return fmt.Errorf("uci batch: rc %d", rc)
	}
	return nil
}
