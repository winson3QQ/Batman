//go:build prov_se

package main

// `batman-provhelper se-burn [status | cert]` (docs/design/255-608b-config.md §5, 255-chip-backend.md §3.5): the
// burn of a bench 608B, one step per run, by the developer over ssh. The steps are in package seburn; this file is
// the gate — who may change the chip, and on which card.

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"batman-prov/converge"
	"batman-prov/provstore"
	"batman-prov/rstore"
	"batman-prov/se608"
	"batman-prov/seburn"
	"batman-prov/secert"
)

type burnDeps struct {
	// open opens the bus and takes the chip lock without blocking: it fails while a helper serves with this chip.
	open func() (se608.Bus, func(), error)
	// tryLock takes helper.flock without blocking: it fails while a helper is deciding about the identity or
	// writing R.
	tryLock func() (func(), error)
	trial   func() bool
	mountRO func() (func(), error)
	root    string
	stdin   io.Reader
	out     io.Writer
	errw    io.Writer
}

// card is what R says about the card the chip would be burned for.
type card struct {
	unclaimed bool   // a factory HEAD
	newCard   bool   // unclaimed, no node_id file at all, no file key set, no reset in progress
	why       string // why it is not a new card
}

// readCard looks at R the way S11 does (rstore.Stage1) — not at this boot's verdict in RUNDIR, which cannot tell
// whether a node_id exists. Any failure to read is an error: the caller then treats the card as claimed.
func readCard(d burnDeps) (card, error) {
	rel, err := d.mountRO()
	if err != nil {
		return card{}, fmt.Errorf("R not readable: %v", err)
	}
	defer rel()
	id, err := readNodeID(d.root)
	if err != nil {
		return card{}, fmt.Errorf("R node_id: %v", err)
	}
	_, lerr := os.Lstat(filepath.Join(d.root, "v2", "identity", "node_id"))
	hasIDFile := lerr == nil || !errors.Is(lerr, os.ErrNotExist)
	_, serr := rstore.ReadFileIdentity(d.root, identityFiles)
	fileSet := serr == nil || !errors.Is(serr, os.ErrNotExist)
	v := rstore.Stage1(d.root, func() (string, error) { return id, nil })
	c := card{unclaimed: v.Code == rstore.FactoryPending}
	switch {
	case !c.unclaimed:
		c.why = fmt.Sprintf("R is %s %s, not a factory card", v.Code, v.Reason)
	case v.ResetPending:
		c.why = "a factory reset is in progress"
	case hasIDFile:
		c.why = fmt.Sprintf("R already has a node_id (%q)", id)
	case fileSet:
		c.why = "R holds a file node's key set"
	default:
		c.newCard = true
	}
	return c, nil
}

// burnInput parses what the developer PC sends on stdin: "serial=<18 hex>" and, optionally, "secret=<64 hex>", one
// per line. Nothing of it is echoed or logged.
func burnInput(r io.Reader) (*seburn.Input, error) {
	in := &seburn.Input{}
	haveSerial := false
	sc := bufio.NewScanner(io.LimitReader(r, 512))
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok {
			continue
		}
		switch k {
		case "serial":
			b, err := hex.DecodeString(v)
			if err != nil || len(b) != 9 {
				return nil, errors.New("stdin: serial must be 18 hex characters")
			}
			copy(in.Serial[:], b)
			haveSerial = true
		case "secret":
			b, err := hex.DecodeString(v)
			if err != nil || len(b) != 32 {
				return nil, errors.New("stdin: secret must be 64 hex characters")
			}
			var s [32]byte
			copy(s[:], b)
			in.Secret = &s
		}
	}
	if !haveSerial {
		return nil, errors.New("stdin: no expected serial")
	}
	return in, nil
}

type burnOut struct {
	Did string `json:"did,omitempty"`
	seburn.Status
}

// seBurn runs one se-burn command. rc 0 = done, 1 = refused or failed (the reason on stderr), 2 = usage.
func seBurn(args []string, d burnDeps) int {
	mode := ""
	if len(args) == 1 {
		mode = args[0]
	}
	if len(args) > 1 || (mode != "" && mode != "status" && mode != "cert") {
		fmt.Fprintln(d.errw, "usage: batman-provhelper se-burn [status | cert < cert.der]")
		return 2
	}
	refuse := func(f string, a ...any) int {
		fmt.Fprintf(d.errw, "se-burn: refused: "+f+"\n", a...)
		return 1
	}
	emit := func(o burnOut) int {
		b, _ := json.Marshal(o)
		fmt.Fprintln(d.out, string(b))
		return 0
	}
	bus, release, err := d.open()
	if err != nil {
		return refuse("the chip cannot be opened (%v) — a serving helper holds it: stop the helper service first", err)
	}
	defer release()
	dev := se608.NewBurn(bus)
	if mode == "status" {
		st, err := seburn.Read(dev)
		if err != nil {
			return refuse("%v", err)
		}
		return emit(burnOut{Status: st})
	}
	unlock, err := d.tryLock()
	if err != nil {
		return refuse("helper.flock is held (%v) — the helper is working on the identity or on R", err)
	}
	defer unlock()
	if d.trial() {
		return refuse("this is a trial slot: a trial image does not change the chip")
	}
	c, cerr := readCard(d)
	st, err := seburn.Read(dev)
	if err != nil {
		return refuse("%v", err)
	}
	if mode == "cert" {
		// slot 8 has no matching certificate: any card (also the repair of a claimed node, with the original DER).
		// It has one: only an unclaimed card may get another — the app pins the certificate of a claimed node.
		if st.State == seburn.S4 && (cerr != nil || !c.unclaimed) {
			return refuse("slot 8 holds a matching certificate and this card is claimed (or R is not readable: %v): not replaced", cerr)
		}
		der, err := io.ReadAll(io.LimitReader(d.stdin, secert.MaxLen+1))
		if err != nil {
			return refuse("stdin: %v", err)
		}
		after, err := seburn.WriteCert(dev, der)
		if err != nil {
			return refuse("%v", err)
		}
		return emit(burnOut{Did: "certificate written to slot 8 and read back", Status: after})
	}
	if cerr != nil {
		return refuse("%v", cerr)
	}
	if !c.newCard {
		return refuse("the burn steps run only on a new card: %s", c.why)
	}
	var in *seburn.Input
	if seburn.NeedsInput(st.State) {
		if in, err = burnInput(d.stdin); err != nil {
			return refuse("%v", err)
		}
	}
	did, after, err := seburn.Step(dev, in)
	if err != nil {
		return refuse("%v (state now: %s)", err, after.State)
	}
	return emit(burnOut{Did: did, Status: after})
}

// tryHelperLock takes helper.flock without waiting.
func tryHelperLock(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

func seBurnMode(p provstore.Paths, args []string) int {
	mnt := newP5Mount(converge.P5Dev, filepath.Join(p.RunDir, "p5burn"), logf)
	return seBurn(args, burnDeps{
		open: func() (se608.Bus, func(), error) {
			b, err := se608.OpenI2C(chipBus)
			if err != nil {
				return nil, nil, err
			}
			return b, func() { _ = b.Close() }, nil
		},
		tryLock: func() (func(), error) { return tryHelperLock(filepath.Join(p.RunDir, "helper.flock")) },
		trial:   realSys{p}.IsTrial,
		mountRO: func() (func(), error) { return mnt.mount(false) },
		root:    mnt.dir,
		stdin:   os.Stdin, out: os.Stdout, errw: os.Stderr,
	})
}
