package ckeys

import (
	"errors"
	"fmt"

	"batman-prov/rstore"
)

// PlanUCI reads through Inner and drops every batch: the plan is computed in full, nothing is written and the script
// (it holds secrets) goes nowhere.
type PlanUCI struct{ Inner UCI }

func (p PlanUCI) Get(k string) (string, bool, error) { return p.Inner.Get(k) }
func (p PlanUCI) Batch(string) error                 { return nil }

// planOnly: nothing is written, so the carried address' step 2 (a read-back of step 1) is not part of a plan.
func (p PlanUCI) planOnly() {}

// Plan is SL-3 C4 (with I3): the boot plan S11 would make of the generation (a, c) — Compute, then the uci plan
// against u, without writing. An error = S11 would lock down on it; the change is not committed.
func Plan(a *rstore.Auth, c *rstore.Cfg, r Rom, u UCI) error {
	d, err := Compute(rstore.Valid, a, c, r)
	if err != nil {
		return err
	}
	_, err = ApplyUCI(PlanUCI{Inner: u}, d)
	return err
}

// ErrNoMeshRadio: the node has no mesh interface on a HaLow (morse) radio — no HaLow module, or its radio is not
// configured. It does not go away by itself; a claim refused for it carries reason 29 (219-protocol.cddl, #255).
var ErrNoMeshRadio = errors.New("ckeys: no mesh interface on a HaLow radio")

// MeshRadio names the HaLow radio the plan uses (the radio of the first mesh interface on a morse radio): the one a
// network/leave takes down at runtime (SL-3 §4). Named uci gets only.
func MeshRadio(u UCI) (string, error) {
	p := &uciPlan{u: u, cfgs: map[string]bool{}, bad: map[string]error{}}
	for _, s := range p.sections("wireless", "wifi-iface") {
		mode, _ := p.get(s + ".mode")
		dev, _ := p.get(s + ".device")
		if mode == "mesh" && reDev.MatchString(dev) && radioType(p, dev) == "morse" && len(p.bad) == 0 {
			return dev, nil
		}
	}
	if len(p.bad) > 0 {
		return "", p.badErr()
	}
	return "", ErrNoMeshRadio
}

// LiveNonMember reads the country and channel the node's HaLow radio runs now — the radio of the first mesh interface
// on a morse radio, the one the plan names — as the claim's first cfg (SL-3 §2). Named uci gets only.
func LiveNonMember(u UCI) (*rstore.Cfg, error) {
	p := &uciPlan{u: u, cfgs: map[string]bool{}, bad: map[string]error{}}
	for _, s := range p.sections("wireless", "wifi-iface") {
		mode, _ := p.get(s + ".mode")
		dev, _ := p.get(s + ".device")
		if mode != "mesh" || !reDev.MatchString(dev) || radioType(p, dev) != "morse" {
			continue
		}
		cc, _ := p.get("wireless." + dev + ".country")
		ch, _ := p.get("wireless." + dev + ".channel")
		if len(p.bad) > 0 {
			return nil, p.badErr()
		}
		if cc == "" || ch == "" {
			return nil, fmt.Errorf("ckeys: radio %s has no country or channel", dev)
		}
		return &rstore.Cfg{Country: cc, Channel: ch}, nil
	}
	if len(p.bad) > 0 {
		return nil, p.badErr()
	}
	return nil, ErrNoMeshRadio
}
