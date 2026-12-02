package provd

// SL-3 S7: the real helper of these tests holds its state in R (the v1 path that changed the overlay record and p5
// live is gone). A change commits R and schedules a reboot; rebootHelper is that reboot (a new boot id, the verdict
// valid), as on 47ee in S3 (claim -> reboot -> valid).

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"batman-prov/node"
	"batman-prov/rstore"
	"batman-prov/rwrite"
)

type rHelper struct {
	n            *node.Node
	root, rundir string
	mu           sync.Mutex
	boot         atomic.Uint64
	code         atomic.Value
}

var rHelpers sync.Map // *node.Node -> *rHelper (the last one made: lastRHelper)

var lastRHelper atomic.Pointer[rHelper]

func newRHelper(t *testing.T, n *node.Node, sys node.Sys, dir, rundir string) *rHelper {
	t.Helper()
	h := &rHelper{n: n, root: filepath.Join(dir, "p5r"), rundir: rundir}
	v2 := filepath.Join(h.root, "v2")
	os.MkdirAll(filepath.Join(v2, "identity"), 0o700)
	body := "batman-r 1\nfactory 0\n"
	s := sha256.Sum256([]byte(body))
	os.WriteFile(filepath.Join(v2, "HEAD"), []byte(body+"sum "+hex.EncodeToString(s[:])[:16]+"\n"), 0o600)
	h.code.Store("f1")
	n.R2Verdict = func() string { return h.code.Load().(string) }
	n.SetR(node.RSource{
		HostKeys: func() ([]rstore.HostKey, error) { // S8: the claim makes the node's host keys
			return []rstore.HostKey{{Name: "dropbear_ed25519_host_key", Data: []byte("test-host-key")}}, nil
		},
		Plan: func(*rstore.Auth, *rstore.Cfg) error { return nil },
		Seed: func() (*rstore.Cfg, []string, error) { return &rstore.Cfg{Country: "US", Channel: "28"}, nil, nil },
		Access: func(_ string, keys []string) error {
			if k, ok := sys.(interface{ SetAuthorizedKeys([]string) error }); ok {
				return k.SetAuthorizedKeys(keys)
			}
			return nil
		},
		EndRootSessions: func() (int, error) { return 0, nil },
		RadioDown:       func(bool) error { return nil },
	})
	h.open(t)
	rHelpers.Store(n, h)
	lastRHelper.Store(h)
	return h
}

func (h *rHelper) open(t *testing.T) {
	t.Helper()
	never := make(chan time.Time)
	st, err := rwrite.Open(rwrite.Env{
		Root: h.root, RunDir: h.rundir,
		Lock:       func() (func(), error) { h.mu.Lock(); return h.mu.Unlock, nil },
		MountRW:    func() (func(), error) { return func() {}, nil },
		BootID:     func() string { return fmt.Sprintf("5e7c1c9e-1f3a-4c55-9d8e-%012d", h.boot.Load()) },
		Trial:      func() bool { return false },
		OTAArmed:   func() bool { return false },
		ApplyClose: node.ApplyClose,
		Reboot:     func() error { return nil },
		After:      func(time.Duration) <-chan time.Time { return never },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Stop)
	h.n.SetRStore(st)
}

// rebootHelper: the reboot a commit scheduled happened — a new boot, a fresh RUNDIR file, the verdict valid.
func rebootHelper(t *testing.T) {
	t.Helper()
	h := lastRHelper.Load()
	if h == nil {
		t.Fatal("no real helper")
	}
	h.boot.Add(1)
	os.Remove(filepath.Join(h.rundir, "unpersisted.cbor"))
	h.code.Store("valid")
	h.open(t)
}
