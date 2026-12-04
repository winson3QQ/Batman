//go:build prov_se

package main

// se-sign against a node played by the real burn code (package seburn) on the fake chip: the whole burn, what an
// interruption leaves, and what is refused. The tag is only because seburn is a chip-build package.

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"batman-prov/keystore"
	"batman-prov/se608"
	"batman-prov/se608/fakechip"
	"batman-prov/seburn"
	"batman-prov/secert"
)

type flow struct {
	t          *testing.T
	e          env
	chips      map[string]*fakechip.Chip // host -> chip
	out, errw  bytes.Buffer
	passphrase string
	sent       [][]byte             // every stdin that went to a node
	failNext   string               // the next run of this se-burn mode fails AFTER the chip did the step (a lost answer)
	hook       func(*fakechip.Chip) // runs once, just before the next step reaches the chip
	detail     string               // put into the status' detail (a hostile node's text)
}

func newFlow(t *testing.T) *flow {
	f := &flow{t: t, chips: map[string]*fakechip.Chip{}, passphrase: "correct horse battery"}
	d := filepath.Join(t.TempDir(), "se")
	f.e = env{st: store{dir: d}, out: &f.out, errw: &f.errw,
		pass: func(string) ([]byte, error) { return []byte(f.passphrase), nil },
		run:  f.node}
	if err := f.e.st.init(); err != nil {
		t.Fatal(err)
	}
	return f
}

// node is `batman-provhelper se-burn` as far as se-sign sees it.
func (f *flow) node(host string, stdin []byte, args ...string) ([]byte, string, error) {
	chip, ok := f.chips[host]
	if !ok {
		return nil, "ssh: no route to host", errors.New("exit status 255")
	}
	f.sent = append(f.sent, stdin)
	dev := se608.NewBurn(chip)
	type out struct {
		Did string `json:"did,omitempty"`
		seburn.Status
	}
	var o out
	var err error
	mode := strings.Join(args, " ")
	switch mode {
	case "status":
		o.Status, err = seburn.Read(dev)
	case "cert":
		o.Status, err = seburn.WriteCert(dev, stdin)
		o.Did = "certificate written to slot 8 and read back"
	case "":
		if f.hook != nil {
			h := f.hook
			f.hook = nil
			h(chip)
		}
		st, _ := seburn.Read(dev)
		var in *seburn.Input
		if seburn.NeedsInput(st.State) {
			in = &seburn.Input{}
			for _, l := range strings.Split(string(stdin), "\n") {
				k, v, _ := strings.Cut(l, "=")
				b, _ := hex.DecodeString(v)
				if k == "serial" {
					copy(in.Serial[:], b)
				}
				if k == "secret" && len(b) == 32 {
					var s [32]byte
					copy(s[:], b)
					in.Secret = &s
				}
			}
		}
		o.Did, o.Status, err = seburn.Step(dev, in)
	default:
		return nil, "usage", errors.New("exit status 2")
	}
	if err != nil {
		return nil, "se-burn: refused: " + err.Error(), errors.New("exit status 1")
	}
	if f.failNext == mode+"!" {
		f.failNext = ""
		return nil, "ssh: connection reset", errors.New("exit status 255")
	}
	if f.detail != "" {
		o.Detail = f.detail
	}
	b, _ := json.Marshal(o)
	return b, "", nil
}

func (f *flow) do(args ...string) int {
	f.out.Reset()
	f.errw.Reset()
	return dispatch(f.e, args)
}

func (f *flow) must(args ...string) {
	f.t.Helper()
	if rc := f.do(args...); rc != 0 {
		f.t.Fatalf("se-sign %v: rc %d: %s", args, rc, f.errw.String())
	}
}

func (f *flow) refused(why string, args ...string) {
	f.t.Helper()
	if rc := f.do(args...); rc == 0 || !strings.Contains(f.errw.String(), why) {
		f.t.Fatalf("se-sign %v: rc %d, stderr %q (want a refusal naming %q)", args, rc, f.errw.String(), why)
	}
}

