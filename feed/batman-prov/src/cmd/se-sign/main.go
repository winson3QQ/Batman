// Command se-sign is the developer PC's side of burning a bench 608B (docs/design/255-608b-config.md §5,
// 255-608b-impl.md §2.5): it keeps the burn records (one claim secret per chip, made here), drives the node's
// `batman-provhelper se-burn` one step at a time over ssh, checks what the node reports against the design before
// the dev root signs, and keeps the signed certificate. It is not packed into any image.
//
//	se-sign root-new                 make the dev root (once); asks for a passphrase on the terminal
//	se-sign status <host>            the chip's state as the node reports it, and this PC's record
//	se-sign step [-lock] <host>      the next burn step; without -lock it only says what the step would do
//	se-sign sign <serial>            check the bundle, sign the certificate (asks for the passphrase)
//	se-sign cert <host>              write the signed certificate to slot 8, confirm S4, write the claim QR text
//	se-sign list                     the records (no secrets)
//
// A secret never goes to a command line, the terminal or a log: the claim secret travels on ssh's stdin, the
// passphrase is read from /dev/tty.
//
// ssh is the only protection of that secret on the way: use a host whose key ssh has verified (never
// StrictHostKeyChecking=no, never a throw-away known_hosts file). Whoever answers as the node gets the claim secret
// at S1.
package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"batman-prov/cbor"
	"batman-prov/secert"
)

// issuerCN is the dev root's name in the certificates: one character, for the 416-byte budget (impl §3.1).
const issuerCN = "D"

type env struct {
	st store
	// run runs `<remote> se-burn <args>` on host with stdin; it returns stdout, stderr and the exit error.
	run  func(host string, stdin []byte, args ...string) ([]byte, string, error)
	pass func(prompt string) ([]byte, error)
	out  io.Writer
	errw io.Writer
}

func (e env) fail(f string, a ...any) int {
	fmt.Fprintf(e.errw, "se-sign: "+f+"\n", a...)
	return 1
}

// plain makes text that came from the node safe to print: printable ASCII only, at most 300 characters (a hostile
// node must not repaint the developer's terminal; security review of slice 3, finding 5).
func plain(s string) string {
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= 300 {
			b.WriteString("...")
			break
		}
		if r >= 0x20 && r < 0x7F {
			b.WriteRune(r)
		} else {
			b.WriteByte('?')
		}
	}
	return b.String()
}

func (e env) nodeStatus(host string, stdin []byte, args ...string) (bundle, error) {
	var b bundle
	out, stderr, err := e.run(host, stdin, args...)
	if err != nil {
		return b, fmt.Errorf("the node refused or could not be reached: %v: %s", err, plain(strings.TrimSpace(stderr)))
	}
	if len(out) > 4096 {
		return b, errors.New("the node's answer is not a se-burn status (too long)")
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &b); err != nil || b.State == "" || !serialRE.MatchString(b.Serial) {
		return b, errors.New("the node's answer is not a se-burn status")
	}
	b.State, b.Detail, b.Did = plain(b.State), plain(b.Detail), plain(b.Did)
	return b, nil
}

// sameHost: a record belongs to the node its chip was first seen on. A node that only claims a chip's serial gets
// neither that chip's secret nor a place in its record (security review of slice 3, finding 3). A board that really
// moved is handled by editing "host" in the record by hand — a deliberate step.
func sameHost(rec *record, host string) error {
	if rec.Host != host {
		return fmt.Errorf("record %s was made for host %q, this is %q: not used (if the board moved, change \"host\" in the record)", rec.Serial, rec.Host, host)
	}
	return nil
}

func (e env) cmdStatus(host string) int {
	b, err := e.nodeStatus(host, nil, "status")
	if err != nil {
		return e.fail("%v", err)
	}
	fmt.Fprintf(e.out, "chip %s: state %s", b.Serial, b.State)
	if b.Detail != "" {
		fmt.Fprintf(e.out, " (%s)", b.Detail)
	}
	fmt.Fprintln(e.out)
	if r, err := e.st.load(b.Serial); err == nil {
		fmt.Fprintf(e.out, "record: %s\n", r.State)
	} else {
		fmt.Fprintln(e.out, "record: none")
	}
	return 0
}

