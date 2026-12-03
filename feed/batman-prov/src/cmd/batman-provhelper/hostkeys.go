package main

// The node's SSH host keys are made once, at the claim (docs/design/255-s8-carried.md §3): the helper runs the
// image's own dropbearkey (from /rom: an overlay file cannot stand in for it), in a fresh 0700 directory under
// RUNDIR (tmpfs, root only — never a world-writable directory), checks each key with the same program, reads it and removes the directory.
// The keys go into the claim's commit and S11 writes them into every new overlay, so the node keeps its SSH identity
// across OTAs; a factory reset drops them with the rest of auth. The key bytes go nowhere else: the log gets the
// type and the public fingerprint.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"batman-prov/rstore"
)

const (
	dropbearkeyBin = "/rom/usr/bin/dropbearkey"
	hostKeyTmp     = "hk-" // RUNDIR/hk-<random>
	hostKeyTimeout = 10 * time.Second
	hostKeyMax     = 8192
)

// hostKeyTypes: what the image's dropbear init would otherwise generate on a new overlay (its ktype_all minus the
// types this dropbear build does not have; `dropbearkey -t ecdsa` fails on it — checked by the rootfs lint).
var hostKeyTypes = []string{"ed25519", "rsa"}

type hostKeyGen struct {
	bin     string
	rundir  string
	types   []string
	timeout time.Duration
	log     func(string, ...any)
}

func (g hostKeyGen) run(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), g.timeout)
	defer cancel()
	c := exec.CommandContext(ctx, g.bin, args...)
	c.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C"}
	var out bytes.Buffer
	c.Stdout = &out // the public part and its fingerprint; the private key is only in the file
	err := c.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s: timed out", filepath.Base(g.bin))
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %v", filepath.Base(g.bin), err)
	}
	return out.Bytes(), nil
}

// generate makes one key of every type, or none: any failure returns an error and no key.
func (g hostKeyGen) generate() ([]rstore.HostKey, error) {
	dir, err := os.MkdirTemp(g.rundir, hostKeyTmp) // 0700, a name nobody can predict
	if err != nil {
		return nil, fmt.Errorf("host keys: %v", err)
	}
	defer os.RemoveAll(dir)
	var keys []rstore.HostKey
	for _, t := range g.types {
		name := "dropbear_" + t + "_host_key"
		p := filepath.Join(dir, name)
		if _, err := g.run("-t", t, "-f", p); err != nil {
			return nil, fmt.Errorf("host keys: %s: %v", t, err)
		}
		pub, err := g.run("-y", "-f", p) // the check dropbear's init makes before it trusts a key file
		if err != nil {
			return nil, fmt.Errorf("host keys: %s does not verify: %v", t, err)
		}
		f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return nil, fmt.Errorf("host keys: %s: %v", t, err)
		}
		st, err := f.Stat()
		if err != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > hostKeyMax {
			f.Close()
			return nil, fmt.Errorf("host keys: %s: not a key file", t)
		}
		data := make([]byte, st.Size())
		_, err = f.ReadAt(data, 0)
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("host keys: %s: %v", t, err)
		}
		keys = append(keys, rstore.HostKey{Name: name, Data: data})
		if g.log != nil {
			g.log("host key made at the claim: %s %s", t, fingerprintOf(pub))
		}
	}
	if len(keys) == 0 {
		return nil, errors.New("host keys: no key type configured")
	}
	return keys, nil
}

// fingerprintOf: the "Fingerprint: ..." line of `dropbearkey -y` (public), or "(no fingerprint line)".
func fingerprintOf(out []byte) string {
	for _, l := range strings.Split(string(out), "\n") {
		if f, ok := strings.CutPrefix(l, "Fingerprint: "); ok {
			f = strings.TrimSpace(f)
			if len(f) <= 128 && !strings.ContainsAny(f, "\r\x00") {
				return f
			}
		}
	}
	return "(no fingerprint line)"
}

// cleanHostKeyTmp removes key directories a helper that died mid-claim left in RUNDIR (they hold a private key
// nothing committed). Called once at start, before any claim can run.
func cleanHostKeyTmp(rundir string, log func(string, ...any)) {
	m, _ := filepath.Glob(filepath.Join(rundir, hostKeyTmp+"*"))
	for _, p := range m {
		if st, err := os.Lstat(p); err != nil || !st.IsDir() {
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			log("host keys: left-over %s not removed: %v", filepath.Base(p), err)
		} else {
			log("host keys: removed a left-over key directory of an interrupted claim")
		}
	}
}
