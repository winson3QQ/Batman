package node

import (
	"testing"

	"batman-prov/cbor"
)

// SL-2 re-freeze 2026-12-01 (design §6.1, r8 A M3; trace §8 N41): on a #255 helper the v1 wireless verbs never write
// the wireless — whatever the verdict, valid included: a change goes through R and a reboot (SL-3). They answer
// EState and nothing reaches halow-setkey (a pre-#255 helper keeps the v1 tests).
func TestSL2WirelessVerbsRefused(t *testing.T) {
	for _, verb := range []string{"net.apply", "network.leave", "settings.set"} {
		for _, code := range []string{"valid", "f1", "factory-pending", "f5"} {
			r, _ := memberRig(t)
			r.n.R2Verdict = func() string { return code }
			sk := len(r.sys.setkeys)
			c, _ := r.call(verb, cbor.M())
			if c != EState {
				t.Errorf("%s on %s: code %d, want EState", verb, code, c)
			}
			if len(r.sys.setkeys) != sk {
				t.Errorf("%s on %s reached halow-setkey", verb, code)
			}
		}
	}
}
