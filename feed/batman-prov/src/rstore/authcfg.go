package rstore

// gen-N/auth.cbor and gen-N/cfg.cbor (design §3 "auth / cfg 分界"; SL-3 §2 data placement; file schema 3 since S8,
// docs/design/255-s8-carried.md §2). Written
// only by the helper's commit; read by converge through the RUNDIR working copy. The decoder is strict (core
// deterministic CBOR, exact key set, exact types) and validates every value that converge later writes as root into
// /etc/shadow, authorized_keys, the dropbear host key files or uci: nothing in here may add a line, a field or a path.
//
//	auth.cbor  {1: 3 (schema), 2: record (bytes, prov.cbor as today), 3: root shadow field, 4: [ssh line...],
//	            5: emcon (bool), 6: mesh {1: key, 2: mesh_id, 3: channel} | null (derived from the record by the
//	            helper; member only), 7: [{1: name, 2: data}...] host keys,
//	            8: cont {1: hostname | null, 2: addr {1: ipaddr, 2: dhcp_start} | null} | null (S8: the two groups
//	            are carried independently; never both null inside a cont),
//	            9: AP password | "" (none), 10: pending | null, 11: last_op | null, 12: last_maint | null}
//	pending    {1: net_config, 2: net_secrets (sealed, as received), 3: version, 4: net_id, 5: obj_hash, 6: signer_hash}
//	last_op    {1: op, 2: kind, 3: result, 4: gen, 5: signer_hash | h'', 6: commit_boot_id | ""}
//	last_maint {1: event, 2: how, 3: signer_hash | h''}
//	cfg.cbor   {1: 3 (schema), 2: ap {1: ssid, 2: encryption} | null, 3: country, 4: txpower, 5: channel}
//
// cfg's country / channel are what the node uses while it is NOT a member (always present; joining and leaving do
// not write cfg); a member's channel is auth.mesh's (from its record), its country stays cfg's (the country changes
// only while not in a network, settingsset.go). The schema number is per file: 1 (bench images before SL-3) is
// broken here; 2 (SL-3 S1-S7) is read — no image ever wrote a cont under it, so a non-null cont in a schema-2 file
// is broken; 3 is what this image writes; above 3 is ErrSchemaTooNew.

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

// Schema is the file schema of auth.cbor and cfg.cbor this image writes; it reads MinSchema..Schema.
const (
	Schema    = 3
	MinSchema = 2
)

const maxGenFile = 65536

var (
	ErrSchemaTooNew = errors.New("rstore: file schema too new")
	errAuth         = errors.New("rstore: auth.cbor schema")
	errCfg          = errors.New("rstore: cfg.cbor schema")
	errPair         = errors.New("rstore: auth and cfg do not fit together")
	// CopyGen's two p5-side failures (the stage-1 child maps them to f5 broken / f5 unreadable); any other CopyGen
	// error is on the RUNDIR side (a child failure, f5 internal, retried).
	ErrGenBroken     = errors.New("rstore: generation broken")
	ErrGenUnreadable = errors.New("rstore: generation unreadable")
)

type Mesh struct{ Key, ID, Channel string }

type HostKey struct {
	Name string
	Data []byte
}

// Addr is the carried address group: the ahwlan address and the start of the DHCP range openmanetd reserved.
type Addr struct {
	IPAddr    string
	DHCPStart uint64
}

// Cont is the carried settings (S8): Hostname "" and Addr nil are "this group is not carried"; a Cont with
// neither is not valid (the whole Cont is nil then).
type Cont struct {
	Hostname string
	Addr     *Addr
}

// Equal: the same carried settings (nil = nothing carried).
func (c *Cont) Equal(o *Cont) bool {
	if c == nil || o == nil {
		return c == o
	}
	if c.Hostname != o.Hostname || (c.Addr == nil) != (o.Addr == nil) {
		return false
	}
	return c.Addr == nil || *c.Addr == *o.Addr
}

// Clone: a copy that shares nothing with c.
func (c *Cont) Clone() *Cont {
	if c == nil {
		return nil
	}
	n := &Cont{Hostname: c.Hostname}
	if c.Addr != nil {
		a := *c.Addr
		n.Addr = &a
	}
	return n
}

// Pending is the first half of a mesh key change (SL-3 §6): stored, not applied.
type Pending struct {
	NetCfg, SecRaw      []byte
	Version             uint64
	NetID               []byte
	ObjHash, SignerHash []byte
	// Mesh: the pending version's mesh key / id / channel, opened from its net_secrets when it was stored (the
	// switch makes it auth.mesh; the secrets' signers are not kept)
	Mesh *Mesh
}

