package ckeys

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"batman-prov/rstore"
)

// LoadRom reads what the image says about itself from the read-only rom (romRoot is "/rom" on the node): bench iff
// etc/batman-build has the line BATMAN_BENCH_TRUST=T (the stamp release-key-254 already checks); a bench rom's lab
// keys are usr/share/batman/lab-authorized-keys. Any bad line drops every lab key (fail closed) and is returned as an
// error for the log; so is a bench rom without the file (its node would accept no key while not valid).
func LoadRom(romRoot string) (Rom, error) {
	b, _ := os.ReadFile(filepath.Join(romRoot, "etc/batman-build"))
	bench := false
	for _, l := range strings.Split(string(b), "\n") {
		if l == "BATMAN_BENCH_TRUST=T" {
			bench = true
		}
	}
	if !bench {
		return Rom{}, nil
	}
	kb, err := os.ReadFile(filepath.Join(romRoot, "usr/share/batman/lab-authorized-keys"))
	if err != nil {
		return Rom{Bench: true}, fmt.Errorf("ckeys: bench rom without lab keys: %w", err)
	}
	var keys []string
	for _, l := range strings.Split(strings.TrimSuffix(string(kb), "\n"), "\n") {
		if l == "" {
			continue
		}
		if !rstore.ValidSSHLine(l) {
			return Rom{Bench: true}, errors.New("ckeys: bench lab keys file has a line that is not a plain public key: none used")
		}
		keys = append(keys, l)
	}
	if len(keys) == 0 {
		return Rom{Bench: true}, errors.New("ckeys: bench lab keys file is empty")
	}
	return Rom{Bench: true, LabKeys: keys}, nil
}
