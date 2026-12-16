// provclient — the #254 PR-H2 test client of batman-provhelper's socket (docs/design/254-p1-impl.md §2.2, §4.2).
// An INDEPENDENT implementation (own minimal CBOR, own protocol computations; nothing shared with the helper), so
// a wrong helper and a wrong client cannot agree by construction. It plays the part of a (possibly compromised)
// provd: it can only talk to the socket as uid provd.
//
//	provclient node <op> [args]   on the node, started as ROOT: reads its secrets first (fd 3, fd 4), never stdin;
//	                              then drops to uid/gid 471 with no supplementary groups and
//	                              dumpable=0; only then connects to /tmp/run/batman-prov/helper.sock.
//	                              Signatures the owner must make are requested on stdout ("SIGN <purpose> <hex>")
//	                              and read back from stdin ("SIG <hex>"), so the owner key never reaches the node.
//	                              The claim response is asked the same way ("MAC <ClientChal hex>" -> "MACR <hex>",
//	                              #255 H0): the claim secret is not read on the node — a chip node has no such file.
//	provclient sign <keyfile> [<macfile>]
//	                              on the WSL host: answers SIGN lines with an ES256 (low-s) signature and, when a
//	                              macfile is given ("secret=<64 hex>" and "sn=<18 hex>" lines: the claim secret and
//	                              the serial the response is made over — the node's sn on a file node, the chip's
//	                              serial on a chip node), MAC lines with the CheckMac-shaped response.
//	provclient keygen <keyfile>   a fresh P-256 owner key (0600) — one per run; prints the public key hex.
//	                              node ops: info, prove (#255: sign.session checked against info.cert), claim, claim-attacker, claim-attacker-chal, replay, ssh-keys, root-reset, rename, verb,
//	                              and (net.go) net-apply --first|--update, net-switch, leave, reset, silence-enter, silence-exit, maint-enter, maint-exit,
//	                              owner-add, owner-remove, diag;
//	                              (p3.go) settings-get, settings-set, status-get, diag-summary, diag-bundle, diag-read,
//	                              update-check, update-prepare, update-apply, update-status, bulk-open, bulk-close.
//	                              exec <abs path> [args]: after the drop, execve it as that uid / gid with PATH as the
//	                              only environment (prov-sec-dbus-254: dbus-send as provd, 254-h23 §6.3).
//	provclient selftest <vectors.json>
//
// Output never contains a secret: secret values are printed as the first 16 hex chars of their SHA-256.
package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const sockPath = "/tmp/run/batman-prov/helper.sock"

// capsLine: what this build does differently from the pre-UD provclient (254-v16-ud §3.1): uc2 = update.check sends
// key 2, bo2 = bulk.open sends key 2, rk1 = error reasons read from key 1, pg2 = update-progress keys 4 / 5 printed,
// nopsk = nothing derived from a passphrase is printed. Printed on stderr by helper-socket ops only.
const capsLine = "PROVCLIENT caps=uc2,bo2,rk1,pg2,nopsk"

func die(f string, a ...any) { fmt.Fprintf(os.Stderr, "provclient: "+f+"\n", a...); os.Exit(2) }

func short(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:8]) }

func sha(parts ...[]byte) []byte {
	h := sha256.New()
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}

// ---- minimal CBOR (only what the helper socket and the protocol need) -------------------------------------------

type kv struct {
	k any
	v any
}
type cmap []kv

