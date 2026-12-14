package main

// net.go — the owner operations of the #254 tier-B units (docs/design/254-h23-harness.md §4.6; 219-protocol §5.3, §7):
// network/join and network/update (net.apply), network/leave, owner/add, owner/remove, diag/bundle. COSE objects are
// built here from the spec (219 §7.1–§7.3), independently of the helper:
//
//	net_config  COSE_Sign1 (tag 18), protected {1: -7, 3: "batman/netcfg"}, external_aad "batman-netcfg-v1", signed
//	            by the owner (the network's admin) on the WSL host ("SIGN cose <Sig_structure>")
//	net_secrets COSE_Sign1 of {1 net_id, 2 version, 3 SHA-256(DAC pub), 4 COSE_Encrypt}, the plaintext encrypted ON
//	            THE NODE to the helper's ECDH key: ECDH-ES P-256 ephemeral, HKDF-SHA256 over the COSE KDF context,
//	            ChaCha20-Poly1305 — so a mesh key never leaves the node (254-p1-impl §4.2)
//
// Secrets come in on fd 3 (opened by the root shell that starts provclient, read before the privilege drop), one
// "key=value" per line: mesh_id, channel, bw, sae (>= 8 bytes); nothing secret is ever printed (sha prefixes only).

import (
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"
)

const (
	labelNetcfg  = "batman-netcfg-v1"
	labelSecrets = "batman-secrets-v1"
	labelMembers = "batman-members-v1"
	labelSwitch  = "batman-network-switch-v1"
)

// netInput: the values read from fd 3 (before the drop)
type netInput struct {
	meshID  string
	channel uint64
	bw      uint64
	sae     string
	country string // net_config key 5; "TW" unless fd 3 has a country= line (a mismatch: the refused country change)
}

func readFd3() *netInput {
	f := os.NewFile(3, "fd3")
	if f == nil {
		die("net: fd 3 is not open (mesh_id / channel / bw / sae)")
	}
	b, err := io.ReadAll(io.LimitReader(f, 4096))
	f.Close()
	if err != nil {
		die("net: fd 3: %v", err)
	}
	in := &netInput{bw: 2, country: "TW"}
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimRight(l, "\r"), "=")
		if !ok {
			continue
		}
		switch k {
		case "mesh_id":
			in.meshID = v
		case "channel":
			in.channel, _ = strconv.ParseUint(v, 10, 32)
		case "bw":
			in.bw, _ = strconv.ParseUint(v, 10, 8)
		case "sae":
			in.sae = v
		case "country":
			in.country = v
		}
	}
	if in.meshID == "" || in.channel == 0 || len(in.sae) < 8 {
		die("net: fd 3 lacks mesh_id / channel / an sae of >= 8 bytes")
	}
	return in
}

func u32be(n uint64) []byte { return []byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)} }

// sigStructure = cbor(["Signature1", protected, external_aad, payload]) (RFC 9052 §4.4; 219 §7.1)
func sigStructure(prot []byte, label string, payload []byte) []byte {
	return cEnc([]any{"Signature1", prot, []byte(label), payload})
}

func coseProt(ctype string) []byte { return cEnc(cmap{{uint64(1), -7}, {uint64(3), ctype}}) }

// sign1 asks the host to sign and returns the encoded COSE_Sign1 item (tag 18)
func (cl *client) sign1(ctype, label string, payload []byte) []byte {
	prot := coseProt(ctype)
	sig := cl.sign("cose", sigStructure(prot, label, payload))
	return cEnc(ctag{18, []any{prot, cmap{}, payload, sig}})
}

// objectHash = SHA-256(Sig_structure) of an encoded COSE_Sign1 (219 §7.1)
func objectHash(raw []byte) []byte {
	x, _, err := cDec(raw)
	if err != nil {
		die("object hash: %v", err)
	}
	t, ok := x.(ctag)
	a, ok2 := t.v.([]any)
	if !ok || !ok2 || len(a) != 4 {
		die("object hash: not a COSE_Sign1")
	}
	prot, _ := a[0].([]byte)
	payload, _ := a[2].([]byte)
	pm, _, _ := cDec(prot)
	ct, _ := pm.(cmap).get(3).(string)
	label := map[string]string{"batman/netcfg": labelNetcfg, "batman/secrets": labelSecrets, "batman/members": labelMembers}[ct]
	if label == "" {
		die("object hash: content type %q", ct)
	}
	return sha(sigStructure(prot, label, payload))
}