func (f *flow) state(host string) string {
	st, err := seburn.Read(se608.NewBurn(f.chips[host]))
	if err != nil {
		f.t.Fatal(err)
	}
	return st.State
}

// blank returns a blank chip with its own serial (the fake's chips all carry the same one).
func blank(n byte) *fakechip.Chip {
	c := fakechip.New()
	c.Config[9] = n
	return c
}

func serialOf(c *fakechip.Chip) string {
	s := se608.Serial(c.Config)
	return hex.EncodeToString(s[:])
}

// noSecrets: neither the claim secret nor the passphrase is in what se-sign printed.
func (f *flow) noSecrets(serial string) {
	f.t.Helper()
	text := f.out.String() + f.errw.String()
	if r, err := f.e.st.load(serial); err == nil && strings.Contains(text, r.Secret) {
		f.t.Fatal("the claim secret was printed")
	}
	if strings.Contains(text, f.passphrase) {
		f.t.Fatal("the passphrase was printed")
	}
}

func TestBurnFlow(t *testing.T) {
	f := newFlow(t)
	chip := fakechip.New()
	f.chips["n1"] = chip
	serial := serialOf(chip)
	f.must("root-new")
	pubHex := strings.TrimSpace(strings.Split(strings.TrimSpace(f.out.String()), "\n")[1])

	// without -lock nothing happens, in any state, and no record is made
	f.must("step", "n1")
	if f.state("n1") != "S0" || !strings.Contains(f.out.String(), "LOCK THE CONFIG ZONE") {
		t.Fatalf("dry run: state %s, out %q", f.state("n1"), f.out.String())
	}
	f.must("step", "-lock", "n1")
	f.must("step", "n1") // S1, dry
	if _, err := f.e.st.load(serial); err == nil || f.state("n1") != "S1" {
		t.Fatal("a dry run at S1 made a record or changed the chip")
	}
	f.must("step", "-lock", "n1") // S1: record made, secret sent, confirmed
	rec, err := f.e.st.load(serial)
	if err != nil || rec.State != recLocked || f.state("n1") != "S2" {
		t.Fatalf("after S1: record %+v err %v, chip %s", rec, err, f.state("n1"))
	}
	f.noSecrets(serial)
	secret := rec.Secret
	f.refused("sign only after", "sign", serial) // no bundle yet
	f.must("step", "-lock", "n1")                // S2 -> S3
	f.must("step", "-lock", "n1")                // S3: the bundle comes home
	rec, _ = f.e.st.load(serial)
	if rec.Bundle == nil || rec.Bundle.State != "S3" || rec.Secret != secret {
		t.Fatalf("record after S3: %+v", rec)
	}
	// S3 with a locked record sends the serial only
	if last := string(f.sent[len(f.sent)-1]); strings.Contains(last, "secret=") || !strings.Contains(last, "serial="+serial) {
		t.Fatal("the secret was sent again although the chip had confirmed it")
	}
	f.refused("no certificate yet", "cert", "n1")
	f.passphrase = "a wrong passphrase!!"
	f.refused("wrong passphrase", "sign", serial)
	f.passphrase = "correct horse battery"
	f.must("sign", serial)
	f.noSecrets(serial)
	rec, _ = f.e.st.load(serial)
	der, _ := hex.DecodeString(rec.Cert)
	if rec.State != recSigned || len(der) == 0 || len(der) > secert.MaxLen {
		t.Fatalf("after sign: %+v", rec)
	}
	// signed by the dev root whose public key root-new printed
	pub, _ := hex.DecodeString(pubHex)
	rootPub, err := parsePub(pub)
	if err != nil || secert.VerifyRoot(der, rootPub) != nil {
		t.Fatalf("the certificate does not verify with the printed dev root key: %v", err)
	}
	// signing again gives no second certificate
	f.must("sign", serial)
	if r2, _ := f.e.st.load(serial); r2.Cert != rec.Cert {
		t.Fatal("a second certificate was signed for the same chip")
	}
	f.must("cert", "n1")
	f.noSecrets(serial)
	rec, _ = f.e.st.load(serial)
	if rec.State != recBurned || f.state("n1") != "S4" {
		t.Fatalf("after cert: record %s, chip %s", rec.State, f.state("n1"))
	}
	k, err := keystore.LoadSE(se608.New(chip))
	if err != nil || k.DeviceID() != rec.NodeID || !bytes.Equal(k.Cert(), der) {
		t.Fatalf("the helper's backend: %v", err)
	}
	// the claim QR text: mode 0600, holds the node id and the secret
	qp := filepath.Join(f.e.st.records(), serial+".claim-qr.hex")
	fi, err := os.Stat(qp)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("claim QR file: %v %v", fi, err)
	}
	q, _ := os.ReadFile(qp)
	qb, _ := hex.DecodeString(strings.TrimSpace(string(q)))
	sec, _ := hex.DecodeString(secret)
	if !bytes.Contains(qb, sec) || !bytes.Contains(qb, []byte(rec.NodeID)) {
		t.Fatal("the claim QR text does not carry the node id and the secret")
	}
	// every file under the store is 0600, every directory 0700
	filepath.Walk(f.e.st.dir, func(p string, fi os.FileInfo, err error) error {
		if want := os.FileMode(0o600); err == nil && !fi.IsDir() && fi.Mode().Perm() != want {
			t.Errorf("%s has mode %v", p, fi.Mode().Perm())
		}
		if err == nil && fi.IsDir() && fi.Mode().Perm() != 0o700 {
			t.Errorf("%s has mode %v", p, fi.Mode().Perm())
		}
		return nil
	})
	f.must("list")
	if !strings.Contains(f.out.String(), serial) || strings.Contains(f.out.String(), secret) {
		t.Fatalf("list: %q", f.out.String())
	}
	// the repair of a claimed node: the same DER goes back in, byte for byte
	fakechip.WriteCert(chip, make([]byte, 0))
	f.must("cert", "n1")
	if !bytes.HasPrefix(chip.Data[se608.SlotCert], der) {
		t.Fatal("the repair wrote another certificate")
	}
}

