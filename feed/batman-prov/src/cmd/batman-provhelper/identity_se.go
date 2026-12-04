//go:build prov_se

package main

// #255 chip backend slice 2 (docs/design/255-chip-backend.md §3.3): the helper's identity on a chip node. The keys
// are in the chip; the card holds only R's node_id, which says which chip this card belongs to. Nothing here makes
// a key, reads or writes /v2/identity/file/, or touches the overlay's /etc/batman-prov/identity.

import (
	"errors"
	"fmt"
	"os"
	"time"

	"batman-prov/keystore"
	"batman-prov/rstore"
	"batman-prov/se608"
)

// §3.3: the chip is read at most six times, ten seconds apart.
const (
	seTries = 6
	seWait  = 10 * time.Second
)

type seIDDeps struct {
	root             string // where mountRO / mountRW put p5
	lock             func() (func(), error)
	mountRO, mountRW func() (func(), error)
	trial            func() bool
	// open opens the bus and takes the chip lock without blocking (§3.5); release gives both back.
	open  func() (bus se608.Bus, release func(), err error)
	sleep func(time.Duration)
	// settled is this boot's settled verdict code ("" = none yet): a boot S11 judged f5 is not served, whatever a
	// second look at R would say now (§3.3 row "已認領，S11 判 f5"; security review of slice 2, finding 2).
	settled func() string
	// flag: the card's node_id is not this chip's (an unclaimed card) — the S89 loop makes it f5 identity.
	flag func()
	log  func(string, ...any)
}

// loadChip reads a burned chip. Only "no answer" (and a bus that cannot be opened: another process holds the chip
// lock, the device is not there yet) is tried again; a chip that answers and is not burned, or whose certificate
// does not match it, is an answer. On success the bus stays open: the caller owns release.
func loadChip(d seIDDeps) (*keystore.SE, func(), error) {
	var last error
	for i := 1; i <= seTries; i++ {
		bus, release, err := d.open()
		if err == nil {
			k, lerr := keystore.LoadSE(se608.New(bus))
			if lerr == nil {
				if i > 1 {
					d.log("identity: chip read at try %d (earlier: %v)", i, last)
				}
				return k, release, nil
			}
			release()
			if !errors.Is(lerr, keystore.ErrTransient) {
				return nil, nil, lerr
			}
			err = lerr
		}
		last = err
		if i < seTries {
			d.sleep(seWait)
		}
	}
	return nil, nil, fmt.Errorf("chip not read after %d tries: %w", seTries, last)
}

// ensureIdentitySE decides, at every helper start, whether this card and this chip are one pair (§3.3's table) and
// returns the chip identity to serve with. Every error means "serve nothing"; none of them changes the verdict
// here. With the identity returned, the bus stays open and the chip lock held for the life of the process (§3.5).
//
//   - new card (factory HEAD, no node_id, no file key set, no reset in progress) + burned chip, not a trial slot ->
//     node_id := the chip's id, written once; serve
//   - unclaimed with a node_id: the chip's -> serve; another -> flag (f5 identity through the S89 loop), no service
//   - unclaimed with a file node's key set -> flag, no service
//   - claimed: serve only when stage 1 says valid with the chip's id as the live identity (the same rule as S11)
//   - the chip not burned, silent, or with a certificate that does not match it; R not readable -> no service
func ensureIdentitySE(d seIDDeps) (*keystore.SE, error) {
	k, release, chipErr := loadChip(d)
	if chipErr != nil {
		d.log("identity: chip: %v", chipErr) // always said: the decision below may name another reason first
	}
	fail := func(err error) (*keystore.SE, error) {
		if release != nil {
			release()
		}
		return nil, err
	}
	if code := d.settled(); code == rstore.F5 {
		return fail(errors.New("identity: this boot's verdict is f5: not served"))
	}
	unlock, err := d.lock()
	if err != nil {
		return fail(fmt.Errorf("identity: helper.flock: %v", err))
	}
	defer unlock()
	rel, err := d.mountRO()
	if err != nil {
		return fail(fmt.Errorf("identity: R not readable (%v): a chip node has no copy to serve from", err))
	}
	_, serr := rstore.ReadFileIdentity(d.root, identityFiles)
	fileSet := serr == nil || !errors.Is(serr, os.ErrNotExist)
	nodeID, nerr := readNodeID(d.root)
	v := rstore.Stage1(d.root, func() (string, error) {
		if chipErr != nil {
			return "", chipErr
		}
		return k.DeviceID(), nil
	})
	rel()
	unclaimed := v.Code == rstore.FactoryPending
	switch {
	case nerr != nil:
		return fail(fmt.Errorf("identity: R node_id: %v", nerr))
	case fileSet:
		if unclaimed {
			d.flag()
		}
		return fail(errors.New("identity: R holds a file node's key set: this card is not a chip node's (f5 identity)"))
	case chipErr != nil:
		return fail(fmt.Errorf("identity: %v", chipErr))
	case v.Code == rstore.F5:
		return fail(fmt.Errorf("identity: R is %s %s: not served", v.Code, v.Reason))
	}
	id := k.DeviceID()
	if nodeID == "" {
		if !unclaimed || v.ResetPending {
			return fail(fmt.Errorf("identity: no node_id in R and R is not a new card's (%s, reset pending %v)", v.Code, v.ResetPending))
		}
		if d.trial() {
			return fail(errors.New("identity: a new card's node_id is not written on a trial slot (I-4)"))
		}
		relW, err := d.mountRW()
		if err != nil {
			return fail(fmt.Errorf("identity: p5 cannot be written: %v", err))
		}
		err = rstore.EnsureIdentity(d.root, id)
		// EnsureIdentity leaves an existing file alone, and an empty node_id file reads as "none" above (a power
		// cut between its creation and its content, or a card that was edited). Serve only when R really names
		// this chip now: otherwise any chip would be served with this card, and a claim would lock the node at its
		// next boot (security review of slice 2, finding 1).
		got, rerr := readNodeID(d.root)
		relW()
		if err != nil {
			return fail(fmt.Errorf("identity: node_id: %v", err))
		}
		if rerr != nil || got != id {
			d.flag()
			return fail(fmt.Errorf("identity: R's node_id reads %q after the write (%v), this chip is %s: not one pair (f5 identity)", got, rerr, id))
		}
		d.log("identity: new card — node_id %s (this chip's) written to R", id)
		return k, nil
	}
	if nodeID != id {
		if unclaimed {
			d.flag()
		}
		return fail(fmt.Errorf("identity: R's node_id is %s, this chip is %s: not one pair (f5 identity)", nodeID, id))
	}
	d.log("identity: chip %s is R's node_id (%s)", id, v.Code)
	return k, nil
}