func hkdf32(ikm, info []byte) []byte {
	prk := hmac.New(sha256.New, make([]byte, 32)) // salt absent = HashLen zero bytes (RFC 5869)
	prk.Write(ikm)
	m := hmac.New(sha256.New, prk.Sum(nil))
	m.Write(info)
	m.Write([]byte{1})
	return m.Sum(nil)
}

// encryptTo builds the COSE_Encrypt (tag 96) of plain for the node: ECDH-ES (alg -25) with a fresh ephemeral key,
// content alg 24 (ChaCha20-Poly1305). eph / iv are parameters only for the selftest (vectors); nil = random.
func encryptTo(plain []byte, label string, nodePub, targetHash, netID []byte, version uint64, eph *ecdh.PrivateKey, iv []byte) (any, []byte) {
	np, err := ecdh.P256().NewPublicKey(nodePub)
	if err != nil {
		die("encrypt: node ECDH key: %v", err)
	}
	if eph == nil {
		if eph, err = ecdh.P256().GenerateKey(rand.Reader); err != nil {
			die("encrypt: %v", err)
		}
	}
	if iv == nil {
		iv = make([]byte, 12)
		rand.Read(iv)
	}
	z, err := eph.ECDH(np)
	if err != nil {
		die("encrypt: ecdh: %v", err)
	}
	bodyProt := cEnc(cmap{{uint64(1), 24}})
	recProt := cEnc(cmap{{uint64(1), -25}})
	epk := eph.PublicKey().Bytes() // 65 B uncompressed
	coseKey := cmap{{uint64(1), 2}, {-1, 1}, {-2, epk[1:33]}, {-3, epk[33:65]}}
	ctx := cEnc([]any{24, []any{nil, nil, nil}, []any{targetHash, nil, nil}, []any{256, recProt, append(append([]byte{}, netID...), u32be(version)...)}})
	cek := hkdf32(z, ctx)
	aead, err := chacha20poly1305.New(cek)
	if err != nil {
		die("encrypt: %v", err)
	}
	aad := cEnc([]any{"Encrypt", bodyProt, []byte(label)})
	ct := aead.Seal(nil, iv, plain, aad)
	return ctag{96, []any{bodyProt, cmap{{uint64(5), iv}}, ct, []any{[]any{recProt, cmap{{-1, coseKey}}, []byte{}}}}}, cek
}

// nodeKeys: the helper's ECDH public key and SHA-256 of its DAC public key (from info.cert)
func (cl *client) nodeKeys() (ecdhPub, dacHash []byte) {
	code, r := cl.call("info.ecdh_pub", cmap{})
	if code != 0 {
		die("info.ecdh_pub: code %d", code)
	}
	ecdhPub, _ = r.get(1).([]byte)
	code, r = cl.call("info.cert", cmap{})
	if code != 0 {
		die("info.cert: code %d", code)
	}
	der, _ := r.get(1).([]byte)
	c, err := x509.ParseCertificate(der)
	if err != nil {
		die("info.cert: %v", err)
	}
	pk, err := c.PublicKey.(interface {
		ECDH() (*ecdh.PublicKey, error)
	}).ECDH()
	if err != nil {
		die("info.cert: DAC key: %v", err)
	}
	return ecdhPub, sha(pk.Bytes())
}

// netObjects: net_config (version ver, prev hash prev or nil) + net_secrets for this node
func (cl *client) netObjects(in *netInput, ownerPub, netID []byte, ver uint64, prev []byte) (cfg, sec []byte) {
	var p3 any
	if prev != nil {
		p3 = prev
	}
	payload := cEnc(cmap{{uint64(1), netID}, {uint64(2), ver}, {uint64(3), p3}, {uint64(4), "dv-test"}, {uint64(5), in.country},
		{uint64(6), cmap{{uint64(1), in.meshID}, {uint64(2), in.channel}, {uint64(3), in.bw}}}, {uint64(8), []any{ownerPub}}})
	cfg = cl.sign1("batman/netcfg", labelNetcfg, payload)
	return cfg, cl.netSecrets(in, netID, ver)
}

