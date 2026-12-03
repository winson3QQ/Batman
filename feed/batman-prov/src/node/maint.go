package node

// SL-3 S6 (docs/design/255-sl3-write-side.md §9, §10; v20 state-layout s6-maint-study.md): maintenance mode — an OTA
// only while it is on — and the root channel's ota-gate.
//   - the state is in memory and in RUNDIR maint (root 0600, CBOR {1: since, 2: last_ota, 3: signer_hash, 4: boot},
//     uptime seconds): a helper restart reads it back, a reboot ends it. A file that is not ours, not 0600, a symlink,
//     from another boot or unreadable is "off": the OTA side fails closed (G5)
//   - R holds the audit (auth.last_maint, rwrite.Audit); the log never names a key or a signer (§10)
//   - maintMu guards it; it is taken under n.mu or alone (ota-gate), never the other way round (I7). ota-gate reads R
//     through the store's own lock and the gate snapshot (gateR / gateStore), never n.r under n.mu.

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"batman-prov/cbor"
	"batman-prov/rstore"
)

// maintIdle: §10 — maintenance mode ends this long (uptime s) after the last owner-signed OTA request (or the enter).
var maintIdle uint64 = 24 * 3600

type maintState struct {
	Since, LastOTA uint64
	Signer         []byte
	Boot           string
}

func (n *Node) maintFile() string { return filepath.Join(n.P.RunDir, "maint") }

// maintCur: the state now (nil = off) and whether its idle time has run out. Caller holds maintMu.
func (n *Node) maintCur() (*maintState, bool) {
	src := n.gateR.Load()
	if src == nil || src.Uptime == nil || src.Boot == nil {
		return nil, false
	}
	if !n.maintLoaded {
		n.maint, n.maintLoaded = n.maintRead(src.Boot()), true
	}
	st := n.maint
	if st == nil {
		return nil, false
	}
	return st, src.Uptime() >= st.LastOTA+maintIdle
}

// InMaint: maintenance mode is on and has not run out (S8: the carried commit waits for it to end). Takes maintMu
// only, never the node's mutex.
func (n *Node) InMaint() bool {
	n.maintMu.Lock()
	defer n.maintMu.Unlock()
	st, expired := n.maintCur()
	return st != nil && !expired
}

// maintRead: G5 — the RUNDIR file, only when it is ours, a regular 0600 file and of this boot.
func (n *Node) maintRead(boot string) *maintState {
	f, err := os.OpenFile(n.maintFile(), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			n.Log("maintenance mode: RUNDIR state not read (%v): off", err)
		}
		return nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil
	}
	sys, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o600 || !ok || int(sys.Uid) != os.Geteuid() {
		n.Log("maintenance mode: RUNDIR state is not a 0600 file of ours: off")
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil || len(b) > 4096 {
		return nil
	}
	x, err := cbor.Decode(b)
	m, isMap := x.(cbor.Map)
	if err != nil || !isMap || len(m) != 4 {
		n.Log("maintenance mode: RUNDIR state unreadable: off")
		return nil
	}
	st := &maintState{}
	var ok1, ok2, ok3, ok4 bool
	v1, _ := m.Get(1)
	v2, _ := m.Get(2)
	v3, _ := m.Get(3)
	v4, _ := m.Get(4)
	st.Since, ok1 = v1.(uint64)
	st.LastOTA, ok2 = v2.(uint64)
	st.Signer, ok3 = v3.([]byte)
	st.Boot, ok4 = v4.(string)
	if !ok1 || !ok2 || !ok3 || !ok4 || len(st.Signer) != 32 || st.LastOTA < st.Since {
		n.Log("maintenance mode: RUNDIR state unreadable: off")
		return nil
	}
	if st.Boot != boot {
		n.Log("maintenance mode: RUNDIR state of another boot: off")
		return nil
	}
	return st
}

// maintWrite: tmp (O_EXCL, 0600) + fsync + rename in RUNDIR (root 0700).
func (n *Node) maintWrite(st *maintState) error {
	b, err := cbor.Encode(cbor.M(1, st.Since, 2, st.LastOTA, 3, st.Signer, 4, st.Boot))
	if err != nil {
		return err
	}
	tmp := n.maintFile() + ".tmp"
	os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, n.maintFile())
}

