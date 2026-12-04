package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"batman-prov/keystore"
	"batman-prov/rstore"
)

// identityFiles: what /v2/identity/file/ holds — keystore's files and their sha256 list. A chip image never reads or
// writes them; it only looks whether the directory is there (docs/design/255-chip-backend.md §3.1).
var identityFiles = append(append([]string(nil), keystore.Files...), "sha256")

// readNodeID: R's /v2/identity/node_id, "" when absent.
func readNodeID(root string) (string, error) {
	b, err := rstore.ReadFile(filepath.Join(root, "v2", "identity", "node_id"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// identityGate carries the helper's identity decision to the S89 verdict loop, the one writer of the verdict at run
// time (docs/design/255-chip-backend.md §3.3 "判定在執行期只有一個寫者"): the helper never calls SetVerdict itself.
// It raises the flag ("the card's node_id is not this chip's", an unclaimed card only) and says when it has decided;
// the loop applies the flag as f5 identity. A file image decides at once and never raises it.
type identityGate struct {
	mismatch atomic.Bool
	decided  chan struct{}
	once     sync.Once
}

func newIdentityGate() *identityGate { return &identityGate{decided: make(chan struct{})} }

func (g *identityGate) flag()         { g.mismatch.Store(true) }
func (g *identityGate) flagged() bool { return g.mismatch.Load() }
func (g *identityGate) done()         { g.once.Do(func() { close(g.decided) }) }

// wait blocks until the helper has decided and returns whether the flag is up.
func (g *identityGate) wait() bool { <-g.decided; return g.flagged() }