// memberList: the version's member_list (219 §7.5; the helper checks only the admin signature, net_id and version —
// docs/design/254-net-update-members.md §2.2-3), empty lists
func (cl *client) memberList(netID []byte, ver uint64) []byte {
	return cl.sign1("batman/members", labelMembers, cEnc(cmap{{uint64(1), netID}, {uint64(2), ver}, {uint64(3), nil},
		{uint64(4), []any{}}, {uint64(5), []any{}}, {uint64(6), []any{}}, {uint64(7), []any{}}}))
}

// netSecrets: this node's net_secrets for (netID, version) — the SAE key from fd 3 encrypted ON THE NODE to the
// helper's ECDH key; the root secret is random per call (P1 checks nothing about it)
func (cl *client) netSecrets(in *netInput, netID []byte, ver uint64) []byte {
	ep, dh := cl.nodeKeys()
	root := make([]byte, 32)
	rand.Read(root)
	plain := cEnc(cmap{{uint64(1), in.sae}, {uint64(2), root}})
	enc, _ := encryptTo(plain, labelSecrets, ep, dh, netID, ver, nil, nil)
	return cl.sign1("batman/secrets", labelSecrets, cEnc(cmap{{uint64(1), netID}, {uint64(2), ver}, {uint64(3), dh}, {uint64(4), enc}}))
}