// maintEnterR: §10 — verdict valid and not an OTA trial (dispatch), no change waiting for its report, not silenced
// (G4), batman-slot power-ok; the audit first (p5 read-only → EStorage, nothing entered), then RUNDIR.
func (n *Node) maintEnterR(body cbor.Map, signer []byte) (cbor.Map, *Error) {
	if len(body.Without(31)) != 0 {
		return nil, fail(ESchema, "maint/enter takes no arguments")
	}
	if n.r.Uptime == nil || n.r.Boot == nil {
		return nil, fail(EUnsupported, "maintenance mode not wired")
	}
	pending, emcon, err := n.r.Store.Facts()
	if err != nil {
		return nil, fail(EState, "R: %v", err)
	}
	if pending {
		return nil, fail(EBusy, "a change waits for its reboot and report")
	}
	if emcon {
		return nil, failR(EReject, 28, "silenced: no OTA while the radios are off")
	}
	if n.r.PowerOK != nil {
		if err := n.r.PowerOK(); err != nil {
			return nil, failR(EReject, 27, "power: %v", err)
		}
	}
	if err := n.r.Store.Audit(&rstore.LastMaint{Event: "enter", How: "request", SignerHash: signer}); err != nil {
		return nil, rErr(err)
	}
	now := n.r.Uptime()
	st := &maintState{Since: now, LastOTA: now, Signer: append([]byte(nil), signer...), Boot: n.r.Boot()}
	n.maintMu.Lock()
	defer n.maintMu.Unlock()
	if err := n.maintWrite(st); err != nil {
		n.maint, n.maintLoaded = nil, true
		return nil, fail(EApply, "maintenance mode: RUNDIR: %v", err)
	}
	n.maint, n.maintLoaded = st, true
	n.Log("maintenance mode entered")
	return cbor.M(1, maintIdle), nil
}

func (n *Node) maintExitR(body cbor.Map, signer []byte) (cbor.Map, *Error) {
	if len(body.Without(31)) != 0 {
		return nil, fail(ESchema, "maint/exit takes no arguments")
	}
	n.maintMu.Lock()
	st, expired := n.maintCur()
	n.maintMu.Unlock()
	if st == nil {
		return nil, fail(EState, "not in maintenance mode")
	}
	if expired {
		n.maintEnd("timeout", nil)
		return nil, fail(EState, "not in maintenance mode (timed out)")
	}
	n.maintEnd("request", signer)
	return cbor.M(), nil
}

// maintOTA: the OTA verbs only in maintenance mode (§10, G2); an owner-signed prepare / apply restarts the idle time.
// Caller holds n.mu.
func (n *Node) maintOTA(refresh bool) *Error {
	n.maintMu.Lock()
	st, expired := n.maintCur()
	if st == nil || expired {
		n.maintMu.Unlock()
		if expired {
			n.maintEnd("timeout", nil)
		}
		return failR(EReject, 26, "not in maintenance mode")
	}
	if refresh {
		next := *st
		next.LastOTA = n.gateR.Load().Uptime()
		if err := n.maintWrite(&next); err != nil {
			n.Log("maintenance mode: RUNDIR not updated (%v): the idle time runs from the earlier request", err)
		} else {
			n.maint = &next
		}
	}
	n.maintMu.Unlock()
	return nil
}

// maintEnd: off now (caller holds n.mu) — RUNDIR cleared, an update not applied yet stopped (G3), the audit in R.
func (n *Node) maintEnd(how string, signer []byte) {
	n.maintMu.Lock()
	n.maint, n.maintLoaded = nil, true
	if err := os.Remove(n.maintFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
		n.Log("maintenance mode: RUNDIR state not removed: %v", err)
	}
	n.maintMu.Unlock()
	n.updMaintEnded()
	if err := n.r.Store.Audit(&rstore.LastMaint{Event: "exit", How: how, SignerHash: signer}); err != nil {
		n.Log("maintenance mode ended (%s); the audit is not in R: %v", how, err)
		return
	}
	n.Log("maintenance mode ended (%s)", how)
}

// maintOpenerRemoved: §10 — the owner who opened it was removed (kid = sha256(pub)); remover = the owner-op's signer.
func (n *Node) maintOpenerRemoved(kid, remover []byte) {
	n.maintMu.Lock()
	st, _ := n.maintCur()
	opener := st != nil && bytes.Equal(st.Signer, kid)
	n.maintMu.Unlock()
	if opener {
		n.maintEnd("owner-removed", remover)
	}
}

