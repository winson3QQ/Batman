package rstore

// gen-N/auth.cbor and gen-N/cfg.cbor (design §3 "auth / cfg 分界"). Written only by the helper's commit (PR 3);
// read by converge through the RUNDIR working copy. The decoder is strict (core deterministic CBOR, exact key set,
// exact types) and validates every value that converge later writes as root into /etc/shadow, authorized_keys, the
// dropbear host key files or uci: nothing in here may add a line, a field or a path.
//
//	auth.cbor  {1: 1 (schema), 2: record (bytes, prov.cbor as today), 3: root shadow field, 4: [ssh line...],
//	            5: emcon (bool), 6: mesh {1: key, 2: mesh_id} | null, 7: [{1: name, 2: data}...] host keys,
//	            8: cont {1: hostname, 2: ipaddr, 3: proto, 4: dhcpconfigured, 5: roipconfigured} | null}
//	cfg.cbor   {1: 1 (schema), 2: ap {1: ssid, 2: key, 3: encryption} | null, 3: country, 4: txpower, 5: channel}
//
// The schema number is per file; a value above 1 is ErrSchemaTooNew (the R format number in HEAD is what decides
// "too new" for the whole of R; this only keeps a newer file from being read as a broken one).

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"batman-prov/cbor"
)

// Placeholder is the public key of the golden image: never a real key (halow-keyguard rule, merged into converge).
const Placeholder = "CHANGE-ME-NOW"

const maxGenFile = 65536

var (
	ErrSchemaTooNew = errors.New("rstore: file schema too new")
	errAuth         = errors.New("rstore: auth.cbor schema")
	errCfg          = errors.New("rstore: cfg.cbor schema")
	// CopyGen's two p5-side failures (the stage-1 child maps them to f5 broken / f5 unreadable); any other CopyGen
	// error is on the RUNDIR side (a child failure, f5 internal, retried).
	ErrGenBroken     = errors.New("rstore: generation broken")
	ErrGenUnreadable = errors.New("rstore: generation unreadable")
)

type Mesh struct{ Key, ID string }

type HostKey struct {
	Name string
	Data []byte
}

type Cont struct{ Hostname, IPAddr, Proto, DHCPConfigured, ROIPConfigured string }

type Auth struct {
	Record   []byte
	Root     string
	SSHKeys  []string
	EMCON    bool
	Mesh     *Mesh
	HostKeys []HostKey
	Cont     *Cont
}

type AP struct{ SSID, Key, Encryption string }

type Cfg struct {
	AP      *AP
	Country string
	TxPower string
	Channel string
}

var (
	// the exact rule of prov-lock.sh prov_root_hash_ok (what musl can verify), plus "!" (no password)
	reRoot = regexp.MustCompile(`^(!|\$1\$[^$:\n]{0,8}\$[./0-9A-Za-z]{22}|` +
		`\$5\$(rounds=[1-9][0-9]{3,6}\$)?[^$:\n]{0,16}\$[./0-9A-Za-z]{43}|` +
		`\$6\$(rounds=[1-9][0-9]{3,6}\$)?[^$:\n]{0,16}\$[./0-9A-Za-z]{86})$`)
	reSSH      = regexp.MustCompile(`^(ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp256|ecdsa-sha2-nistp384|ecdsa-sha2-nistp521) [A-Za-z0-9+/=]+( [\x21-\x7e]+)?$`)
	reHostKey  = regexp.MustCompile(`^dropbear_(ed25519|rsa|ecdsa)_host_key$`)
	reKey      = regexp.MustCompile(`^[\x21-\x26\x28-\x7e]{8,63}$`) // printable, no space, no single quote
	reMeshID   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)
	reHostname = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	reSSID     = regexp.MustCompile(`^[\x20-\x26\x28-\x7e]{1,32}$`)
	reCountry  = regexp.MustCompile(`^[A-Z]{2}$`)
	reDigits   = regexp.MustCompile(`^[0-9]{0,4}$`)
	reChannel  = regexp.MustCompile(`^[0-9]{1,4}$`)
	encs       = map[string]bool{"psk2": true, "sae": true, "sae-mixed": true, "psk2+ccmp": true}
)

func keyOK(k string) bool { return reKey.MatchString(k) && k != Placeholder }

// ValidSSHLine: a plain public key line (type, base64, optional comment; no options such as command=).
func ValidSSHLine(l string) bool { return len(l) <= 8192 && reSSH.MatchString(l) }