// S1 interrupted after the data lock, before this PC learned that the secret was confirmed (the answer was lost):
// the record stays pending with the SAME secret; S3 sends it again, the chip confirms, the record is locked.
func TestBurnFlowLostAnswerAtS1(t *testing.T) {
	f := newFlow(t)
	chip := fakechip.New()
	f.chips["n1"] = chip
	serial := serialOf(chip)
	f.must("step", "-lock", "n1")
	f.failNext = "!"
	if rc := f.do("step", "-lock", "n1"); rc == 0 {
		t.Fatal("a lost answer was reported as success")
	}
	rec, err := f.e.st.load(serial)
	if err != nil || rec.State != recPending || f.state("n1") != "S2" {
		t.Fatalf("after the lost answer: record %+v %v, chip %s", rec, err, f.state("n1"))
	}
	secret := rec.Secret
	f.must("step", "-lock", "n1") // S2
	f.must("step", "-lock", "n1") // S3: secret sent again and confirmed
	rec, _ = f.e.st.load(serial)
	if rec.State != recLocked || rec.Secret != secret || !strings.Contains(string(f.sent[len(f.sent)-1]), "secret="+secret) {
		t.Fatalf("after S3: %s", rec.State)
	}
}

func TestBurnFlowRefusals(t *testing.T) {
	f := newFlow(t)
	f.must("root-new")
	f.refused("not replaced", "root-new")
	f.refused("could not be reached", "status", "nowhere")

	// a chip whose data zone is locked and that this PC has no record of: its secret is unknown here
	c, _, err := fakechip.NewBurned()
	if err != nil {
		t.Fatal(err)
	}
	f.chips["stranger"] = c
	f.refused("no record", "step", "-lock", "stranger")
	f.refused("no record", "step", "stranger")

	// a foreign chip
	v := blank(5)
	se608.NewBurn(v).WriteConfigImage(se608.Image(true, v.Config[17]))
	v.LockConfigForTest()
	f.chips["variant"] = v
	f.refused("not a chip this tool burns", "step", "-lock", "variant")

	// a record that says "locked" for a chip whose data zone is open: not that chip
	a := blank(1)
	f.chips["a"] = a
	f.must("step", "-lock", "a")
	r, _ := f.e.st.create(serialOf(a), "a")
	r.State = recLocked
	f.e.st.save(r)
	f.refused("not the chip of that record", "step", "-lock", "a")

	// two records must not share an identity key: a node's root cannot get a certificate for another node's key
	one, two := blank(2), blank(3)
	f.chips["one"], f.chips["two"] = one, two
	for _, h := range []string{"one", "two"} {
		for i := 0; i < 4; i++ {
			f.must("step", "-lock", h)
		}
	}
	f.must("sign", serialOf(one))
	r2, _ := f.e.st.load(serialOf(two))
	r1, _ := f.e.st.load(serialOf(one))
	r2.Bundle.Identity = r1.Bundle.Identity
	f.e.st.save(r2)
	f.refused("already belongs to chip "+serialOf(one), "sign", serialOf(two))

	// a bundle the node changed after the chip was read (a slot rule) is not signed
	b := blank(4)
	f.chips["b"] = b
	for i := 0; i < 4; i++ {
		f.must("step", "-lock", "b")
	}
	rb, _ := f.e.st.load(serialOf(b))
	cfg, _ := hex.DecodeString(rb.Bundle.Config)
	cfg[22] ^= 0x01
	rb.Bundle.Config = hex.EncodeToString(cfg)
	f.e.st.save(rb)
	f.refused("not signed", "sign", serialOf(b))
	if r, _ := f.e.st.load(serialOf(b)); r.Cert != "" {
		t.Fatal("a certificate was kept for a refused bundle")
	}
	if f.do("bogus") != 2 || f.do("step", "-lock") != 2 || f.do() != 2 {
		t.Fatal("usage")
	}
}