func cHead(major byte, n uint64) []byte {
	switch {
	case n < 24:
		return []byte{major<<5 | byte(n)}
	case n < 1<<8:
		return []byte{major<<5 | 24, byte(n)}
	case n < 1<<16:
		return []byte{major<<5 | 25, byte(n >> 8), byte(n)}
	case n < 1<<32:
		return []byte{major<<5 | 26, byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
	}
	b := []byte{major<<5 | 27}
	for i := 7; i >= 0; i-- {
		b = append(b, byte(n>>(8*uint(i))))
	}
	return b
}

func cEnc(v any) []byte {
	switch x := v.(type) {
	case nil:
		return []byte{0xf6}
	case bool:
		if x {
			return []byte{0xf5}
		}
		return []byte{0xf4}
	case int:
		if x < 0 {
			return cHead(1, uint64(-x-1))
		}
		return cHead(0, uint64(x))
	case uint64:
		return cHead(0, x)
	case []byte:
		return append(cHead(2, uint64(len(x))), x...)
	case string:
		return append(cHead(3, uint64(len(x))), x...)
	case []any:
		out := cHead(4, uint64(len(x)))
		for _, e := range x {
			out = append(out, cEnc(e)...)
		}
		return out
	case cmap:
		// core deterministic: sort by encoded key bytes (insertion sort; maps here are tiny)
		type ent struct{ k, v []byte }
		es := make([]ent, 0, len(x))
		for _, e := range x {
			es = append(es, ent{cEnc(e.k), cEnc(e.v)})
		}
		for i := 1; i < len(es); i++ {
			for j := i; j > 0 && string(es[j].k) < string(es[j-1].k); j-- {
				es[j], es[j-1] = es[j-1], es[j]
			}
		}
		out := cHead(5, uint64(len(es)))
		for _, e := range es {
			out = append(out, e.k...)
			out = append(out, e.v...)
		}
		return out
	case int64:
		if x < 0 {
			return cHead(1, uint64(-x-1))
		}
		return cHead(0, uint64(x))
	case ctag:
		return append(cHead(6, x.n), cEnc(x.v)...)
	case rawCBOR:
		return x
	}
	die("cannot encode %T", v)
	return nil
}

type rawCBOR []byte

type ctag struct {
	n uint64
	v any
}

// cDec decodes one item (lenient: the client only reads helper responses; strictness is the helper's job).
func cDec(b []byte) (any, []byte, error) {
	if len(b) == 0 {
		return nil, nil, errors.New("eof")
	}
	ib := b[0]
	maj, ai := ib>>5, ib&31
	b = b[1:]
	var n uint64
	switch {
	case ai < 24:
		n = uint64(ai)
	case ai >= 24 && ai <= 27:
		l := 1 << (ai - 24)
		if len(b) < l {
			return nil, nil, errors.New("short")
		}
		for i := 0; i < l; i++ {
			n = n<<8 | uint64(b[i])
		}
		b = b[l:]
	default:
		return nil, nil, errors.New("indefinite")
	}
	switch maj {
	case 0:
		return n, b, nil
	case 1:
		return -int64(n) - 1, b, nil
	case 2, 3:
		if uint64(len(b)) < n {
			return nil, nil, errors.New("short str")
		}
		if maj == 2 {
			return append([]byte(nil), b[:n]...), b[n:], nil
		}
		return string(b[:n]), b[n:], nil
	case 4:
		a := []any{}
		for i := uint64(0); i < n; i++ {
			var v any
			var err error
			if v, b, err = cDec(b); err != nil {
				return nil, nil, err
			}
			a = append(a, v)
		}
		return a, b, nil
	case 5:
		m := cmap{}
		for i := uint64(0); i < n; i++ {
			var k, v any
			var err error
			if k, b, err = cDec(b); err != nil {
				return nil, nil, err
			}
			if v, b, err = cDec(b); err != nil {
				return nil, nil, err
			}
			m = append(m, kv{k, v})
		}
		return m, b, nil
	case 6:
		v, rest, err := cDec(b)
		return ctag{n, v}, rest, err
	case 7:
		switch ai {
		case 20:
			return false, b, nil
		case 21:
			return true, b, nil
		case 22:
			return nil, b, nil
		}
	}
	return nil, nil, errors.New("unsupported")
}

// sl3Line prints the SL-3 fields of a reply when it has them (a v1 helper's reply has none: no extra line).
func sl3Line(verb string, r cmap) {
	if op, ok := r.get(4).([]byte); ok {
		fmt.Printf("RESULT %s sl3 op=%x reboot_in_s=%v expected_down_s=%v\n", verb, op, r.get(5), r.get(6))
	}
	if p, ok := r.get(7).(bool); ok {
		fmt.Printf("RESULT %s sl3 persisted=%v\n", verb, p)
	}
}

func (m cmap) get(k uint64) any {
	for _, e := range m {
		if e.k == k {
			return e.v
		}
	}
	return nil
}

// ---- protocol computations (219-protocol §5.4, §5.7) — written from the spec, independently of the helper ----------

func clientChal(nonce, h, dacDER, ownerPub []byte) []byte {
	return sha([]byte("batman-claim-v1"), nonce, h, sha(dacDER), ownerPub)
}

func checkMac(k, cc, sn []byte) []byte {
	od := make([]byte, 13)
	od[0] = 0x08
	in := append(append([]byte{}, k...), cc...)
	in = append(in, od[0:4]...)
	in = append(in, make([]byte, 8)...)
	in = append(in, od[4:7]...)
	in = append(in, sn[8])
	in = append(in, od[7:11]...)
	in = append(in, sn[0:2]...)
	in = append(in, od[11:13]...)
	return sha(in)
}

func opInput(h, nonceHelper []byte, verb string, argsHash []byte) []byte {
	in := append([]byte("batman-owner-op-v1"), h...)
	in = append(in, nonceHelper...)
	in = append(in, byte(len(verb)))
	in = append(in, verb...)
	return append(in, argsHash...)
}

// ---- signing on the host -----------------------------------------------------------------------------------------

func loadKey(path string) *ecdsa.PrivateKey {
	b, err := os.ReadFile(path)
	if err != nil {
		die("key: %v", err)
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		die("key: not PEM")
	}
	k, err := x509.ParseECPrivateKey(blk.Bytes)
	if err != nil {
		die("key: %v", err)
	}
	return k
}

func signLowS(k *ecdsa.PrivateKey, msg []byte) []byte {
	r, s, err := ecdsa.Sign(rand.Reader, k, sha(msg))
	if err != nil {
		die("sign: %v", err)
	}
	n := elliptic.P256().Params().N
	if s.Cmp(new(big.Int).Rsh(n, 1)) > 0 {
		s.Sub(n, s)
	}
	out := make([]byte, 64)
	r.FillBytes(out[:32])
	s.FillBytes(out[32:])
	return out
}

func pub(k *ecdsa.PrivateKey) []byte {
	return elliptic.Marshal(elliptic.P256(), k.PublicKey.X, k.PublicKey.Y) //nolint:staticcheck // SEC1 65 B, test tool
}

func cmdKeygen(path string) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		die("%v", err)
	}
	der, _ := x509.MarshalECPrivateKey(k)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		die("%v", err)
	}
	pem.Encode(f, &pem.Block{Type: "EC PRIVATE KEY", Bytes: der})
	f.Close()
	fmt.Println(hex.EncodeToString(pub(k)))
}