// plan says in plain words what the next step does to the chip.
var plan = map[string]string{
	"S0": "write the configuration image and LOCK THE CONFIG ZONE (for good: the slot rules can never change again)",
	"S1": "write the claim secret and zeros to the data slots and LOCK THE DATA ZONE (for good: the claim secret can never change again), then check the secret",
	"S2": "MAKE THE THREE KEYS in the chip and LOCK THEIR SLOTS (for good: this chip's identity is fixed)",
	"S3": "nothing on the chip: read the bundle to be signed (and check the claim secret if the record is still pending)",
	"S4": "nothing: the chip is burned",
}

func (e env) cmdStep(host string, lock bool) int {
	b, err := e.nodeStatus(host, nil, "status")
	if err != nil {
		return e.fail("%v", err)
	}
	what, ok := plan[b.State]
	if !ok {
		return e.fail("chip %s is in state %q (%s): not a chip this tool burns", b.Serial, b.State, b.Detail)
	}
	rec, rerr := e.st.load(b.Serial)
	var stdin []byte
	switch b.State {
	case "S1":
		if rerr != nil {
			if !errors.Is(rerr, os.ErrNotExist) {
				return e.fail("%v", rerr)
			}
			if lock {
				if rec, err = e.st.create(b.Serial, host); err != nil {
					return e.fail("%v", err)
				}
			}
		} else if rec.State != recPending {
			return e.fail("record %s is %q but the chip's data zone is not locked: not the chip of that record", b.Serial, rec.State)
		}
	case "S2", "S3", "S4":
		if rerr != nil {
			return e.fail("chip %s has its data zone locked and this PC has no record of it (%v): its claim secret is not known here", b.Serial, rerr)
		}
	}
	if rec != nil {
		if err := sameHost(rec, host); err != nil {
			return e.fail("%v", err)
		}
	}
	if !lock {
		fmt.Fprintf(e.out, "chip %s is in %s. The next step would: %s.\nNothing was done. Run it with -lock.\n", b.Serial, b.State, what)
		return 0
	}
	if rec != nil && (b.State == "S1" || b.State == "S3") {
		stdin = []byte("serial=" + b.Serial + "\n")
		if b.State == "S1" || rec.State == recPending {
			stdin = append(stdin, []byte("secret="+rec.Secret+"\n")...)
		}
	}
	if b.State == "S4" {
		fmt.Fprintf(e.out, "chip %s is burned (record: %s)\n", b.Serial, rec.State)
		return 0
	}
	after, err := e.nodeStatus(host, stdin)
	if err != nil {
		return e.fail("%v", err)
	}
	if after.Serial != b.Serial {
		return e.fail("the node answered for chip %s, the step was for %s", after.Serial, b.Serial)
	}
	if rec != nil {
		// the chip confirmed the secret: S1's step ends with a CheckMac, and so does S3's when the secret was sent.
		// Both conditions: the secret went out, AND the node says it did the step that checks it (a chip that was
		// already past S1 when the step arrived reads no stdin and confirms nothing).
		if rec.State == recPending && strings.Contains(string(stdin), "secret=") && strings.Contains(after.Did, "secret checked") {
			rec.State = recLocked
		}
		if after.State == "S3" && rec.Cert == "" {
			rec.Bundle = &after
		}
		if err := e.st.save(rec); err != nil {
			return e.fail("the step was done on the chip but the record could not be saved: %v", err)
		}
	}
	fmt.Fprintf(e.out, "chip %s: %s -> %s (%s)\n", b.Serial, b.State, after.State, after.Did)
	return 0
}

