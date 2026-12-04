package node

// Read-only verbs (docs/design/254-p2-impl.md §1.3, §4.3): answered WITHOUT n.mu, so provd's ctl connection, a second
// phone and provclient are not queued behind a state change (net.apply can hold the mutex for minutes) or BootFinish.
// They touch only n.P, n.KS (read-only after Load; Cert / SN return copies), n.BootID, n.Log and the overlay files
// (read with a retry: WriteOverlay renames the record before the meta, F-P25) — never nonces / signLog / replayF /
// Verdict / finishFails. Quotas (uid 471 is one principal; a quota per connection alone is reset by reconnecting):
// helper-wide 10/s burst 40 and per connection 5/s burst 20; over -> ERate, the connection stays.

import (
	"errors"
	"sync"
	"time"

	"batman-prov/cbor"
	"batman-prov/keystore"
	"batman-prov/proto"
	"batman-prov/provstore"
)

// readOnlyVerbs is the closed list; every other verb takes the mutex.
var readOnlyVerbs = map[string]bool{"health.get": true, "info.boot_id": true, "info.cert": true, "info.ecdh_pub": true,
	"info.state": true, "info.net": true, "info.owners": true, "status.get": true,
	"settings.get": true, "update.status": true, "adv.id": true,
	// #255 impl §2.6: id/prove's signature. Not under n.mu: a login must not wait behind a state change, and it
	// changes nothing (the purpose is fixed, the content is the caller's 32-byte handshake hash).
	"sign.session": true}

const (
	roGlobalRate, roGlobalBurst = 10, 40
	roConnRate, roConnBurst     = 5, 20
)

// bucket is a token bucket; the zero value with rate / burst set starts full.
type bucket struct {
	mu          sync.Mutex
	rate, burst float64
	tokens      float64
	last        time.Time
}