func (a *Auth) valid() bool {
	if !reRoot.MatchString(a.Root) || len(a.Record) == 0 {
		return false
	}
	for _, l := range a.SSHKeys {
		if len(l) > 8192 || !reSSH.MatchString(l) {
			return false
		}
	}
	if a.Mesh != nil && (!keyOK(a.Mesh.Key) || !reMeshID.MatchString(a.Mesh.ID)) {
		return false
	}
	seen := map[string]bool{}
	for _, h := range a.HostKeys {
		if !reHostKey.MatchString(h.Name) || len(h.Data) == 0 || len(h.Data) > 8192 || seen[h.Name] {
			return false
		}
		seen[h.Name] = true
	}
	if c := a.Cont; c != nil {
		if !reHostname.MatchString(c.Hostname) || (c.Proto != "static" && c.Proto != "dhcp") ||
			!bit(c.DHCPConfigured) || !bit(c.ROIPConfigured) {
			return false
		}
		if _, err := netip.ParseAddr(c.IPAddr); err != nil || !netip.MustParseAddr(c.IPAddr).Is4() {
			return false
		}
	}
	return true
}

func bit(s string) bool { return s == "0" || s == "1" }

func (c *Cfg) valid() bool {
	if ap := c.AP; ap != nil && (!reSSID.MatchString(ap.SSID) || !keyOK(ap.Key) || !encs[ap.Encryption]) {
		return false
	}
	return reCountry.MatchString(c.Country) && reDigits.MatchString(c.TxPower) && reChannel.MatchString(c.Channel)
}

// Encode serialises a; an invalid value is refused here too (the commit must never write what converge rejects).
func (a *Auth) Encode() ([]byte, error) {
	if !a.valid() {
		return nil, errAuth
	}
	ssh := []any{}
	for _, l := range a.SSHKeys {
		ssh = append(ssh, l)
	}
	var mesh any
	if a.Mesh != nil {
		mesh = cbor.M(1, a.Mesh.Key, 2, a.Mesh.ID)
	}
	hk := []any{}
	for _, h := range a.HostKeys {
		hk = append(hk, cbor.M(1, h.Name, 2, h.Data))
	}
	var cont any
	if c := a.Cont; c != nil {
		cont = cbor.M(1, c.Hostname, 2, c.IPAddr, 3, c.Proto, 4, c.DHCPConfigured, 5, c.ROIPConfigured)
	}
	return cbor.Encode(cbor.M(1, uint64(1), 2, a.Record, 3, a.Root, 4, ssh, 5, a.EMCON, 6, mesh, 7, hk, 8, cont))
}

func (c *Cfg) Encode() ([]byte, error) {
	if !c.valid() {
		return nil, errCfg
	}
	var ap any
	if c.AP != nil {
		ap = cbor.M(1, c.AP.SSID, 2, c.AP.Key, 3, c.AP.Encryption)
	}
	return cbor.Encode(cbor.M(1, uint64(1), 2, ap, 3, c.Country, 4, c.TxPower, 5, c.Channel))
}

// top decodes b as a map of exactly n keys 1..n with schema 1 in key 1.
func top(b []byte, n int, bad error) (func(int) any, error) {
	if len(b) > maxGenFile {
		return nil, bad
	}
	x, err := cbor.Decode(b)
	if err != nil {
		return nil, bad
	}
	m, ok := x.(cbor.Map)
	if !ok || len(m) != n {
		return nil, bad
	}
	for i := 1; i <= n; i++ {
		if _, ok := m.Get(i); !ok {
			return nil, bad
		}
	}
	get := func(k int) any { v, _ := m.Get(k); return v }
	if v, ok := get(1).(uint64); !ok || v != 1 {
		if ok && v > 1 {
			return nil, ErrSchemaTooNew
		}
		return nil, bad
	}
	return get, nil
}

// sub decodes an exact sub-map of string values 1..n.
func sub(x any, n int) ([]string, bool) {
	m, ok := x.(cbor.Map)
	if !ok || len(m) != n {
		return nil, false
	}
	out := make([]string, n)
	for i := 1; i <= n; i++ {
		v, _ := m.Get(i)
		if out[i-1], ok = v.(string); !ok {
			return nil, false
		}
	}
	return out, true
}

func DecodeAuth(b []byte) (*Auth, error) {
	get, err := top(b, 8, errAuth)
	if err != nil {
		return nil, err
	}
	a := &Auth{}
	var ok bool
	if a.Record, ok = get(2).([]byte); !ok {
		return nil, errAuth
	}
	if a.Root, ok = get(3).(string); !ok {
		return nil, errAuth
	}
	ssh, ok := get(4).([]any)
	if !ok {
		return nil, errAuth
	}
	for _, s := range ssh {
		l, ok := s.(string)
		if !ok {
			return nil, errAuth
		}
		a.SSHKeys = append(a.SSHKeys, l)
	}
	if a.EMCON, ok = get(5).(bool); !ok {
		return nil, errAuth
	}
	if x := get(6); x != nil {
		s, ok := sub(x, 2)
		if !ok {
			return nil, errAuth
		}
		a.Mesh = &Mesh{Key: s[0], ID: s[1]}
	}
	hk, ok := get(7).([]any)
	if !ok {
		return nil, errAuth
	}
	for _, h := range hk {
		m, ok := h.(cbor.Map)
		if !ok || len(m) != 2 {
			return nil, errAuth
		}
		n, _ := m.Get(1)
		d, _ := m.Get(2)
		name, ok1 := n.(string)
		data, ok2 := d.([]byte)
		if !ok1 || !ok2 {
			return nil, errAuth
		}
		a.HostKeys = append(a.HostKeys, HostKey{Name: name, Data: data})
	}
	if x := get(8); x != nil {
		s, ok := sub(x, 5)
		if !ok {
			return nil, errAuth
		}
		a.Cont = &Cont{Hostname: s[0], IPAddr: s[1], Proto: s[2], DHCPConfigured: s[3], ROIPConfigured: s[4]}
	}
	if !a.valid() {
		return nil, errAuth
	}
	return a, nil
}

