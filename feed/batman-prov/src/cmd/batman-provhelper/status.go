package main

// status.get's sources (docs/design/254-p3-impl.md §3.4): `halow-status json` and `batman-config-save --check`, run
// in the background by node's status cache (never on a request path).

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"syscall"
	"time"

	"batman-prov/node"
	"batman-prov/provstore"
)

const halowStatusTimeout = 20 * time.Second // 04 (wsl.22): ~0.5 s

func halowStatusJSON() ([]byte, error) {
	rc, out := provstore.Exec(halowStatusTimeout, cleanEnv, nil, "halow-status", "json")
	if rc != 0 {
		return nil, fmt.Errorf("halow-status json: rc %d", rc)
	}
	return []byte(out), nil
}

const regdbPath = "/usr/share/morse-regdb/channels.csv" // the table halow-setkey and netifd use

// readSettings: settings.get's source (§3.3) — uci values, and the regdb for the bandwidth (read per refresh, not per
// request). uci prints nothing for a missing option: the cache then omits that key.
func readSettings() (node.Settings, error) {
	s := node.Settings{
		Hostname: uciGet("system.@system[0].hostname"),
		Country:  uciGet("wireless.radio1.country"),
		Channel:  uciGet("wireless.radio1.channel"),
		SSID:     uciGet("wireless.default_radio0.ssid"),
	}
	if b, err := os.ReadFile(regdbPath); err == nil {
		s.RegdbBW = node.RegdbLookup(string(b))
	}
	return s, nil
}

// uciStaged: packages with staged (uncommitted) uci changes — what makes a settings.set answer E_BUSY (design D-12)
func uciStaged() []string { return uciStagedIn("/tmp/.uci") }

// uciStagedIn: the save dir must be root's 0700 directory (not a symlink); anything else is not trusted and counts as
// staged (settings.set answers E_BUSY), never read — a decision input in a world-writable path is owner-checked (#280)
var uciOwner uint32 = 0 // root; tests use their own uid

func uciStagedIn(dir string) []string {
	fi, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // uci makes the save dir on the first change: none = nothing staged
	}
	if err != nil {
		return []string{"uci-savedir-untrusted"} // cannot look: fail-closed (SL-2 §6.1)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || fi.Mode().Perm() != 0o700 || !ok || st.Uid != uciOwner {
		return []string{"uci-savedir-untrusted"}
	}
	es, err := os.ReadDir(dir)
	if err != nil {
		return []string{"uci-savedir-untrusted"}
	}
	var out []string
	for _, e := range es {
		fi, err := e.Info()
		if err != nil {
			return []string{"uci-savedir-untrusted"}
		}
		// uci commit truncates a delta to 0 bytes and leaves it (delta.c:341-342): 0 bytes = nothing staged
		if fi.Mode().IsRegular() && fi.Size() > 0 {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}