func (e env) cmdSign(serial string) int {
	rec, err := e.st.load(serial)
	if err != nil {
		return e.fail("%v", err)
	}
	if rec.Cert != "" {
		// never a second certificate for a chip that has one: a claimed node is repaired with the same DER
		fmt.Fprintf(e.out, "chip %s already has its certificate in the record (state %s); it is not signed again\n", serial, rec.State)
		return 0
	}
	if rec.State != recLocked || rec.Bundle == nil {
		return e.fail("record %s is %q with%s bundle: sign only after the chip confirmed the secret and reported S3", serial, rec.State, map[bool]string{true: " a", false: "out a"}[rec.Bundle != nil])
	}
	keys, err := checkBundle(*rec.Bundle, serial)
	if err != nil {
		return e.fail("not signed: %v", err)
	}
	id := secert.DeviceID(keys.Identity)
	nodeID := hex.EncodeToString(id[:])
	all, err := e.st.all()
	if err != nil {
		return e.fail("%v", err)
	}
	// no key of this bundle may appear in another chip's record, in any role (checkBundle made the spelling unique)
	mine := map[string]bool{rec.Bundle.Session: true, rec.Bundle.Identity: true, rec.Bundle.ECDH: true}
	for _, o := range all {
		if o.Serial == serial {
			continue
		}
		if o.NodeID == nodeID {
			return e.fail("not signed: the identity key of this bundle already belongs to chip %s", o.Serial)
		}
		if o.Bundle != nil {
			for _, k := range []string{o.Bundle.Session, o.Bundle.Identity, o.Bundle.ECDH} {
				if k != "" && mine[strings.ToLower(k)] {
					return e.fail("not signed: a key of this bundle already belongs to chip %s", o.Serial)
				}
			}
		}
	}
	pw, err := e.pass("dev root passphrase: ")
	if err != nil {
		return e.fail("%v", err)
	}
	root, err := e.st.openRoot(pw)
	if err != nil {
		return e.fail("%v", err)
	}
	sn := make([]byte, 8)
	rand.Read(sn)
	sn[0] = sn[0]&0x7F | 0x01 // positive, no leading zero
	der, err := secert.Build(keys, issuerCN, sn, root)
	if err != nil {
		return e.fail("%v", err)
	}
	if err := secert.VerifyRoot(der, &root.PublicKey); err != nil {
		return e.fail("the certificate just built does not verify: %v", err)
	}
	rec.Cert, rec.NodeID, rec.State = hex.EncodeToString(der), nodeID, recSigned
	if err := e.st.save(rec); err != nil {
		return e.fail("%v", err)
	}
	fmt.Fprintf(e.out, "chip %s: certificate signed (%d bytes, sha256 %x), node id %s\n", serial, len(der), sha256.Sum256(der), nodeID)
	return 0
}

func (e env) cmdCert(host string) int {
	b, err := e.nodeStatus(host, nil, "status")
	if err != nil {
		return e.fail("%v", err)
	}
	rec, err := e.st.load(b.Serial)
	if err != nil {
		return e.fail("%v", err)
	}
	if err := sameHost(rec, host); err != nil {
		return e.fail("%v", err)
	}
	if rec.Cert == "" {
		return e.fail("record %s has no certificate yet: run `se-sign sign %s`", b.Serial, b.Serial)
	}
	der, _ := hex.DecodeString(rec.Cert)
	after, err := e.nodeStatus(host, der, "cert")
	if err != nil {
		return e.fail("%v", err)
	}
	if after.State != "S4" || after.Serial != b.Serial {
		return e.fail("after the write the node reports chip %s in state %s, not S4", after.Serial, after.State)
	}
	rec.State = recBurned
	if err := e.st.save(rec); err != nil {
		return e.fail("%v", err)
	}
	// the label's content, as the file image's `qr` mode prints it: CBOR {1: device id, 2: claim secret}, hex
	sec, _ := hex.DecodeString(rec.Secret)
	q, _ := cbor.Encode(cbor.M(1, rec.NodeID, 2, sec))
	qp := filepath.Join(e.st.records(), b.Serial+".claim-qr.hex")
	if err := writeFile0600(qp, []byte(hex.EncodeToString(q)+"\n")); err != nil {
		return e.fail("%v", err)
	}
	fmt.Fprintf(e.out, "chip %s: burned (S4), node id %s. The claim QR's content is in %s (it holds the claim secret: make the label from it, then delete it).\n", b.Serial, rec.NodeID, qp)
	return 0
}

