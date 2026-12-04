//go:build prov_se

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"batman-prov/converge"
	"batman-prov/keystore"
	"batman-prov/provstore"
	"batman-prov/se608"
)

// loadIdentity of a chip image (docs/design/255-chip-backend.md §3.3): read the chip, compare with R's node_id,
// serve only when they are one pair. A chip fault while serving drops provd-stable for this boot (§3.4).
func loadIdentity(p provstore.Paths, sw *stableWriter, gate *identityGate) (keystore.Identity, error) {
	armSEFail()
	k, err := ensureIdentitySE(nodeSEDeps(p, gate))
	if err != nil {
		return nil, err
	}
	k.SetFaultHook(sw.chipFault)
	return k, nil
}

func nodeSEDeps(p provstore.Paths, gate *identityGate) seIDDeps {
	lk := &helperLock{path: filepath.Join(p.RunDir, "helper.flock")}
	mnt := newP5Mount(converge.P5Dev, filepath.Join(p.RunDir, "p5w"), logf)
	return seIDDeps{
		root: mnt.dir, lock: lk.lock,
		mountRO: func() (func(), error) { return mnt.mount(false) },
		mountRW: func() (func(), error) { return mnt.mount(true) },
		trial:   realSys{p}.IsTrial,
		open: func() (se608.Bus, func(), error) {
			b, err := se608.OpenI2C(chipBus) // takes the chip lock, not blocking
			if err != nil {
				return nil, nil, err
			}
			return b, func() { _ = b.Close() }, nil
		},
		sleep:   time.Sleep,
		settled: settledCode(p.RunDir),
		flag:    gate.flag,
		log:     logf,
	}
}

// qr: a chip node's claim secret is in the chip and cannot be read; its label is made at burn time by se-sign
// (255-608b-impl.md §2.5).
func qr(provstore.Paths) int {
	fmt.Fprintln(os.Stderr, "qr: not supported on a chip node (the label is made when the chip is burned)")
	return 1
}