// LastOp is the one change that waits for (or got) its report after the reboot (SL-3 §5).
type LastOp struct {
	Op           []byte
	Kind, Result string
	Gen          uint64
	SignerHash   []byte
	CommitBootID string
}

// LastMaint is the maintenance-mode audit (SL-3 §10), apart from last_op.
type LastMaint struct {
	Event, How string
	SignerHash []byte
}

type Auth struct {
	Record    []byte
	Root      string
	SSHKeys   []string
	EMCON     bool
	Mesh      *Mesh
	HostKeys  []HostKey
	Cont      *Cont
	APKey     string
	Pending   *Pending
	LastOp    *LastOp
	LastMaint *LastMaint
}

type AP struct{ SSID, Encryption string }

type Cfg struct {
	AP      *AP
	Country string
	TxPower string
	Channel string
}

// Kinds and Results of last_op (SL-3 §2).
var (
	Kinds   = []string{"claim", "join", "leave", "silence-enter", "silence-exit", "switch", "settings", "owner", "ssh", "root"}
	Results = []string{"pending", "ok", "ok(silent)", "isolated", "superseded", "storage-ro"} // + failed(<reason>)
	// maintenance audit
	maintEvents = map[string]bool{"enter": true, "exit": true}
	maintHows   = map[string]bool{"ble": true, "ap": true, "request": true, "owner-removed": true, "timeout": true,
		"ota-reboot": true}
)

var (
	// the exact rule of prov-lock.sh prov_root_hash_ok (what musl can verify), plus "!" (no password)
	reRoot = regexp.MustCompile(`^(!|\$1\$[^$:\n]{0,8}\$[./0-9A-Za-z]{22}|` +
		`\$5\$(rounds=[1-9][0-9]{3,6}\$)?[^$:\n]{0,16}\$[./0-9A-Za-z]{43}|` +
		`\$6\$(rounds=[1-9][0-9]{3,6}\$)?[^$:\n]{0,16}\$[./0-9A-Za-z]{86})$`)
	reSSH     = regexp.MustCompile(`^(ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp256|ecdsa-sha2-nistp384|ecdsa-sha2-nistp521) [A-Za-z0-9+/=]+( [\x21-\x7e]+)?$`)
	reHostKey = regexp.MustCompile(`^dropbear_(ed25519|rsa|ecdsa)_host_key$`)
	reKey     = regexp.MustCompile(`^[\x21-\x26\x28-\x7e]{8,63}$`) // printable, no space, no single quote
	reMeshID  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)
	// what openmanetd's own rename accepts (its frontend: ^[a-zA-Z0-9_-]+$), bounded to a DNS label's length
	reHostname = regexp.MustCompile(`^[A-Za-z0-9_-]{1,63}$`)
	reSSID     = regexp.MustCompile(`^[\x20-\x26\x28-\x7e]{1,32}$`)
	reCountry  = regexp.MustCompile(`^[A-Z]{2}$`)
	// txpower normalised (SL-3 §2): no leading zero, so two equal settings are equal bytes; "" = the driver default
	reTxPower = regexp.MustCompile(`^(|0|[1-9][0-9]{0,3})$`)
	reChannel = regexp.MustCompile(`^[0-9]{1,4}$`)
	reReason  = regexp.MustCompile(`^failed\([a-z0-9-]{1,32}\)$`)
	reBootID  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	encs      = map[string]bool{"psk2": true, "sae": true, "sae-mixed": true, "psk2+ccmp": true}
)

func keyOK(k string) bool { return reKey.MatchString(k) && k != Placeholder }

// ValidSSHLine: a plain public key line (type, base64, optional comment; no options such as command=).
func ValidSSHLine(l string) bool { return len(l) <= 8192 && reSSH.MatchString(l) }

func in(s string, set []string) bool {
	for _, x := range set {
		if s == x {
			return true
		}
	}
	return false
}

// ValidResult: one of Results, or failed(<reason>).
func ValidResult(r string) bool { return in(r, Results) || reReason.MatchString(r) }

func hashOK(b []byte, optional bool) bool { return len(b) == 32 || optional && len(b) == 0 }

func (p *Pending) valid() bool {
	return len(p.NetCfg) > 0 && len(p.NetCfg) <= 16384 && len(p.SecRaw) > 0 && len(p.SecRaw) <= 16384 &&
		p.Version > 0 && len(p.NetID) > 0 && len(p.NetID) <= 64 && hashOK(p.ObjHash, false) && hashOK(p.SignerHash, false) &&
		p.Mesh != nil && keyOK(p.Mesh.Key) && reMeshID.MatchString(p.Mesh.ID) && reChannel.MatchString(p.Mesh.Channel)
}