// macKey is what the host needs to answer a claim challenge: the claim secret and the serial the response is made
// over (#255 H0).
type macKey struct{ secret, sn []byte }

// loadMacKey reads a macfile: the lines "secret=<64 hex>" and "sn=<18 hex>", nothing else. The file holds a secret:
// it must be a regular file that group and others cannot read.
func loadMacKey(path string) *macKey {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0o077 != 0 {
		die("macfile %s: must be a regular file with mode 0600 (%v)", path, err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		die("macfile: %v", err)
	}
	m, err := parseMacKey(string(b))
	if err != nil {
		die("macfile %s: %v", path, err)
	}
	return m
}

func parseMacKey(text string) (*macKey, error) {
	m := &macKey{}
	for _, l := range strings.Split(strings.TrimRight(strings.ReplaceAll(text, "\r", ""), "\n"), "\n") {
		k, v, ok := strings.Cut(l, "=")
		b, err := hex.DecodeString(v)
		switch {
		case !ok || err != nil:
			return nil, errors.New("a line is not name=<hex>")
		case k == "secret" && m.secret == nil && len(b) == 32:
			m.secret = b
		case k == "sn" && m.sn == nil && len(b) == 9:
			m.sn = b
		default:
			return nil, errors.New("only one secret=<64 hex> and one sn=<18 hex> line are taken")
		}
	}
	if m.secret == nil || m.sn == nil {
		return nil, errors.New("secret= or sn= missing")
	}
	return m, nil
}

// answer is the signer's reply to one line. "SIGN <purpose> <hex>" -> "SIG <hex>" (purposes are a closed list);
// "MAC <ClientChal, 64 hex>" -> "MACR <hex>" when a macfile was given. Anything else: "ERR".
func answer(k *ecdsa.PrivateKey, mk *macKey, line string) string {
	f := strings.Fields(strings.TrimRight(line, "\r"))
	if len(f) == 2 && f[0] == "MAC" {
		cc, err := hex.DecodeString(f[1])
		if mk == nil || err != nil || len(cc) != 32 {
			return "ERR"
		}
		return "MACR " + hex.EncodeToString(checkMac(mk.secret, cc, mk.sn))
	}
	if len(f) != 3 || f[0] != "SIGN" {
		return "ERR"
	}
	msg, err := hex.DecodeString(f[2])
	if err != nil || !(f[1] == "owner-op" && strings.HasPrefix(string(msg), "batman-owner-op-v1") ||
		f[1] == "owner-enc" && strings.HasPrefix(string(msg), "batman-owner-enc-v1") ||
		f[1] == "cose" && isCoseSigStructure(msg)) {
		return "ERR"
	}
	return "SIG " + hex.EncodeToString(signLowS(k, msg))
}

// cmdSign answers the node side's lines on stdin, one reply line each.
func cmdSign(keyPath, macPath string) {
	k := loadKey(keyPath)
	var mk *macKey
	if macPath != "" {
		mk = loadMacKey(macPath)
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	for in.Scan() {
		fmt.Println(answer(k, mk, in.Text()))
	}
}

// isCoseSigStructure: the only "cose" messages the signer signs are a COSE Sig_structure for a net_config, a
// net_secrets or a member_list object (["Signature1", protected, "batman-netcfg-v1" | "batman-secrets-v1" |
// "batman-members-v1", payload]). member_list was added to network/update in 508dcb6 (2026-11-13) without this rule:
// every update unit got "signer refused" since (found 2026-11-22 by a v1.6 power-loss unit on wsl.35)
func isCoseSigStructure(msg []byte) bool {
	x, rest, err := cDec(msg)
	a, ok := x.([]any)
	if err != nil || len(rest) != 0 || !ok || len(a) != 4 || a[0] != "Signature1" {
		return false
	}
	l, _ := a[2].([]byte)
	// + network/switch (#255 S5): its label was missing on 2026-12-02 the same way (47ee: "signer refused")
	return string(l) == labelNetcfg || string(l) == labelSecrets || string(l) == labelMembers || string(l) == labelSwitch
}

// ---- node side ----------------------------------------------------------------------------------------------------

type client struct {
	c       *net.UnixConn
	id      uint64
	h       []byte
	signIn  *bufio.Scanner
	retried bool // the one reconnect after a close on the first request
	// oprequest mode only (cmdOpRequest): requests are captured instead of sent, signatures made with a local key
	fake func(verb string, args cmap) (uint64, cmap)
	key  *ecdsa.PrivateKey
}

// callTimeout: PROVCLIENT_TIMEOUT_S (default 30). The claim-lock fix's busy path (a held config-save lock) makes one
// call take ~35 s (--save 10 s + one retry 10 s + the best-effort --save after the restore 10 s + the lock steps).
func callTimeout() time.Duration {
	s := 30
	if v := os.Getenv("PROVCLIENT_TIMEOUT_S"); v != "" {
		if _, err := fmt.Sscanf(v, "%d", &s); err != nil || s < 1 || s > 600 {
			die("PROVCLIENT_TIMEOUT_S=%q: want 1..600", v)
		}
	}
	return time.Duration(s) * time.Second
}

func (cl *client) call(verb string, args cmap) (uint64, cmap) {
	if cl.fake != nil {
		return cl.fake(verb, args)
	}
	cl.id++
	req := cEnc(cmap{{uint64(1), verb}, {uint64(2), cl.id}, {uint64(3), args}})
	cl.c.SetDeadline(time.Now().Add(callTimeout()))
	n, err := 0, error(nil)
	buf := make([]byte, 1<<17)
	if _, werr := cl.c.Write(req); werr != nil {
		// a connection the helper already closed (a refused peer uid closes at accept, before our request: the retry
		// below races that close) fails on the write, not the read — the same "closed" outcome, never a tool error
		// (#255 batch 2: prov-sock-254 on 47ee printed "write: broken pipe" for the refused uid 65534 gid 471)
		if !errors.Is(werr, syscall.EPIPE) && !errors.Is(werr, syscall.ECONNRESET) {
			die("write: %v", werr)
		}
		err = werr
	} else {
		n, err = cl.c.Read(buf)
	}
	var ne net.Error
	timedOut := errors.As(err, &ne) && ne.Timeout()
	if (err != nil || n == 0) && !timedOut && cl.id == 1 && !cl.retried {
		// closed on the first request: the helper's accept rate (5 new connections a second, 254-p2-impl §4.3) or its
		// 4-connection limit — back off and try once more on a new connection (254-h23 §10 point 2). Never after a
		// timeout: the helper got the request and may still be running it, and a verb is not idempotent (a second
		// net.apply behind a slow first one: 04 wsl.21, 2026-11-01)
		cl.retried = true
		cl.c.Close()
		time.Sleep(time.Second)
		if c, derr := net.DialUnix("unixpacket", nil, &net.UnixAddr{Name: sockPath, Net: "unixpacket"}); derr == nil {
			cl.c, cl.id = c, 0
			return cl.call(verb, args)
		}
	}
	if err != nil || n == 0 {
		if timedOut {
			fmt.Println("TIMEOUT") // no answer within PROVCLIENT_TIMEOUT_S: outcome unknown, not a refusal
			return 998, nil
		}
		fmt.Println("CONN-CLOSED") // the helper closed the connection (e.g. a peer uid it refuses)
		return 999, nil
	}
	x, _, err := cDec(buf[:n])
	if err != nil {
		die("bad response: %v", err)
	}
	m, _ := x.(cmap)
	code, _ := m.get(2).(uint64)
	res, _ := m.get(3).(cmap)
	return code, res
}

func (cl *client) sign(purpose string, msg []byte) []byte {
	if cl.key != nil {
		return signLowS(cl.key, msg)
	}
	fmt.Printf("SIGN %s %s\n", purpose, hex.EncodeToString(msg))
	if !cl.signIn.Scan() {
		die("signer gone")
	}
	f := strings.Fields(strings.TrimRight(cl.signIn.Text(), "\r"))
	if len(f) != 2 || f[0] != "SIG" {
		die("signer refused")
	}
	b, err := hex.DecodeString(f[1])
	if err != nil || len(b) != 64 {
		die("bad signature")
	}
	return b
}

// mac asks the host for the claim response over clientChal ("MAC <hex>" -> "MACR <64 hex>", #255 H0). The claim
// secret never is on this side.
func (cl *client) mac(clientChal []byte) []byte {
	fmt.Printf("MAC %s\n", hex.EncodeToString(clientChal))
	if !cl.signIn.Scan() {
		die("signer gone")
	}
	f := strings.Fields(strings.TrimRight(cl.signIn.Text(), "\r"))
	if len(f) != 2 || f[0] != "MACR" {
		die("the host did not answer the claim challenge (no macfile for this node?)")
	}
	b, err := hex.DecodeString(f[1])
	if err != nil || len(b) != 32 {
		die("bad claim response")
	}
	return b
}

func (cl *client) nonce() (node, helper []byte) {
	code, r := cl.call("nonce", cmap{{uint64(1), cl.h}})
	if code != 0 {
		die("nonce: code %d", code)
	}
	a, _ := r.get(1).([]byte)
	b, _ := r.get(2).([]byte)
	return a, b
}

// ownerOp builds a request envelope of type typ with body + owner-op (key 31) signed by the host.
func (cl *client) ownerOp(typ string, body cmap) []byte { return cl.ownerOpSigned(typ, body, body) }

// ownerOpSigned: as ownerOp, but the signature covers args_hash(signed) while the envelope carries body (only
// PROVCLIENT_SIGN_ARGS_SHA uses a signed != body: UD20's negative arm, one variable changed)
func (cl *client) ownerOpSigned(typ string, body, signed cmap) []byte {
	_, nh := cl.nonce()
	ah := sha(cEnc(signed))
	sig := cl.sign("owner-op", opInput(cl.h, nh, typ, ah))
	full := append(cmap{}, body...)
	full = append(full, kv{uint64(31), cmap{{uint64(1), typ}, {uint64(2), sig}}})
	return cEnc(cmap{{uint64(0), []any{uint64(1), uint64(0)}}, {uint64(1), uint64(1)}, {uint64(2), typ}, {uint64(3), full}})
}

// dropPrivileges: secrets already read; then uid/gid 471, no supplementary groups, not dumpable (254-p1-impl §2.2).
func dropPrivileges() { dropTo(471, 471) }

// dropTo: uid / gid (sock-as: another uid, for the socket permission and PEERCRED tests, 254-h23 §4.5)
func dropTo(uid, gid int) {
	if os.Geteuid() != 0 {
		die("node mode starts as root (it reads root-only secrets, then drops)")
	}
	if err := syscall.Setgroups([]int{}); err != nil {
		die("setgroups: %v", err)
	}
	if err := syscall.Setgid(gid); err != nil {
		die("setgid: %v", err)
	}
	if err := syscall.Setuid(uid); err != nil {
		die("setuid: %v", err)
	}
	if syscall.Getuid() != uid || syscall.Geteuid() != uid || syscall.Getgid() != gid {
		die("privilege drop did not take")
	}
	if g, _ := syscall.Getgroups(); len(g) != 0 {
		die("supplementary groups left: %v", g)
	}
	const prSetDumpable, prGetDumpable = 4, 3
	syscall.RawSyscall(syscall.SYS_PRCTL, prSetDumpable, 0, 0)
	if d, _, _ := syscall.RawSyscall(syscall.SYS_PRCTL, prGetDumpable, 0, 0); d != 0 {
		die("still dumpable")
	}
}

func cmdNode(args []string) {
	if len(args) == 0 {
		die("node: op missing")
	}
	// sock-as <uid> [--gid <gid>] -- <op> [args]: the op as another uid / gid (default gid = uid); a refused connect
	// prints "CONN-ERR <reason>", a connection the helper closes prints "CONN-CLOSED" (254-h23 §4.5 prov-sock-254)
	uid, gid := 471, 471
	if args[0] == "sock-as" {
		if len(args) < 4 {
			die("usage: sock-as <uid> [--gid <gid>] -- <op> [args]")
		}
		u, err := strconv.Atoi(args[1])
		if err != nil || u <= 0 {
			die("sock-as: uid %q (never 0)", args[1])
		}
		uid, gid = u, u
		args = args[2:]
		if args[0] == "--gid" {
			if len(args) < 2 {
				die("sock-as: --gid needs a value")
			}
			if gid, err = strconv.Atoi(args[1]); err != nil || gid <= 0 {
				die("sock-as: gid %q", args[1])
			}
			args = args[2:]
		}
		if len(args) < 2 || args[0] != "--" {
			die("sock-as: -- <op> missing")
		}
		args = args[1:]
	}
	op := args[0]
	// secrets first, as root (never stdin: stdin is the signer channel). The claim secret is not among them (#255 H0).
	// the network values (fd 3) for net-apply: read here, as root, before the drop (254-p1-impl §4.2)
	var netIn *netInput
	if op == "net-apply" {
		netIn = readFd3()
	}
	// settings-set key 20 (phone-AP ssid= / psk=): fd 3 too, read here as root before the drop (p3.go)
	var p3In map[string]string
	if p3NeedsFd3(op, args) {
		p3In = readFd3KV()
	}
	// #254 claim-lock fix §11.3: PROVCLIENT_PW_FILE = a root-only file (created here, as root, O_EXCL 0600) that
	// receives the password the helper returned, so a node-side musl crypt() probe can check it against shadow —
	// the password never reaches stdout, a log or the host. Opened before the privilege drop; written after.
	var pwOut *os.File
	if p := os.Getenv("PROVCLIENT_PW_FILE"); p != "" {
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			die("PROVCLIENT_PW_FILE: %v", err)
		}
		pwOut = f
	}
	savePw := func(pw string) {
		if pwOut != nil && pw != "" {
			pwOut.WriteString(pw + "\n")
		}
		if pwOut != nil {
			pwOut.Close()
		}
	}
	dropTo(uid, gid)
	if op == "proxy" {
		if len(args) != 2 {
			die("usage: proxy <socket path>")
		}
		cmdProxy(args[1])
		return
	}
	if op == "exec" {
		if len(args) < 2 || !strings.HasPrefix(args[1], "/") {
			die("usage: exec <absolute path> [args]")
		}
		err := syscall.Exec(args[1], args[1:], []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin"})
		die("exec %s: %v", args[1], err)
	}
	// a helper-socket op from here on: the capability line, on STDERR (exec's stdout belongs to the program it runs and
	// proxy's stdout is its data channel, so neither prints it; 254-v16-ud §3.1)
	fmt.Fprintln(os.Stderr, capsLine)
	c, err := net.DialUnix("unixpacket", nil, &net.UnixAddr{Name: sockPath, Net: "unixpacket"})
	if err != nil {
		fmt.Printf("CONN-ERR %v\n", err)
		os.Exit(3)
	}
	h := make([]byte, 32)
	rand.Read(h)
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	cl := &client{c: c, h: h, signIn: in}
	hexArg := func(i int) []byte {
		if len(args) <= i {
			die("%s: argument %d missing", op, i)
		}
		b, err := hex.DecodeString(args[i])
		if err != nil {
			die("%s: argument %d not hex", op, i)
		}
		return b
	}
	switch op {
	case "info":
		code, r := cl.call("info.state", cmap{})
		fmt.Printf("RESULT info.state code=%d state=%v gen=%v owners=%v rm=%v\n", code, r.get(1), r.get(2), r.get(3), r.get(4))
		code, r = cl.call("info.cert", cmap{})
		cert, _ := r.get(1).([]byte)
		sn, _ := r.get(2).([]byte)
		fmt.Printf("RESULT info.cert code=%d cert_sha=%s sn=%x\n", code, short(cert), sn)
	case "prove": // #255 protocol v2: the helper half of id/prove (prove.go)
		fmt.Println(prove(cl, h))
	case "claim", "claim-attacker", "claim-attacker-chal":
		ownerPub := hexArg(1)
		encPub := hexArg(2)
		code, r := cl.call("info.cert", cmap{})
		if code != 0 {
			die("info.cert %d", code)
		}
		cert, _ := r.get(1).([]byte)

		nn, _ := cl.nonce()
		bound := ownerPub
		if op != "claim" { // the buyer's response, the attacker's owner_pub (§4.1 negative test)
			bound = hexArg(3)
		}
		chal := clientChal(nn, h, cert, bound)
		resp := cl.mac(chal)
		sigEnc := cl.sign("owner-enc", append([]byte("batman-owner-enc-v1"), encPub...))
		req := cmap{{uint64(1), h}, {uint64(2), resp}, {uint64(3), ownerPub}, {uint64(4), encPub}, {uint64(5), sigEnc}}
		if op == "claim-attacker-chal" {
			// also hand the node the ClientChal the response was made over (key 6): only the helper-clientchal mutant
			// reads it (prov-claim-kp's negative control); a release helper refuses the unknown key outright
			req = append(req, kv{uint64(6), chal})
		}
		code, r = cl.call("claim.verify", req)
		tag, _ := r.get(1).([]byte)
		adv, _ := r.get(2).([]byte)
		pw, _ := r.get(3).(string)
		savePw(pw)
		fmt.Printf("RESULT claim.verify code=%d tag=%s adv=%s pw=%s\n", code, short(tag), short(adv), short([]byte(pw)))
		if opv, ok := r.get(4).([]byte); ok { // SL-3 (#255): a claim that reboots: op, reboot_in_s, expected_down_s
			fmt.Printf("RESULT claim.verify sl3 op=%x reboot_in_s=%v expected_down_s=%v\n", opv, r.get(5), r.get(6))
		}
	case "replay": // claim.replay with the STORED owner_pub (hex arg 1): one nonce gives both the CheckMac nonce and
		// the owner-op's nonce_helper (a second `nonce` call would make the helper pick the newer node nonce)
		ownerPub := hexArg(1)
		code, r := cl.call("info.cert", cmap{})
		if code != 0 {
			die("info.cert %d", code)
		}
		cert, _ := r.get(1).([]byte)

		nn, nh := cl.nonce()
		resp := cl.mac(clientChal(nn, h, cert, ownerPub))
		body := cmap{{uint64(1), resp}}
		sig := cl.sign("owner-op", opInput(h, nh, "claim/replay", sha(cEnc(body))))
		full := append(cmap{}, body...)
		full = append(full, kv{uint64(31), cmap{{uint64(1), "claim/replay"}, {uint64(2), sig}}})
		env := cEnc(cmap{{uint64(0), []any{uint64(1), uint64(0)}}, {uint64(1), uint64(1)}, {uint64(2), "claim/replay"}, {uint64(3), full}})
		code, r = cl.call("claim.replay", cmap{{uint64(1), h}, {uint64(2), env}})
		tag, _ := r.get(1).([]byte)
		pw, _ := r.get(3).(string)
		savePw(pw)
		fmt.Printf("RESULT claim.replay code=%d tag=%s pw=%s\n", code, short(tag), short([]byte(pw)))
		sl3Line("claim.replay", r)
	case "ssh-keys":
		var keys []any
		for _, k := range args[1:] {
			keys = append(keys, k)
		}
		env := cl.ownerOp("ssh_keys/set", cmap{{uint64(1), keys}})
		code, r := cl.call("ssh_keys.set", cmap{{uint64(1), h}, {uint64(2), env}})
		why, _ := r.get(1).(uint64) // 329-sshkeys-cut §3.4: reason 25 = not known to be persisted (0 = none)
		fmt.Printf("RESULT ssh_keys.set code=%d reason=%d\n", code, why)
		sl3Line("ssh_keys.set", r)
	case "root-reset":
		env := cl.ownerOp("root_password/reset", cmap{})
		code, r := cl.call("root_password.reset", cmap{{uint64(1), h}, {uint64(2), env}})
		pw, _ := r.get(1).(string)
		savePw(pw)
		fmt.Printf("RESULT root_password.reset code=%d pw=%s\n", code, short([]byte(pw)))
		sl3Line("root_password.reset", r)
	case "rename":
		env := cl.ownerOp("settings/set", cmap{{"hostname", "x"}})
		code, _ := cl.call("settings.set", cmap{{uint64(1), h}, {uint64(2), env}})
		fmt.Printf("RESULT settings.set(hostname) code=%d\n", code)
	case "verb": // a bare verb with no args, for the schema / forbidden-verb tests
		code, _ := cl.call(args[1], cmap{})
		fmt.Printf("RESULT %s code=%d\n", args[1], code)
	default:
		if !netOp(cl, op, args, netIn, hexArg) && !p3Op(cl, op, args, p3In, hexArg) {
			die("unknown op %q", op)
		}
	}
}

func main() {
	if len(os.Args) < 2 {
		die("usage: provclient node <op> … | sign <key> | keygen <key> | selftest <vectors.json>")
	}
	switch os.Args[1] {
	case "node":
		cmdNode(os.Args[2:])
	case "sign":
		mac := ""
		if len(os.Args) > 3 {
			mac = os.Args[3]
		}
		cmdSign(os.Args[2], mac)
	case "keygen":
		cmdKeygen(os.Args[2])
	case "selftest":
		selftest(os.Args[2])
	case "oprequest":
		cmdOpRequest(os.Args[2:])
	default:
		die("unknown mode %q", os.Args[1])
	}
}

// cmdOpRequest: oprequest <keyfile> <h hex> <nonce_helper hex> -- <op> [args] — the P3 op's requests exactly as node mode
// builds them (the same p3Op code path; only the transport differs): the helper's nonce is the given one, the owner-op
// is signed with <keyfile>, and every request other than "nonce" is printed as "REQ <verb> <args hex>" instead of sent.
// tests/tools/provclient-helpercheck feeds them to the real node.Handle (#254 v1.6 g4 PR B: bulk.open answered code 3
// "owner-op signature / nonce" on 04). Test tool only: no socket, no privilege drop.
func cmdOpRequest(a []string) {
	if len(a) < 5 || a[3] != "--" {
		die("usage: oprequest <keyfile> <h hex> <nonce_helper hex> -- <op> [args]")
	}
	h, err1 := hex.DecodeString(a[1])
	nh, err2 := hex.DecodeString(a[2])
	if err1 != nil || err2 != nil || len(h) != 32 || len(nh) != 32 {
		die("oprequest: h and nonce_helper are 32 bytes of hex")
	}
	args := a[4:]
	cl := &client{h: h, key: loadKey(a[0])}
	cl.fake = func(verb string, x cmap) (uint64, cmap) {
		if verb == "nonce" {
			return 0, cmap{{uint64(1), make([]byte, 32)}, {uint64(2), nh}}
		}
		fmt.Printf("REQ %s %s\n", verb, hex.EncodeToString(cEnc(x)))
		return 0, cmap{}
	}
	hexArg := func(i int) []byte {
		if len(args) <= i {
			die("%s: argument %d missing", args[0], i)
		}
		b, err := hex.DecodeString(args[i])
		if err != nil {
			die("%s: argument %d not hex", args[0], i)
		}
		return b
	}
	if !p3Op(cl, args[0], args, nil, hexArg) {
		die("oprequest: %q is not a P3 op", args[0])
	}
}
