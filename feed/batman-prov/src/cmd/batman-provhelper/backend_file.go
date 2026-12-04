//go:build !prov_se

package main

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"batman-prov/cbor"
	"batman-prov/converge"
	"batman-prov/keystore"
	"batman-prov/provstore"
)

// loadIdentity of a file image (SL-3 S7 D1): the identity is R's (/v2/identity/file); the overlay copy is rewritten
// from it before it is loaded. The stable writer and the gate are the chip image's.
func loadIdentity(p provstore.Paths, _ *stableWriter, _ *identityGate) (keystore.Identity, error) {
	if err := ensureIdentity(nodeIdentityDeps(p)); err != nil {
		logf("%v", err)
	}
	return keystore.Load(p.Identity())
}

// nodeIdentityDeps: ensureIdentity on the node — the same helper.flock and RUNDIR mount point as the R writer (wireR),
// which starts after it.
func nodeIdentityDeps(p provstore.Paths) idDeps {
	lk := &helperLock{path: filepath.Join(p.RunDir, "helper.flock")}
	mnt := newP5Mount(converge.P5Dev, filepath.Join(p.RunDir, "p5w"), logf)
	return idDeps{
		overlay: p.Identity(), root: mnt.dir, lock: lk.lock,
		mountRO:  func() (func(), error) { return mnt.mount(false) },
		mountRW:  func() (func(), error) { return mnt.mount(true) },
		trial:    realSys{p}.IsTrial,
		generate: keystore.Generate,
		log:      logf,
	}
}

func qr(p provstore.Paths) int {
	// SL-3 S7: the claim window is this boot's settled R verdict (f1), not the v1 overlay record
	if code := settledCode(p.RunDir)(); code != "f1" {
		fmt.Fprintf(os.Stderr, "qr: not in the claim window (verdict %q)\n", code)
		return 1
	}
	ks, err := keystore.Load(p.Identity())
	if err != nil {
		return 1
	}
	sec, _ := os.ReadFile(filepath.Join(p.Identity(), "claim.secret"))
	b, _ := cbor.Encode(cbor.M(1, ks.DeviceID(), 2, sec))
	fmt.Println(hex.EncodeToString(b))
	return 0
}
