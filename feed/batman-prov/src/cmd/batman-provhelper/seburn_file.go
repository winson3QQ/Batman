//go:build !prov_se

package main

import (
	"fmt"
	"os"

	"batman-prov/provstore"
)

// seBurnMode: a file image has no chip code (docs/design/255-chip-backend.md §3.6).
func seBurnMode(provstore.Paths, []string) int {
	fmt.Fprintln(os.Stderr, "se-burn: not supported by this image (no chip backend)")
	return 2
}