func (o *LastOp) valid() bool {
	return len(o.Op) > 0 && len(o.Op) <= 64 && in(o.Kind, Kinds) && ValidResult(o.Result) &&
		hashOK(o.SignerHash, true) && (o.CommitBootID == "" || reBootID.MatchString(o.CommitBootID))
}

func (m *LastMaint) valid() bool {
	return maintEvents[m.Event] && maintHows[m.How] && hashOK(m.SignerHash, true)
}

func (a *Auth) valid() bool {
	if !reRoot.MatchString(a.Root) || len(a.Record) == 0 {
		return false
	}
	for _, l := range a.SSHKeys {
		if len(l) > 8192 || !reSSH.MatchString(l) {
			return false
		}
	}
	if m := a.Mesh; m != nil && (!keyOK(m.Key) || !reMeshID.MatchString(m.ID) || !reChannel.MatchString(m.Channel)) {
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
		if c.Hostname == "" && c.Addr == nil {
			return false
		}
		if c.Hostname != "" && !reHostname.MatchString(c.Hostname) {
			return false
		}
		if ad := c.Addr; ad != nil {
			ip, err := netip.ParseAddr(ad.IPAddr)
			if err != nil || !ip.Is4() || ip.String() != ad.IPAddr || ad.DHCPStart < 1 || ad.DHCPStart > 65535 {
				return false
			}
		}
	}
	if a.APKey != "" && !keyOK(a.APKey) {
		return false
	}
	return (a.Pending == nil || a.Pending.valid()) && (a.LastOp == nil || a.LastOp.valid()) &&
		(a.LastMaint == nil || a.LastMaint.valid())
}

func bit(s string) bool { return s == "0" || s == "1" }

func (c *Cfg) valid() bool {
	if ap := c.AP; ap != nil && (!reSSID.MatchString(ap.SSID) || !encs[ap.Encryption]) {
		return false
	}
	return reCountry.MatchString(c.Country) && reTxPower.MatchString(c.TxPower) && reChannel.MatchString(c.Channel)
}

// Pair checks the rules that span both files: an AP in cfg has its password in auth, and a password has an AP.
// Commit refuses a pair that fails it; the stage-1 copy (LoadWork) does too.
func Pair(a *Auth, c *Cfg) error {
	if (c.AP != nil) != (a.APKey != "") {
		return errPair
	}
	return nil
}

func hb(b []byte) []byte {
	if b == nil {
		return []byte{}
	}
	return b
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
	if m := a.Mesh; m != nil {
		mesh = cbor.M(1, m.Key, 2, m.ID, 3, m.Channel)
	}
	hk := []any{}
	for _, h := range a.HostKeys {
		hk = append(hk, cbor.M(1, h.Name, 2, h.Data))
	}
	var cont any
	if c := a.Cont; c != nil {
		var hn, ad any
		if c.Hostname != "" {
			hn = c.Hostname
		}
		if c.Addr != nil {
			ad = cbor.M(1, c.Addr.IPAddr, 2, c.Addr.DHCPStart)
		}
		cont = cbor.M(1, hn, 2, ad)
	}
	var pend, lop, lm any
	if p := a.Pending; p != nil {
		var m any
		if p.Mesh != nil {
			m = cbor.M(1, p.Mesh.Key, 2, p.Mesh.ID, 3, p.Mesh.Channel)
		}
		pend = cbor.M(1, p.NetCfg, 2, p.SecRaw, 3, p.Version, 4, p.NetID, 5, p.ObjHash, 6, p.SignerHash, 7, m)
	}
	if o := a.LastOp; o != nil {
		lop = cbor.M(1, o.Op, 2, o.Kind, 3, o.Result, 4, o.Gen, 5, hb(o.SignerHash), 6, o.CommitBootID)
	}
	if m := a.LastMaint; m != nil {
		lm = cbor.M(1, m.Event, 2, m.How, 3, hb(m.SignerHash))
	}
	enc, err := cbor.Encode(cbor.M(1, uint64(Schema), 2, a.Record, 3, a.Root, 4, ssh, 5, a.EMCON, 6, mesh, 7, hk, 8, cont,
		9, a.APKey, 10, pend, 11, lop, 12, lm))
	return sized(enc, err, errAuth)
}