// maintOTAReboot: update.apply armed the other slot and reboots — the audit says so first (§10). Caller holds n.mu.
func (n *Node) maintOTAReboot(signer []byte) {
	if n.r == nil || n.r.Store == nil {
		return
	}
	if err := n.r.Store.Audit(&rstore.LastMaint{Event: "exit", How: "ota-reboot", SignerHash: signer}); err != nil {
		n.Log("update.apply: the maintenance audit is not in R: %v", err)
	}
}

// MaintTick ends maintenance mode once its idle time has run out (the helper's 4 s tick).
func (n *Node) MaintTick() {
	n.maintMu.Lock()
	st, expired := n.maintCur()
	n.maintMu.Unlock()
	if st == nil || !expired {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.maintMu.Lock()
	st, expired = n.maintCur()
	n.maintMu.Unlock()
	if st != nil && expired && n.r != nil && n.r.Store != nil {
		n.maintEnd("timeout", nil)
	}
}

// OTAGate is the root channel's ota-gate (§9): an OTA may be written / armed now. Never under n.mu (I7).
func (n *Node) OTAGate() (bool, string) {
	src, st := n.gateR.Load(), n.gateStore.Load()
	if src == nil || st == nil {
		return false, "R is not readable (not a #255 helper, or not yet)"
	}
	if n.R2Verdict == nil || n.R2Verdict() != "valid" {
		return false, "this boot's verdict is not valid"
	}
	n.maintMu.Lock()
	m, expired := n.maintCur()
	n.maintMu.Unlock()
	if m == nil || expired {
		return false, "not in maintenance mode"
	}
	pending, emcon, err := st.Facts()
	switch {
	case err != nil:
		return false, "R: " + err.Error()
	case pending:
		return false, "a change is pending its reboot and report"
	case emcon:
		return false, "silenced (radios off): the trial could not join the mesh"
	}
	return true, "ok"
}

// RootHandler serves helper-root.sock (§9): only {1: "ota-gate"}; anything else closes the connection (nil, N38).
func (n *Node) RootHandler() func(cbor.Map) cbor.Map {
	return func(m cbor.Map) cbor.Map {
		if len(m) != 1 {
			return nil
		}
		v, _ := m.Get(1)
		if s, _ := v.(string); s != "ota-gate" {
			return nil
		}
		ok, why := n.OTAGate()
		return cbor.M(1, ok, 2, why)
	}
}

// maintStatus: status keys 12 (maintenance mode) and 13 (last_maint), owner only (§8).
func (n *Node) maintStatus(a *rstore.Auth) cbor.Map {
	n.maintMu.Lock()
	st, expired := n.maintCur()
	n.maintMu.Unlock()
	mm := cbor.M(1, false)
	if src := n.gateR.Load(); st != nil && !expired && src != nil {
		mm = cbor.M(1, true, 2, st.LastOTA+maintIdle-src.Uptime(), 3, st.Signer)
	}
	out := cbor.Map{{K: uint64(12), V: mm}}
	if lm := a.LastMaint; lm != nil {
		sh := lm.SignerHash
		if sh == nil {
			sh = []byte{}
		}
		out = append(out, cbor.Entry{K: uint64(13), V: cbor.M(1, lm.Event, 2, lm.How, 3, sh)})
	}
	return out
}

// updMaintEnded: G3 — the end of maintenance mode drops the upload window and stops an update not applied yet (the
// worker gets its cancel; send only, never wait: §3.7.4 lock order). After its apply it is left alone (it reboots).
// Caller holds n.mu.
func (n *Node) updMaintEnded() {
	u := n.upd
	if u == nil || u.fs == nil {
		return
	}
	u.updMu.Lock()
	defer u.updMu.Unlock()
	u.window = nil
	p := u.pend
	if p == nil {
		return
	}
	if ul := u.readUL(); ul != nil && ul.ApplyBootID == u.sys.BootID() && bytes.Equal(ul.Sha, p.R.SumsSha) {
		return
	}
	if u.working && u.cancel != nil {
		close(u.cancel)
		u.cancel = nil
	}
	u.pend = nil
	n.Log("update: maintenance mode ended — the pending update dropped")
}