func (b *bucket) take(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.last.IsZero() {
		b.tokens = b.burst
	} else {
		b.tokens += now.Sub(b.last).Seconds() * b.rate
		if b.tokens > b.burst {
			b.tokens = b.burst
		}
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// NewConn returns the handler of one helper-socket connection, with its own read-only quota (sock.ServeConns).
func (n *Node) NewConn() func(cbor.Map) cbor.Map {
	b := &bucket{rate: roConnRate, burst: roConnBurst}
	// status.get (254-p3-impl §3.1-9): provd keeps the 1/s per app connection (one BLE session); provd's single ro
	// connection carries every session, so here a connection gets the helper-wide 2/s (code review m1)
	sb := &bucket{rate: statusGlobalRate, burst: statusGlobalRate}
	return func(req cbor.Map) cbor.Map { return n.handleQ(req, b, sb) }
}

func (n *Node) now() time.Time {
	if n.clock != nil {
		return n.clock()
	}
	return time.Now()
}

// trial is info.state key 5: the cached batman-slot is-trial (TrialCached, <= 5 s old) when the daemon wired one.
func (n *Node) trial() bool {
	if n.TrialCached != nil {
		return n.TrialCached()
	}
	return n.Sys.IsTrial()
}

// recordRO is the record the read-only verbs answer from: R's effective one (SL-3 S7 — the v1 overlay record they read
// before is written by nobody on R), read through the gate snapshot and the store's lock, never n.mu. No store yet =
// EStorage (provd keeps its cache, §4.3); a factory HEAD = an unclaimed node.
func (n *Node) recordRO() (*provstore.Record, *Error) {
	st := n.gateStore.Load()
	if st == nil {
		return nil, fail(EStorage, "#255: R is not readable yet")
	}
	a, err := st.Snapshot()
	if err != nil {
		return nil, fail(EStorage, "R: %v", err)
	}
	if a == nil {
		return &provstore.Record{State: provstore.Unclaimed}, nil
	}
	rec, err := provstore.Decode(a.Record)
	if err != nil {
		return nil, fail(EUnsupported, "R record: %v", err)
	}
	return rec, nil
}

// sessSignRate: sign.session has its own helper-wide quota (the 2/s of the other signatures is buildNodeCert's).
// provd asks once per app connection and new connections are limited to 20 a minute, so this only bounds how fast a
// compromised provd can make the identity backend (the chip) sign.
const sessSignRate, sessSignBurst = 4, 8

// signSession is id/prove's signature: "batman-node-session-v1" ‖ h by the identity backend (the file backend's
// certificate key, the chip's session key). A backend that cannot answer right now is EBusy, never a signature.
func (n *Node) signSession(a cbor.Map, now time.Time) (cbor.Map, *Error) {
	if e := onlyKeys(a, 1); e != nil {
		return nil, e
	}
	h, e := bytesArg(a, 1, 32)
	if e != nil {
		return nil, e
	}
	if !n.sessSign.take(now) {
		return nil, fail(ERate, "sign.session: helper-wide quota")
	}
	sig, err := n.KS.SignPurpose(keystore.PurposeSession, h)
	if errors.Is(err, keystore.ErrTransient) {
		return nil, fail(EBusy, "identity backend: %v", err)
	}
	if err != nil {
		return nil, fail(ESchema, "%v", err)
	}
	return cbor.M(1, sig), nil
}

func (n *Node) readOnly(verb string, a cbor.Map, conn, statusConn *bucket) (cbor.Map, *Error) {
	now := n.now()
	if verb == "sign.session" {
		// its own quota only: a login must not be refused because status polls used up the shared read-only one
		return n.signSession(a, now)
	}
	if conn != nil && !conn.take(now) {
		return nil, fail(ERate, "read-only verbs: per-connection quota")
	}
	if !n.roGlobal.take(now) {
		return nil, fail(ERate, "read-only verbs: helper-wide quota")
	}
	if verb == "status.get" {
		return n.statusGet(a, now, statusConn)
	}
	if verb == "settings.get" {
		return n.settingsGet(a)
	}
	if verb == "update.status" {
		if e := onlyKeys(a); e != nil {
			return nil, e
		}
		return n.updateStatus()
	}
	if verb == "health.get" {
		// provd's poll (§3.8.2): {1: bytes its PUT has received, 2: true = its bind of http.2 failed}; both optional
		if e := onlyKeys(a, 1, 2); e != nil {
			return nil, e
		}
		if n.Health == nil {
			return nil, fail(EUnsupported, "no health source")
		}
		up, haveUp := getUint(a, 1)
		bv, _ := a.Get(2)
		bf, _ := bv.(bool)
		r := cbor.M(1, n.Health())
		if h := n.httpField(up, haveUp, bf); h != nil {
			r = append(r, cbor.Entry{K: uint64(2), V: h})
		}
		return r, nil
	}
	if e := onlyKeys(a); e != nil {
		return nil, e
	}
	switch verb {
	case "info.cert":
		// 3 = the identity backend ("file" / "se"): provd builds node_cert in that form (#255 impl §2.6)
		return cbor.M(1, n.KS.Cert(), 2, n.KS.SN(), 3, n.KS.Backend()), nil
	case "info.ecdh_pub":
		return cbor.M(1, n.KS.ECDHPub()), nil
	case "info.boot_id":
		return cbor.M(1, n.BootID), nil
	}
	rec, e := n.recordRO()
	if e != nil {
		return nil, e
	}
	switch verb {
	case "info.state":
		return cbor.M(1, rec.State, 2, rec.Generation, 3, uint64(len(rec.Owners)), 4, rec.RadioManaged, 5, n.trial()), nil
	case "info.net":
		// net_id / version / left / unfinished for the app's "already done" decision (254-wireless-txn §4.1); unfinished
		// is also 1 while this node's own join is still in steps 1-4 (F-P39). provd routes it only for the owner and
		// member roles: a stable net_id to any BLE peer would link a fleet (§14).
		var nid any
		var ver uint64
		if rec.Net != nil {
			nid, ver = rec.Net.NetID, rec.Net.Version
		}
		return cbor.M(1, nid, 2, ver, 3, rec.Left, 4, false), nil // 4: no wireless transaction on R (S7)
	case "info.owners": // provd verifies auth/owner with these (§1.3)
		pubs := []any{}
		for _, o := range rec.Owners {
			pubs = append(pubs, o.Pub)
		}
		return cbor.M(1, pubs), nil
	case "adv.id":
		// #329: a fresh 3-byte nonce and its tag under adv_owner, for provd to advertise; never the key. No 32-byte
		// adv_owner_key (unclaimed, legacy record) -> EUnsupported, like a missing record.
		if len(rec.AdvOwnerKey) != 32 {
			return nil, fail(EUnsupported, "no advert key")
		}
		nn := rnd(3)
		return cbor.M(1, append(nn, proto.AdvIDTag(proto.AdvOwner(rec.AdvOwnerKey, n.KS.DeviceID()), nn)...)), nil
	}
	return nil, fail(ESchema, "unreachable")
}