func DecodeCfg(b []byte) (*Cfg, error) {
	get, err := top(b, 5, errCfg)
	if err != nil {
		return nil, err
	}
	c := &Cfg{}
	if x := get(2); x != nil {
		s, ok := sub(x, 3)
		if !ok {
			return nil, errCfg
		}
		c.AP = &AP{SSID: s[0], Key: s[1], Encryption: s[2]}
	}
	var ok1, ok2, ok3 bool
	c.Country, ok1 = get(3).(string)
	c.TxPower, ok2 = get(4).(string)
	c.Channel, ok3 = get(5).(string)
	if !ok1 || !ok2 || !ok3 || !c.valid() {
		return nil, errCfg
	}
	return c, nil
}

// CopyGen copies gen-<g>'s auth.cbor and cfg.cbor into dst (the RUNDIR working copy, a private directory) after
// checking each against the generation's MANIFEST, and decodes them; then writes dst/gen. All or nothing: on any
// error the files it wrote are removed. Called by the stage-1 child right after a `valid` verdict on the same mount.
func CopyGen(root string, g uint64, sha string, dst string) (err error) {
	d := filepath.Join(root, "v2", fmt.Sprintf("gen-%d", g))
	man, err := readFile(filepath.Join(d, "MANIFEST"))
	if err != nil {
		return fmt.Errorf("%w: MANIFEST: %v", ErrGenUnreadable, err)
	}
	if sha256Hex(man) != sha {
		// read again: not the MANIFEST stage 1 checked against HEAD (security re-review r3 B MINOR-6)
		return fmt.Errorf("%w: MANIFEST does not match HEAD", ErrGenBroken)
	}
	want := map[string]string{}
	for _, l := range strings.Split(strings.TrimSuffix(string(man), "\n"), "\n")[1:] {
		f := strings.Fields(l)
		if len(f) == 2 {
			want[f[1]] = f[0]
		}
	}
	var written []string
	defer func() {
		if err != nil {
			for _, p := range written {
				os.Remove(p)
			}
		}
	}()
	bodies := map[string][]byte{}
	for _, name := range []string{"auth.cbor", "cfg.cbor"} {
		b, err := readFile(filepath.Join(d, name))
		if err != nil {
			return fmt.Errorf("%w: %s: %v", ErrGenUnreadable, name, err)
		}
		if want[name] == "" || sha256Hex(b) != want[name] {
			return fmt.Errorf("%w: %s does not match the MANIFEST", ErrGenBroken, name)
		}
		bodies[name] = b
	}
	if _, err := DecodeAuth(bodies["auth.cbor"]); err != nil {
		return fmt.Errorf("%w: %v", ErrGenBroken, err)
	}
	if _, err := DecodeCfg(bodies["cfg.cbor"]); err != nil {
		return fmt.Errorf("%w: %v", ErrGenBroken, err)
	}
	for _, name := range []string{"auth.cbor", "cfg.cbor"} {
		p := filepath.Join(dst, name)
		if err := writeNew(p, bodies[name]); err != nil {
			return err // not ours (O_EXCL failed or never created): not removed
		}
		written = append(written, p)
	}
	return writeNew(filepath.Join(dst, "gen"), []byte(strconv.FormatUint(g, 10)+"\n"))
}

// writeNew creates p (it must not exist: O_EXCL, no symlink follow) 0600 and fsyncs it.
func writeNew(p string, b []byte) error {
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(p) // created by us above (O_EXCL)
	}
	return err
}

// LoadWork reads the working copy; a missing or undecodable file is an error (converge then locks down).
func LoadWork(dir string) (*Auth, *Cfg, error) {
	ab, err := os.ReadFile(filepath.Join(dir, "auth.cbor"))
	if err != nil {
		return nil, nil, err
	}
	cb, err := os.ReadFile(filepath.Join(dir, "cfg.cbor"))
	if err != nil {
		return nil, nil, err
	}
	if _, err := os.ReadFile(filepath.Join(dir, "gen")); err != nil {
		return nil, nil, err
	}
	a, err := DecodeAuth(ab)
	if err != nil {
		return nil, nil, err
	}
	c, err := DecodeCfg(cb)
	if err != nil {
		return nil, nil, err
	}
	return a, c, nil
}