// netOp runs one of the net / owner operations of cmdNode; returns false for an op it does not know
func netOp(cl *client, op string, args []string, in *netInput, hexArg func(int) []byte) bool {
	switch op {
	case "net-apply": // net-apply --first <owner_pub> | net-apply --update <owner_pub> <prev net_config hex>
		if len(args) < 3 {
			die("usage: net-apply --first|--first-noop <owner_pub> | --update|--update-stale-secrets <owner_pub> <prev-net_config-hex> | --join <owner_pub> <net_config-hex>")
		}
		ownerPub := hexArg(2)
		switch args[1] {
		case "--first":
			netID := make([]byte, 16)
			rand.Read(netID)
			cfg, sec := cl.netObjects(in, ownerPub, netID, 1, nil)
			env := cl.ownerOp("network/join", cmap{{uint64(1), rawCBOR(cfg)}, {uint64(3), rawCBOR(sec)}})
			code, r := cl.call("net.apply", cmap{{uint64(1), cl.h}, {uint64(2), env}})
			fmt.Printf("RESULT net.apply code=%d version=1 net_id=%x %s\n", code, netID, meshField(in.meshID))
			sl3Line("net.apply", r)
			printNetcfg(cfg) // not secret: the signed config (no keys); withheld under PROVCLIENT_NET_QUIET
		case "--first-noop": // the same join WITHOUT the owner-op (key 31): a release helper must refuse it (E_FORBIDDEN);
			// helper-nojoinop accepts it (the v1.6 join unit's negative control)
			netID := make([]byte, 16)
			rand.Read(netID)
			cfg, sec := cl.netObjects(in, ownerPub, netID, 1, nil)
			env := cEnc(cmap{{uint64(0), []any{uint64(1), uint64(0)}}, {uint64(1), uint64(1)}, {uint64(2), "network/join"},
				{uint64(3), cmap{{uint64(1), rawCBOR(cfg)}, {uint64(3), rawCBOR(sec)}}}})
			code, _ := cl.call("net.apply", cmap{{uint64(1), cl.h}, {uint64(2), env}})
			fmt.Printf("RESULT net.apply(no owner-op) code=%d version=1 net_id=%x %s\n", code, netID, meshField(in.meshID))
		case "--update", "--update-stale-secrets":
			// --update-stale-secrets: the new net_config with net_secrets of the CURRENT version (a fresh one: the
			// stored one is not readable here) — the helper must refuse it (E_BAD_OBJECT), 254-net-update-members §2.2-5
			prev := hexArg(3)
			x, _, err := cDec(prev)
			if err != nil {
				die("prev net_config: %v", err)
			}
			pl, _ := x.(ctag).v.([]any)[2].([]byte)
			pm, _, _ := cDec(pl)
			netID, _ := pm.(cmap).get(1).([]byte)
			ver, _ := pm.(cmap).get(2).(uint64)
			cfg, sec := cl.netObjects(in, ownerPub, netID, ver+1, objectHash(prev))
			what := "net.apply(update)"
			if args[1] == "--update-stale-secrets" {
				sec, what = cl.netSecrets(in, netID, ver), "net.apply(update-stale-secrets)"
			}
			// network/update: one step of the CDDL shape {1: [{1: net_config, 2: member_list, 3: net_secrets}]}; the
			// helper checks it against the stored version's admins (219 §5.3)
			step := cmap{{uint64(1), rawCBOR(cfg)}, {uint64(2), rawCBOR(cl.memberList(netID, ver+1))}, {uint64(3), rawCBOR(sec)}}
			env := cl.ownerOp("network/update", cmap{{uint64(1), []any{step}}})
			code, r := cl.call("net.apply", cmap{{uint64(1), cl.h}, {uint64(2), env}})
			fmt.Println(resultLine(what, code, r, fmt.Sprintf(" version=%d %s country=%s", ver+1, meshField(in.meshID), in.country)))
			printNetcfg(cfg)
		case "--join": // net-apply --join <owner_pub> <net_config hex>: join ANOTHER node's network — its signed
			// net_config verbatim (same net_id, same version), this node's own net_secrets (254 review A-M2)
			cfg := hexArg(3)
			x, _, err := cDec(cfg)
			if err != nil {
				die("net_config: %v", err)
			}
			pl, _ := x.(ctag).v.([]any)[2].([]byte)
			pm, _, _ := cDec(pl)
			netID, _ := pm.(cmap).get(1).([]byte)
			ver, _ := pm.(cmap).get(2).(uint64)
			if len(netID) == 0 || ver == 0 {
				die("net_config: no net_id / version")
			}
			sec := cl.netSecrets(in, netID, ver)
			env := cl.ownerOp("network/join", cmap{{uint64(1), rawCBOR(cfg)}, {uint64(3), rawCBOR(sec)}})
			code, r := cl.call("net.apply", cmap{{uint64(1), cl.h}, {uint64(2), env}})
			fmt.Printf("RESULT net.apply(join) code=%d version=%d net_id=%x %s\n", code, ver, netID, meshField(in.meshID))
			sl3Line("net.apply(join)", r)
		default:
			die("net-apply: --first, --first-noop, --update, --update-stale-secrets or --join")
		}
	case "net-switch": // net-switch <owner_pub> <pending net_config hex> [wrong-hash|wrong-version] — SL-3 §6 point 2:
		// COSE batman/network-switch {1 net_id, 2 version, 3 pending_hash} signed by this owner (the test net's admin),
		// forwarded without an owner-op like provd does
		if len(args) < 3 {
			die("usage: net-switch <owner_pub> <pending-net_config-hex> [wrong-hash|wrong-version]")
		}
		hexArg(1)
		cfg := hexArg(2)
		x, _, err := cDec(cfg)
		if err != nil {
			die("net_config: %v", err)
		}
		pl, _ := x.(ctag).v.([]any)[2].([]byte)
		pm, _, _ := cDec(pl)
		netID, _ := pm.(cmap).get(1).([]byte)
		ver, _ := pm.(cmap).get(2).(uint64)
		h := objectHash(cfg)
		mode := ""
		if len(args) > 3 {
			mode = args[3]
		}
		switch mode {
		case "":
		case "wrong-hash":
			h = sha([]byte("not the pending"))
		case "wrong-version":
			ver++
		default:
			die("net-switch: wrong-hash or wrong-version")
		}
		sw := cl.sign1("batman/network-switch", labelSwitch, cEnc(cmap{{uint64(1), netID}, {uint64(2), ver}, {uint64(3), h}}))
		env := cEnc(cmap{{uint64(0), []any{uint64(1), uint64(0)}}, {uint64(1), uint64(1)}, {uint64(2), "network/switch"},
			{uint64(3), cmap{{uint64(1), rawCBOR(sw)}}}})
		code, r := cl.call("net.apply", cmap{{uint64(1), cl.h}, {uint64(2), env}})
		fmt.Println(resultLine("net.apply(switch"+map[bool]string{true: "", false: " " + mode}[mode == ""]+")", code, r,
			fmt.Sprintf(" version=%v", r.get(1))))
		sl3Line("net.apply(switch)", r)
	case "leave":
		env := cl.ownerOp("network/leave", cmap{})
		code, r := cl.call("network.leave", cmap{{uint64(1), cl.h}, {uint64(2), env}})
		fmt.Printf("RESULT network.leave code=%d\n", code)
		sl3Line("network.leave", r)
	case "silence-enter", "silence-exit", "maint-enter", "maint-exit": // #255 helpers only (SL-3 §4, §10): owner-op, no arguments
		typ := map[string]string{"silence-enter": "silence/enter", "silence-exit": "silence/exit", "maint-enter": "maint/enter", "maint-exit": "maint/exit"}[op]
		verb := map[string]string{"silence-enter": "silence.enter", "silence-exit": "silence.exit", "maint-enter": "maint.enter", "maint-exit": "maint.exit"}[op]
		env := cl.ownerOp(typ, cmap{})
		code, r := cl.call(verb, cmap{{uint64(1), cl.h}, {uint64(2), env}})
		extra := "" // a refusal's reason (maint/enter: 26-28); maint/enter's idle_s
		if code == 0 && op == "maint-enter" {
			extra = fmt.Sprintf(" left=%v", r.get(1))
		}
		fmt.Println(resultLine(verb, code, r, extra))
		sl3Line(verb, r)
	case "reset": // #255 owner reset (docs/design/255-owner-reset.md): owner-op, no arguments; the node forgets its owner and reboots
		env := cl.ownerOp("reset", cmap{})
		code, r := cl.call("reset", cmap{{uint64(1), cl.h}, {uint64(2), env}})
		fmt.Println(resultLine("reset", code, r, ""))
		sl3Line("reset", r)
	case "owner-add": // owner-add <pub> <enc_pub> <sig_enc>: sig_enc made by the NEW owner's key on the host
		env := cl.ownerOp("owner/add", cmap{{uint64(1), hexArg(1)}, {uint64(2), hexArg(2)}, {uint64(3), hexArg(3)}})
		code, _ := cl.call("owner.add", cmap{{uint64(1), cl.h}, {uint64(2), env}})
		fmt.Printf("RESULT owner.add code=%d\n", code)
	case "owner-remove": // owner-remove <pub>: removes the owner whose SHA-256(pub) is the kid
		env := cl.ownerOp("owner/remove", cmap{{uint64(1), sha(hexArg(1))}})
		code, r := cl.call("owner.remove", cmap{{uint64(1), cl.h}, {uint64(2), env}})
		fmt.Printf("RESULT owner.remove code=%d\n", code)
		sl3Line("owner.remove", r)
	case "diag":
		env := cl.ownerOp("diag/bundle", cmap{})
		code, r := cl.call("diag.bundle", cmap{{uint64(1), cl.h}, {uint64(2), env}})
		b, _ := r.get(1).([]byte)
		fmt.Printf("RESULT diag.bundle code=%d bytes=%d sha=%s\n", code, len(b), short(b))
	default:
		return false
	}
	return true
}

// PROVCLIENT_NET_QUIET=1 (#254 v1.6 g4 PR B, 254-v16-ud §3.1 / §4.4): a join into an EXISTING mesh (the bench mesh, its
// values read on the node) prints neither the signed config (NETCFG carries the mesh id) nor a hash of the id:
// "mesh_id=withheld" instead of mesh_id_sha=. Without the flag the output is unchanged (other units' judges read both).
func netQuiet() bool { return os.Getenv("PROVCLIENT_NET_QUIET") == "1" }

func meshField(id string) string {
	if netQuiet() {
		return "mesh_id=withheld"
	}
	return "mesh_id_sha=" + short([]byte(id))
}

func printNetcfg(cfg []byte) {
	if !netQuiet() {
		fmt.Printf("NETCFG %s\n", hex.EncodeToString(cfg))
	}
}