// The store refuses a directory other users can read.
func TestStoreModes(t *testing.T) {
	d := filepath.Join(t.TempDir(), "open")
	os.MkdirAll(d, 0o755)
	if err := (store{dir: d}).init(); err == nil {
		t.Fatal("a 0755 directory was accepted")
	}
}

// A bundle is signed only under a record whose secret the chip has confirmed: a pending record (the answer of S1
// was lost and S3's check has not run) is not signed, even when the bundle is there.
func TestBurnFlowSignNeedsConfirmedSecret(t *testing.T) {
	f := newFlow(t)
	f.must("root-new")
	chip := blank(9)
	f.chips["n"] = chip
	for i := 0; i < 4; i++ {
		f.must("step", "-lock", "n")
	}
	r, _ := f.e.st.load(serialOf(chip))
	if r.Bundle == nil || r.State != recLocked {
		t.Fatalf("setup: %+v", r)
	}
	r.State = recPending
	f.e.st.save(r)
	f.refused("sign only after", "sign", serialOf(chip))
	if r2, _ := f.e.st.load(serialOf(chip)); r2.Cert != "" {
		t.Fatal("signed under a pending record")
	}
}

// Security review of slice 3, finding 1: another chip's key in another spelling (upper-case hex) is not a second
// identity — the bundle is refused; and no key may be shared between two records in any role.
func TestBurnFlowKeySpellingAndSharing(t *testing.T) {
	f := newFlow(t)
	f.must("root-new")
	x, b := blank(21), blank(22)
	f.chips["x"], f.chips["b"] = x, b
	for _, h := range []string{"x", "b"} {
		for i := 0; i < 4; i++ {
			f.must("step", "-lock", h)
		}
	}
	rx, _ := f.e.st.load(serialOf(x))
	rb, _ := f.e.st.load(serialOf(b))
	own := *rb.Bundle
	rb.Bundle.Identity = strings.ToUpper(rx.Bundle.Identity) // X is not signed yet: its record has no node id
	f.e.st.save(rb)
	f.refused("not signed", "sign", serialOf(b))
	bb := own
	bb.Session = rx.Bundle.ECDH // one of X's other keys, in another role
	rb.Bundle = &bb
	f.e.st.save(rb)
	f.refused("already belongs to chip "+serialOf(x), "sign", serialOf(b))
	if r, _ := f.e.st.load(serialOf(b)); r.Cert != "" {
		t.Fatal("signed")
	}
	rb.Bundle = &own
	f.e.st.save(rb)
	f.must("sign", serialOf(b)) // control: its own bundle is signed
}

