// Package cmd_test keeps the rig-only code out of what ships (255-608b-impl.md §2.8 "出貨閘門", §9 PR D2).
package cmd_test

import (
	"os/exec"
	"strings"
	"testing"
)

func deps(t *testing.T, tags string, pkgs ...string) map[string]bool {
	t.Helper()
	args := []string{"list", "-deps"}
	if tags != "" {
		args = append(args, "-tags", tags)
	}
	out, err := exec.Command("go", append(args, pkgs...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("go %v: %v\n%s", args, err, out)
	}
	m := map[string]bool{}
	for _, l := range strings.Fields(string(out)) {
		m[l] = true
	}
	if !m["batman-prov/proto"] {
		t.Fatalf("go list -deps %v does not even list batman-prov/proto: the check would pass on nothing\n%s", pkgs, out)
	}
	return m
}

// The two shipped binaries never link the experiment commands (se608/lab) or the fake chip, under any tag set. The
// chip driver itself is linked only into a chip build (-tags prov_se, docs/design/255-chip-backend.md §3.6): a file
// image carries no chip code at all.
func TestShippedBinariesDoNotLinkRigCode(t *testing.T) {
	shipped := []string{"batman-prov/cmd/batman-provhelper", "batman-prov/cmd/batman-provd"}
	for _, tags := range []string{"", "prov_test", "prov_se", "prov_se,prov_test"} {
		d := deps(t, tags, shipped...)
		banned := []string{"batman-prov/se608/lab", "batman-prov/se608/fakechip"}
		if !strings.Contains(tags, "prov_se") {
			// the driver and the chip certificate's parser are a chip image's only
			banned = append(banned, "batman-prov/se608", "batman-prov/secert")
		}
		for _, b := range banned {
			if d[b] {
				t.Errorf("tags %q: a shipped binary links %s", tags, b)
			}
		}
	}
	// control for the chip build: the helper does link the driver there, and provd still does not
	if d := deps(t, "prov_se", "batman-prov/cmd/batman-provhelper"); !d["batman-prov/se608"] || !d["batman-prov/secert"] {
		t.Error("tags prov_se: the helper does not link batman-prov/se608 and batman-prov/secert (the chip backend is not wired in)")
	}
	if d := deps(t, "prov_se", "batman-prov/cmd/batman-provd"); d["batman-prov/se608"] || d["batman-prov/secert"] {
		t.Error("tags prov_se: provd links chip code (only the helper may talk to the chip)")
	}
	// control: the same listing does see the packages where they are linked
	d := deps(t, "", "batman-prov/cmd/se-lab")
	for _, want := range []string{"batman-prov/se608/lab", "batman-prov/se608"} {
		if !d[want] {
			t.Fatalf("control: se-lab's dependencies do not list %s", want)
		}
	}
	if d["batman-prov/se608/fakechip"] {
		t.Error("se-lab itself links the fake chip (only its tests may)")
	}
}
