package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"batman-prov/provstore"
)

// p6 prov-state (SL-3 S7 D3; it was boot.Run's and 99zz's): "<boot_id> helper <last_known_state> <verdict> <members_n>
// <mesh_expect>". Fields 4 and 6 are this boot's, from R: autocommit's OTA gate reads them (mesh_expect: 0 = no mesh
// needed, today = autocommit's own rules, radio = a member, radio up required). Field 3 is #255 stage 2's witness of
// the state BEFORE this boot (design §9): this writer never owns it — the line is rewritten with field 3 kept, and
// never created (a line made now would be a witness made from this boot); SetLastKnown writes field 3 after a claim.

// provStateOf maps this boot's settled R verdict and R's record state to (verdict, mesh_expect).
func provStateOf(code, state string, meshKey func() string) (string, string) {
	switch {
	case code == "f1":
		return provstore.Unclaimed, "0"
	case code == "valid" && state == provstore.Member:
		return provstore.Member, "radio"
	case code == "valid" && state == provstore.Claimed:
		if meshKey() == placeholder {
			return provstore.Claimed, "0"
		}
		return provstore.Claimed, "today"
	}
	return fmt.Sprintf("unknown(%s)", code), "today" // fail-closed: autocommit's own rules
}

// keptLastKnown: field 3 of a well-formed prov-state line; ok=false when there is none (then nothing is written).
func keptLastKnown(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil || !strings.HasSuffix(string(b), "\n") || strings.Count(string(b), "\n") != 1 {
		return "", false
	}
	f := strings.Fields(string(b))
	if len(f) != 6 {
		return "", false
	}
	return f[2], true
}

// writeProvState rewrites the line with this boot's fields 4 and 6 (tmp + rename, 0600); no well-formed line = no write.
func writeProvState(stateDir, boot, verdict, me string) error {
	p := filepath.Join(stateDir, "prov-state")
	lks, ok := keptLastKnown(p)
	if !ok {
		return fmt.Errorf("prov-state: no well-formed line to keep field 3 of — not written (#255 §9)")
	}
	t := p + ".helper"
	if err := os.WriteFile(t, []byte(fmt.Sprintf("%s helper %s %s - %s\n", boot, lks, verdict, me)), 0o600); err != nil {
		return err
	}
	return os.Rename(t, p)
}