// Finding 2: the store is one command's at a time, a record is made once, and a record becomes "locked" only when
// the node says it did the step that checks the secret.
func TestBurnFlowStoreLockAndConfirmation(t *testing.T) {
	f := newFlow(t)
	unlock, err := f.e.st.lock()
	if err != nil {
		t.Fatal(err)
	}
	f.chips["n"] = blank(31)
	f.refused("another se-sign is running", "step", "-lock", "n")
	f.refused("another se-sign is running", "list")
	unlock()
	if _, err := f.e.st.create(serialOf(f.chips["n"]), "n"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.e.st.create(serialOf(f.chips["n"]), "n"); err == nil {
		t.Fatal("a second record was made for one chip")
	}
	// the chip moves on between this PC's look (S1) and its step: the node reads no stdin at S2 and confirms nothing
	f.must("step", "-lock", "n") // S0 -> S1
	f.hook = func(c *fakechip.Chip) {
		other := [32]byte{0xEE}
		if _, _, err := seburn.Step(se608.NewBurn(c), &seburn.Input{Serial: se608.Serial(c.Config), Secret: &other}); err != nil {
			t.Fatal(err)
		}
	}
	f.must("step", "-lock", "n")
	r, _ := f.e.st.load(serialOf(f.chips["n"]))
	if r.State != recPending {
		t.Fatalf("record is %q although the chip never confirmed this record's secret", r.State)
	}
	// and at S3 the chip refuses this record's secret: the mismatch is found now, not at the claim
	if rc := f.do("step", "-lock", "n"); rc == 0 {
		t.Fatal("S3 accepted a secret that is not the chip's")
	}
	if r, _ := f.e.st.load(serialOf(f.chips["n"])); r.State != recPending {
		t.Fatalf("record is %q", r.State)
	}
}

// Finding 3: a record is used only with the node it was made for.
func TestBurnFlowRecordBoundToHost(t *testing.T) {
	f := newFlow(t)
	f.must("root-new")
	c := blank(41)
	f.chips["good"] = c
	f.must("step", "-lock", "good")
	f.must("step", "-lock", "good") // record made for "good", secret confirmed
	f.chips["evil"] = c             // another host answers with the same chip serial
	sent := len(f.sent)
	f.refused("was made for host", "step", "-lock", "evil")
	f.refused("was made for host", "step", "evil")
	for _, s := range f.sent[sent:] {
		if strings.Contains(string(s), "secret=") {
			t.Fatal("the secret went to another host")
		}
	}
	for i := 0; i < 2; i++ {
		f.must("step", "-lock", "good")
	}
	f.must("sign", serialOf(c))
	f.refused("was made for host", "cert", "evil")
	f.must("cert", "good")
}

// Finding 5: what the node says is printed as plain text only.
func TestNodeTextIsMadePlain(t *testing.T) {
	if got := plain("ok\x1b[2J\x1b[Hchip 0000: state S0\r\n"); strings.ContainsAny(got, "\x1b\r\n") {
		t.Fatalf("%q", got)
	}
	if got := plain(strings.Repeat("a", 5000)); len(got) > 310 {
		t.Fatalf("%d characters", len(got))
	}
	f := newFlow(t)
	f.chips["n"] = blank(51)
	f.detail = "\x1b[2Jfake screen"
	f.must("status", "n")
	if strings.Contains(f.out.String(), "\x1b") {
		t.Fatal("an escape sequence from the node reached the terminal")
	}
}