func (c *Cfg) Encode() ([]byte, error) {
	if !c.valid() {
		return nil, errCfg
	}
	var ap any
	if c.AP != nil {
		ap = cbor.M(1, c.AP.SSID, 2, c.AP.Encryption)
	}
	enc, err := cbor.Encode(cbor.M(1, uint64(Schema), 2, ap, 3, c.Country, 4, c.TxPower, 5, c.Channel))
	return sized(enc, err, errCfg)
}

// sized: a file the decoder would refuse for its size (maxGenFile) is refused when it is made — a commit must never
// write a generation the next boot reads as broken (S8 code review: the carried commit is not owner-signed and
// could be the write that crosses the limit).
func sized(b []byte, err error, bad error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	if len(b) > maxGenFile {
		return nil, bad
	}
	return b, nil
}

// top decodes b as a map of exactly n keys 1..n with a schema this image reads in key 1.
func top(b []byte, n int, bad error) (func(int) any, error) {
	if len(b) > maxGenFile {
		return nil, bad
	}
	x, err := cbor.Decode(b)
	if err != nil {
		return nil, bad
	}
	m, ok := x.(cbor.Map)
	if !ok {
		return nil, bad
	}
	// the schema first: a newer file may have another key set, and must not read as a broken one
	if v, _ := m.Get(1); v != nil {
		if s, ok := v.(uint64); ok && s > Schema {
			return nil, ErrSchemaTooNew
		}
	}
	if len(m) != n {
		return nil, bad
	}
	for i := 1; i <= n; i++ {
		if _, ok := m.Get(i); !ok {
			return nil, bad
		}
	}
	get := func(k int) any { v, _ := m.Get(k); return v }
	if v, ok := get(1).(uint64); !ok || v < MinSchema || v > Schema {
		return nil, bad
	}
	return get, nil
}

// subMap decodes an exact sub-map with keys 1..n (any value types).
func subMap(x any, n int) (func(int) any, bool) {
	m, ok := x.(cbor.Map)
	if !ok || len(m) != n {
		return nil, false
	}
	for i := 1; i <= n; i++ {
		if _, ok := m.Get(i); !ok {
			return nil, false
		}
	}
	return func(k int) any { v, _ := m.Get(k); return v }, true
}

// sub decodes an exact sub-map of string values 1..n.
func sub(x any, n int) ([]string, bool) {
	get, ok := subMap(x, n)
	if !ok {
		return nil, false
	}
	out := make([]string, n)
	for i := 1; i <= n; i++ {
		if out[i-1], ok = get(i).(string); !ok {
			return nil, false
		}
	}
	return out, true
}

func decodePending(x any) (*Pending, bool) {
	get, ok := subMap(x, 7)
	if !ok {
		return nil, false
	}
	p := &Pending{}
	m, okm := sub(get(7), 3)
	if !okm {
		return nil, false
	}
	p.Mesh = &Mesh{Key: m[0], ID: m[1], Channel: m[2]}
	var ok1, ok2, ok3, ok4, ok5, ok6 bool
	p.NetCfg, ok1 = get(1).([]byte)
	p.SecRaw, ok2 = get(2).([]byte)
	p.Version, ok3 = get(3).(uint64)
	p.NetID, ok4 = get(4).([]byte)
	p.ObjHash, ok5 = get(5).([]byte)
	p.SignerHash, ok6 = get(6).([]byte)
	return p, ok1 && ok2 && ok3 && ok4 && ok5 && ok6
}

func decodeLastOp(x any) (*LastOp, bool) {
	get, ok := subMap(x, 6)
	if !ok {
		return nil, false
	}
	o := &LastOp{}
	var ok1, ok2, ok3, ok4, ok5, ok6 bool
	o.Op, ok1 = get(1).([]byte)
	o.Kind, ok2 = get(2).(string)
	o.Result, ok3 = get(3).(string)
	o.Gen, ok4 = get(4).(uint64)
	o.SignerHash, ok5 = get(5).([]byte)
	o.CommitBootID, ok6 = get(6).(string)
	if len(o.SignerHash) == 0 {
		o.SignerHash = nil
	}
	return o, ok1 && ok2 && ok3 && ok4 && ok5 && ok6
}

func decodeLastMaint(x any) (*LastMaint, bool) {
	get, ok := subMap(x, 3)
	if !ok {
		return nil, false
	}
	m := &LastMaint{}
	var ok1, ok2, ok3 bool
	m.Event, ok1 = get(1).(string)
	m.How, ok2 = get(2).(string)
	m.SignerHash, ok3 = get(3).([]byte)
	if len(m.SignerHash) == 0 {
		m.SignerHash = nil
	}
	return m, ok1 && ok2 && ok3
}

