package boot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"batman-prov/provstore"
)

// #255 design §9 (security re-review r3 A MAJOR): the reconcile writes prov-state field 3 only when it owns it (the
// settled verdict is f7). Otherwise the line is rewritten with field 3 kept — never from this boot's reconcile — and
// is not created when there is none.
func TestWriteProvStateFieldThreeOwner(t *testing.T) {
	env := func(st string, owns bool) Env {
		return Env{P: provstore.Paths{State: st}, BootID: func() string { return "thisboot" }, Log: func(string, ...any) {},
			MeshKey: func() string { return "" }, OwnsLastKnown: func() bool { return owns }}
	}
	read := func(st string) []string {
		b, _ := os.ReadFile(filepath.Join(st, "prov-state"))
		return strings.Fields(string(b))
	}
	st := t.TempDir()
	os.WriteFile(filepath.Join(st, "prov-state"), []byte("0ld helper claimed claimed - today\n"), 0o600)
	writeProvState(env(st, false), Result{Verdict: "unclaimed"})
	if f := read(st); len(f) != 6 || f[0] != "thisboot" || f[2] != "claimed" || f[3] != "unclaimed" {
		t.Fatalf("not the owner: %v, want field 3 kept (claimed), field 4 this boot's", f)
	}
	writeProvState(env(st, true), Result{Verdict: "unclaimed"})
	if f := read(st); len(f) != 6 || f[2] != "unclaimed" {
		t.Fatalf("owner (f7): %v, want field 3 = the reconcile's", f)
	}
	empty := t.TempDir()
	writeProvState(env(empty, false), Result{Verdict: "claimed"})
	if _, err := os.Stat(filepath.Join(empty, "prov-state")); !os.IsNotExist(err) {
		t.Fatalf("not the owner created a prov-state (%v)", err)
	}
	for _, bad := range []string{"", "a b c\n", "a helper claimed claimed - today\nextra\n", "a helper claimed claimed - today"} {
		os.WriteFile(filepath.Join(empty, "prov-state"), []byte(bad), 0o600)
		if _, ok := KeptLastKnown(filepath.Join(empty, "prov-state")); ok {
			t.Fatalf("KeptLastKnown accepted %q", bad)
		}
	}
}
