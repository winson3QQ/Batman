//go:build prov_se

package main

import (
	"time"

	"batman-prov/se608"
)

// chipBus is the I2C bus the 608B sits on (docs/design/255-608b-impl.md §2.2).
const chipBus = "/dev/i2c-1"

// liveID of a chip image: the chip's (docs/design/255-chip-backend.md §3.2). root is not used: nothing on the card
// is the identity.
func liveID(string) func() (string, error) {
	return chipNodeID(chipIDDeps{
		open: func() (se608.Bus, func(), error) {
			b, err := se608.OpenI2C(chipBus) // takes the chip lock, not blocking
			if err != nil {
				return nil, nil, err
			}
			return b, func() { _ = b.Close() }, nil
		},
		sleep: time.Sleep,
		after: time.After,
		fail:  seFailS11,
		log:   logf,
	})
}