func DecodeAuth(b []byte) (*Auth, error) {
	get, err := top(b, 12, errAuth)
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
		s, ok := sub(x, 3)
		if !ok {
			return nil, errAuth
		}
		a.Mesh = &Mesh{Key: s[0], ID: s[1], Channel: s[2]}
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
		// a schema-2 file never carried a cont (nothing wrote one): its old 5-key shape is broken, not converted
		if sch, _ := get(1).(uint64); sch < 3 {
			return nil, errAuth
		}
		cg, ok := subMap(x, 2)
		if !ok {
			return nil, errAuth
		}
		c := &Cont{}
		if h := cg(1); h != nil {
			if c.Hostname, ok = h.(string); !ok || c.Hostname == "" {
				return nil, errAuth
			}
		}
		if ad := cg(2); ad != nil {
			ag, ok := subMap(ad, 2)
			if !ok {
				return nil, errAuth
			}
			ip, ok1 := ag(1).(string)
			st, ok2 := ag(2).(uint64)
			if !ok1 || !ok2 {
				return nil, errAuth
			}
			c.Addr = &Addr{IPAddr: ip, DHCPStart: st}
		}
		a.Cont = c
	}
	if a.APKey, ok = get(9).(string); !ok {
		return nil, errAuth
	}
	if x := get(10); x != nil {
		if a.Pending, ok = decodePending(x); !ok {
			return nil, errAuth
		}
	}
	if x := get(11); x != nil {
		if a.LastOp, ok = decodeLastOp(x); !ok {
			return nil, errAuth
		}
	}
	if x := get(12); x != nil {
		if a.LastMaint, ok = decodeLastMaint(x); !ok {
			return nil, errAuth
		}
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
		s, ok := sub(x, 2)
		if !ok {
			return nil, errCfg
		}
		c.AP = &AP{SSID: s[0], Encryption: s[1]}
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
	bodies, _, _, err := readGen(root, g, sha)
	if err != nil {
		return err
	}
	var written []string
	defer func() {
		if err != nil {
			for _, p := range written {
				os.Remove(p)
			}
		}
	}()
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
	if err := Pair(a, c); err != nil {
		return nil, nil, err
	}
	return a, c, nil
}

// readGen reads gen-<g>'s two files, each checked against the MANIFEST and the MANIFEST against HEAD's sha, and
// decodes them (ErrGenUnreadable / ErrGenBroken as CopyGen documents).
func readGen(root string, g uint64, sha string) (map[string][]byte, *Auth, *Cfg, error) {
	d := filepath.Join(root, "v2", fmt.Sprintf("gen-%d", g))
	man, err := readFile(filepath.Join(d, "MANIFEST"))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: MANIFEST: %v", ErrGenUnreadable, err)
	}
	if sha256Hex(man) != sha {
		// read again: not the MANIFEST stage 1 checked against HEAD (security re-review r3 B MINOR-6)
		return nil, nil, nil, fmt.Errorf("%w: MANIFEST does not match HEAD", ErrGenBroken)
	}
	want := map[string]string{}
	for _, l := range strings.Split(strings.TrimSuffix(string(man), "\n"), "\n")[1:] {
		f := strings.Fields(l)
		if len(f) == 2 {
			want[f[1]] = f[0]
		}
	}
	bodies := map[string][]byte{}
	for _, name := range []string{"auth.cbor", "cfg.cbor"} {
		b, err := readFile(filepath.Join(d, name))
		if err != nil {
			return nil, nil, nil, fmt.Errorf("%w: %s: %v", ErrGenUnreadable, name, err)
		}
		if want[name] == "" || sha256Hex(b) != want[name] {
			return nil, nil, nil, fmt.Errorf("%w: %s does not match the MANIFEST", ErrGenBroken, name)
		}
		bodies[name] = b
	}
	// %w twice: a file schema above ours stays visible as ErrSchemaTooNew (stage 1 answers f5 too-new, S8)
	a, err := DecodeAuth(bodies["auth.cbor"])
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: %w", ErrGenBroken, err)
	}
	c, err := DecodeCfg(bodies["cfg.cbor"])
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: %w", ErrGenBroken, err)
	}
	if err := Pair(a, c); err != nil {
		return nil, nil, nil, fmt.Errorf("%w: %v", ErrGenBroken, err)
	}
	return bodies, a, c, nil
}