func (e env) cmdList() int {
	all, err := e.st.all()
	if err != nil {
		return e.fail("%v", err)
	}
	for _, r := range all {
		fmt.Fprintf(e.out, "%s  %-8s  %s\n", r.Serial, r.State, r.NodeID)
	}
	return 0
}

func (e env) cmdRootNew() int {
	a, err := e.pass("new dev root passphrase (12 characters or more): ")
	if err != nil {
		return e.fail("%v", err)
	}
	b, err := e.pass("again: ")
	if err != nil {
		return e.fail("%v", err)
	}
	if !bytes.Equal(a, b) {
		return e.fail("the two passphrases differ")
	}
	pub, err := e.st.newRoot(a)
	if err != nil {
		return e.fail("%v", err)
	}
	fmt.Fprintf(e.out, "dev root made. Public key (SEC1, hex) — this is what a development app is built with:\n%s\n", pub)
	return 0
}

func usage(w io.Writer) int {
	fmt.Fprintln(w, "usage: se-sign [-dir D] [-ssh CMD] [-remote CMD] root-new | list | status <host> | step [-lock] <host> | sign <serial> | cert <host>")
	return 2
}

func dispatch(e env, args []string) int {
	if len(args) == 0 {
		return usage(e.errw)
	}
	unlock, err := e.st.lock()
	if err != nil {
		return e.fail("%v", err)
	}
	defer unlock()
	if last := args[len(args)-1]; strings.HasPrefix(last, "-") { // a host or a serial, never an option (ssh would take it as one)
		return usage(e.errw)
	}
	switch {
	case args[0] == "root-new" && len(args) == 1:
		return e.cmdRootNew()
	case args[0] == "list" && len(args) == 1:
		return e.cmdList()
	case args[0] == "status" && len(args) == 2:
		return e.cmdStatus(args[1])
	case args[0] == "step" && len(args) == 2:
		return e.cmdStep(args[1], false)
	case args[0] == "step" && len(args) == 3 && args[1] == "-lock":
		return e.cmdStep(args[2], true)
	case args[0] == "sign" && len(args) == 2:
		return e.cmdSign(args[1])
	case args[0] == "cert" && len(args) == 2:
		return e.cmdCert(args[1])
	}
	return usage(e.errw)
}

func main() {
	home, _ := os.UserHomeDir()
	dir := flag.String("dir", filepath.Join(home, ".batman-se"), "where the burn records and the dev root live (mode 0700)")
	ssh := flag.String("ssh", "ssh -o BatchMode=yes", "the ssh command")
	remote := flag.String("remote", "batman-provhelper", "the helper on the node (a path while no chip image is installed)")
	flag.Parse()
	e := env{st: store{dir: *dir}, out: os.Stdout, errw: os.Stderr, pass: ttyPass}
	if err := e.st.init(); err != nil {
		os.Exit(e.fail("%v", err))
	}
	sshCmd := strings.Fields(*ssh)
	e.run = func(host string, stdin []byte, args ...string) ([]byte, string, error) {
		a := append(append([]string(nil), sshCmd[1:]...), host, *remote, "se-burn")
		c := exec.Command(sshCmd[0], append(a, args...)...)
		c.Stdin = bytes.NewReader(stdin)
		var out, errb bytes.Buffer
		c.Stdout, c.Stderr = &out, &errb
		err := c.Run()
		return out.Bytes(), errb.String(), err
	}
	os.Exit(dispatch(e, flag.Args()))
}
