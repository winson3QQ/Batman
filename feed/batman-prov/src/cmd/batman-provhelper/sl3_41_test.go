package main

// Trace: #41 design v7 §10 (N1X: the claim apply/judge reads openmanetd's procd state), rows C9 and D8 of
// docs/design/41-trace.md — T41-12. When the dedicated tmpfs is not mounted, openmanetd cannot open its database,
// exits, and procd halts it after the respawn limit: the instance stays, with running=false. A claim on such a node
// must be reported as failed(services), not ok — what the owner sees in the App.
//
// The JSON shapes are captured from 45d7 (`ubus call service list`, read-only, 2026-12-17): openmanetd's running
// instance; haltedOMD is openmanetd halted after its respawn limit, captured by T41-5 on 45d7 (N1X).
//
// This pins existing behaviour (no product change in #41): it fails if procdRunning or the claim rule ever starts
// to accept a halted openmanetd.

import (
	"testing"

	"batman-prov/rstore"
)

const runningOMD = `{"openmanetd":{"instances":{"instance1":{"running":true,"pid":4357,` +
	`"command":["/usr/bin/openmanetd","--config","/etc/openmanetd/config.yml"],"term_timeout":5,` +
	`"respawn":{"threshold":3600,"timeout":5,"retry":5}}}}}`

// Captured on 45d7 (wsl.23, 2026-12-17) in N1X: mount refused, openmanetd halted after its respawn limit.
const haltedOMD = `{"openmanetd":{"instances":{"instance1":{"running":false,` +
	`"command":["/usr/bin/openmanetd","--config","/etc/openmanetd/config.yml"],"term_timeout":5,"exit_code":1,` +
	`"env":{"ALFRED.DATATYPES.ADDRESSRESERVATION":"false"}}}}}`

func TestClaimJudgeHaltedOpenmanetd41(t *testing.T) {
	for _, c := range []struct {
		name, js        string
		wantCf, wantRun bool
		want            string
	}{
		{"N1X: halted after the respawn limit", haltedOMD, true, false, "failed(services)"},
		{"N2: running (negative control)", runningOMD, true, true, "ok"},
	} {
		cf, run := procdRunning([]byte(c.js), "openmanetd")
		if cf != c.wantCf || run != c.wantRun {
			t.Errorf("%s: procdRunning = (%v, %v), want (%v, %v)", c.name, cf, run, c.wantCf, c.wantRun)
		}
		// servicesUp's rule (sl3.go:333): a configured service that does not run makes the claim not ok.
		f := bootFacts{servicesOK: !(cf && !run)}
		if got := sl3Judge("claim", rstore.Valid, 7, 7, nil, f); got != c.want {
			t.Errorf("%s: sl3Judge(claim) = %q, want %q", c.name, got, c.want)
		}
	}
}
