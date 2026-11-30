package stage2

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var reTenant = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// GuardiansToStart lists the payload guardians the S89 helper starts (design §6.2): /etc/init.d/batman-payload-<t>
// that is enabled (an /etc/rc.d/S??batman-payload-<t> link), not running, and has no firstload latch this boot
// (RUNDIR/batman-firstload-<t>.latch: firstload starts those after loading). Only for valid and f7, the verdicts the
// gate lets payloads run on; each start still goes through the gate (rc.common). root is "/" on the node.
func GuardiansToStart(root, rundir, code string, running func(name string) bool) []string {
	if code != "valid" && code != "f7" {
		return nil
	}
	inits, _ := filepath.Glob(filepath.Join(root, "etc/init.d", "batman-payload-*"))
	var out []string
	for _, p := range inits {
		name := filepath.Base(p)
		t := strings.TrimPrefix(name, "batman-payload-")
		if !reTenant.MatchString(t) {
			continue
		}
		if st, err := os.Lstat(p); err != nil || !st.Mode().IsRegular() {
			continue
		}
		if links, _ := filepath.Glob(filepath.Join(root, "etc/rc.d", "S[0-9][0-9]"+name)); len(links) == 0 {
			continue
		}
		if _, err := os.Lstat(filepath.Join(rundir, "batman-firstload-"+t+".latch")); err == nil {
			continue
		}
		if running(name) {
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
