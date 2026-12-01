package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"batman-prov/rstore"
)

// N3 (trace §2 "身分讀不到"): on a file-identity node the live identity is R's own identity/node_id; when it cannot be
// read the node is not valid — stage 1 answers f5 identity-lost, never valid.
func TestFileNodeIDUnreadableIsIdentityLost(t *testing.T) {
	root := t.TempDir()
	if _, err := fileNodeID(root)(); err == nil {
		t.Fatal("fileNodeID with no identity/node_id: no error")
	}
	// a symlinked node_id is not read either (safe read)
	d := filepath.Join(root, "v2", "identity")
	stagedMust(t, os.MkdirAll(d, 0o700))
	stagedMust(t, os.WriteFile(filepath.Join(root, "elsewhere"), []byte("node-x\n"), 0o600))
	stagedMust(t, os.Symlink(filepath.Join(root, "elsewhere"), filepath.Join(d, "node_id")))
	if _, err := fileNodeID(root)(); err == nil {
		t.Fatal("fileNodeID followed a symlink")
	}
	v := rstore.Stage1(root, func() (string, error) { return fileNodeID(root)() })
	if v.Code == rstore.Valid {
		t.Fatalf("stage 1 gave valid with an unreadable identity: %+v", v)
	}
}

// N15 (trace §7 "秘密不進 argv、日誌" — the log half): what converge logs while applying and reading back the carried
// keys carries key names and counts only, never a secret value (testKeys holds a mesh key in R).
func TestConvergeLogsNoSecretValues(t *testing.T) {
	kc := &kcall{}
	k := testKeys(kc, nil, nil)
	if err := k.apply(rstore.Verdict{Code: rstore.Valid, Gen: 1}); err != nil {
		t.Fatal(err)
	}
	if len(kc.logs) == 0 {
		t.Fatal("nothing logged: nothing checked")
	}
	for _, l := range kc.logs {
		if strings.Contains(l, "SECRETmeshkey123") {
			t.Fatalf("a secret value in the converge log: %q", l)
		}
	}
}
