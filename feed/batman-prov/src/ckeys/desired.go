// Package ckeys computes and applies the carried keys (docs/design/255-state-layout.md §6.3): the security settings
// in the slot overlay that are derived from R. converge is their final writer; this file is the pure part — which
// values each verdict gets.
package ckeys

import (
	"fmt"

	"batman-prov/provstore"
	"batman-prov/rstore"
)

// Wireless says how converge treats the wireless keys.
type Wireless int

const (
	Locked Wireless = iota // every non-sta interface off and without secrets (SL-2 §6.1 allowlist)
	FromR                  // valid: R's values
)

func (w Wireless) String() string { return [...]string{"locked", "from-r"}[w] }

// Rom is what the image itself says (not R): the bench rom accepts the lab keys while the node is not valid (§6.2).
type Rom struct {
	Bench   bool
	LabKeys []string
}

// Desired is every carried key for one verdict.
type Desired struct {
	// access (authoritative)
	Root             string   // root's /etc/shadow field
	SSHKeys          []string // /etc/dropbear/authorized_keys, exactly
	PasswordAuth     bool     // dropbear, every section
	RootPasswordAuth bool
	OMAuth           bool // openmanetd config.yml auth.enable
	OMTerminal       bool // terminal.enable
	OMSetup          bool // setup.enabled (setup.complete follows: true while setup is off)
	TTYLogin         bool // system.ttylogin=1 (rom constant, re-asserted)
	// wireless (authoritative)
	Wireless                  Wireless
	Mesh                      *rstore.Mesh // FromR and member only
	AP                        *rstore.AP   // FromR and claimed / member
	APKey                     string       // the AP password (auth, SL-3 §2); with AP only
	RadioOff                  bool         // operator radio off (EMCON)
	Country, TxPower, Channel string       // FromR only; Channel: a member's from auth.mesh, else cfg's (SL-3 §2)
	// continuity (valid only; the overlay-bootstrap rule is the applier's)
	Cont     *rstore.Cont
	HostKeys []rstore.HostKey
}

func locked(r Rom, w Wireless) Desired {
	return Desired{Root: "!", SSHKeys: append([]string(nil), labKeys(r)...), OMAuth: true, TTYLogin: true, Wireless: w}
}

func labKeys(r Rom) []string {
	if r.Bench {
		return r.LabKeys
	}
	return nil
}

// Compute gives the carried keys for verdict code. a and c (the RUNDIR working copy) are read only for valid.
func Compute(code string, a *rstore.Auth, c *rstore.Cfg, r Rom) (Desired, error) {
	switch code {
	case rstore.FactoryPending, "f1", rstore.F5:
		return locked(r, Locked), nil
	case rstore.Valid:
	default:
		return Desired{}, fmt.Errorf("ckeys: unknown verdict %q", code)
	}
	if a == nil || c == nil {
		return Desired{}, fmt.Errorf("ckeys: valid without the R working copy")
	}
	rec, err := provstore.Decode(a.Record)
	if err != nil {
		return Desired{}, fmt.Errorf("ckeys: record: %w", err)
	}
	if rec.State != provstore.Claimed && rec.State != provstore.Member {
		return Desired{}, fmt.Errorf("ckeys: valid generation with a %s record", rec.State)
	}
	d := Desired{
		Root: a.Root, SSHKeys: append([]string(nil), a.SSHKeys...),
		OMAuth: true, TTYLogin: true,
		Wireless: FromR, AP: c.AP, APKey: a.APKey, RadioOff: a.EMCON,
		Country: c.Country, TxPower: c.TxPower, Channel: c.Channel,
		Cont: a.Cont, HostKeys: a.HostKeys,
	}
	if rec.State == provstore.Member {
		d.Mesh = a.Mesh
		if a.Mesh != nil {
			d.Channel = a.Mesh.Channel
		}
	}
	return d, nil
}
