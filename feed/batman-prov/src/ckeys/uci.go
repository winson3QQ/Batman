package ckeys

// The uci carried keys (design §6.3): dropbear's doors, system.ttylogin, the wireless secrets and radio states, and
// the continuity values. Read key by key (`uci -q get`; never `uci show`, which prints every secret), written only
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
	"strings"
	"time"

	"batman-prov/rstore"
)

// UCI is the part of uci converge uses.
type UCI interface {
	Get(key string) (value string, ok bool, err error) // uci -q get: rc 1 = missing
	Batch(script string) error                         // uci batch, script on stdin
}

// UCIResult: the keys changed, and the continuity keys where the overlay holds a non-bootstrap value that differs
// from R (kept; the helper commits them to R, design §6.3 "延續類的規則").
type UCIResult struct {
	Changed   []string
	ContDrift []string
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
			break
		}
		out = append(out, s)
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
	if d.Wireless != Keep {
		wireless(p, d)
	} else {
		keepGuard(p) // F7: the v1.6 wireless stays, but never with the public placeholder key (security review #455 S1)
	}
	var drift []string
	if d.Cont != nil {
		drift = continuity(p, d)
	}
	if p.err != nil {
		return UCIResult{}, p.err
	}
	if len(p.bad) > 0 && d.Wireless == FromR {
		return UCIResult{}, p.badErr() // valid: all or nothing (the caller locks down)
	}
	res := UCIResult{Changed: p.changed, ContDrift: drift}
	if len(p.lines) == 0 {
		return res, p.badErr()
	}
	cfgs := make([]string, 0, len(p.cfgs))
	for c := range p.cfgs {
		cfgs = append(cfgs, c)
	}
	sort.Strings(cfgs)
	script := strings.Join(p.lines, "\n") + "\n"
	for _, c := range cfgs {
		script += "commit " + c + "\n"
	}
	return res, errors.Join(u.Batch(script), p.badErr())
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
	for _, s := range p.sections("wireless", "wifi-iface") {
		mode, _ := p.get(s + ".mode")
		dev, _ := p.get(s + ".device")
		if p.stop("wireless") {
			return
		}
		if mode != "mesh" && mode != "ap" {
			continue // client / monitor interfaces: not carried keys
		}
		if typ, _ := p.get("wireless." + dev); !reDev.MatchString(dev) || typ != "wifi-device" {
			if p.stop("wireless") {
				return
			}
			if fromR {
				p.err = fmt.Errorf("ckeys: %s names radio %q that is not a wifi-device", s, dev)
				return
			}
			// locking down is best effort (security review #455 S3): this section's secret goes, its radio cannot
			// be named; the other sections are still locked
			p.del(s + ".key")
			if mode == "ap" {
				p.set(s+".disabled", "1")
			}
			continue
		}
		if !seen[dev] {
			seen[dev] = true
			devs = append(devs, dev)
		}
		switch mode {
		case "mesh":
			meshIfaces++
			meshDev[dev] = true
			if haveMesh {
				p.set(s+".key", d.Mesh.Key)
				p.set(s+".mesh_id", d.Mesh.ID)
			} else {
				p.del(s + ".key")
			}
		case "ap":
			if haveAP {
				p.set(s+".ssid", d.AP.SSID)
				p.set(s+".key", d.AP.Key)
				p.set(s+".encryption", d.AP.Encryption)
				p.del(s + ".disabled")
			} else {
				p.del(s + ".key")
				p.set(s+".disabled", "1")
			}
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

// keepGuard is the halow-keyguard rule (merged into converge, design §6.3) for a wireless converge otherwise leaves
// as it is (F7): a mesh interface whose key is the public placeholder puts its radio down, an AP interface with the
// placeholder is disabled. Keys are only compared, never changed or logged. A radio name that does not resolve is
// skipped (best effort: the rule must not stop on one bad section).
func keepGuard(p *uciPlan) {
	for _, s := range p.sections("wireless", "wifi-iface") {
		mode, _ := p.get(s + ".mode")
		key, _ := p.get(s + ".key")
		if p.stop("wireless") || key != rstore.Placeholder {
			continue
		}
		switch mode {
		case "mesh":
			dev, _ := p.get(s + ".device")
			if typ, _ := p.get("wireless." + dev); reDev.MatchString(dev) && typ == "wifi-device" {
				p.set("wireless."+dev+".disabled", "1")
			}
		case "ap":
			p.set(s+".disabled", "1")
		}
	}
}

// continuity: the overlay holds 99-halow-identity's bootstrap values (dhcpconfigured 0 or missing) → R's values;
// otherwise openmanetd reserved them → keep, and report the keys that differ from R.
func continuity(p *uciPlan, d Desired) []string {
	c := d.Cont
	pairs := [][2]string{
		{"system.@system[0].hostname", c.Hostname},
		{"network.ahwlan.ipaddr", c.IPAddr},
		{"network.ahwlan.proto", c.Proto},
		{"openmanetd.config.roipconfigured", c.ROIPConfigured},
		{"openmanetd.config.dhcpconfigured", c.DHCPConfigured}, // last: it is the bootstrap marker
	}
	dh, ok := p.get("openmanetd.config.dhcpconfigured")
	if p.stop("openmanetd") {
		return nil
	}
	if !ok || dh == "0" {
		for _, kv := range pairs {
			p.set(kv[0], kv[1])
		}
		return nil
	}
	var drift []string
	for _, kv := range pairs {
		if v, ok := p.get(kv[0]); !ok || v != kv[1] {
			drift = append(drift, kv[0])
		}
	}
	return drift
}

// RealUCI runs /sbin/uci with a clean environment and a deadline.
type RealUCI struct {
	Bin     string
	Env     []string
	Timeout time.Duration
}

// NodeUCI is the node's uci.
var NodeUCI = RealUCI{Bin: "/sbin/uci", Env: []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C"}, Timeout: 30 * time.Second}

func (r RealUCI) run(stdin []byte, args ...string) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), r.Timeout)
	defer cancel()
	c := exec.CommandContext(ctx, r.Bin, args...)
	c.Env = r.Env
	c.Stdin = bytes.NewReader(stdin)
	var out, errb bytes.Buffer
	c.Stdout, c.Stderr = &out, &errb
	err := c.Run()
	if ctx.Err() != nil {
		return nil, -1, ctx.Err()
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return out.Bytes(), ee.ExitCode(), nil
	}
	if err != nil {
		return nil, -1, err
	}
	return out.Bytes(), 0, nil
}

// Get: uci prints the value and a newline; rc 1 is "not found".
func (r RealUCI) Get(k string) (string, bool, error) {
	out, rc, err := r.run(nil, "-q", "get", k)
	switch {
	case err != nil:
		return "", false, err
	case rc == 1:
		return "", false, nil
	case rc != 0:
		return "", false, fmt.Errorf("uci get %s: rc %d", k, rc)
	}
	return strings.TrimSuffix(string(out), "\n"), true, nil
}

// Batch never echoes the script (it holds secrets) in its error.
func (r RealUCI) Batch(script string) error {
	_, rc, err := r.run([]byte(script), "batch")
	if err != nil {
		return err
	}
	if rc != 0 {
		return fmt.Errorf("uci batch: rc %d", rc)
	}
	return nil
}
