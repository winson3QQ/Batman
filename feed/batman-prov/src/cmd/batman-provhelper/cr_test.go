package main

import (
	"strings"
	"testing"

	"batman-prov/ckeys"
	"batman-prov/rstore"
)

// Code review #5: a failed read-back names the keys still to write (names only, never a value).
func TestVerifyNamesTheKeysLeft(t *testing.T) {
	kc := &kcall{}
	k := testKeys(kc, nil, nil)
	k.verifyUCI = func(d ckeys.Desired) (ckeys.UCIResult, error) {
		return ckeys.ApplyUCI(ckeys.DryUCI{Inner: &mapUCI{m: map[string]string{
			"wireless.@wifi-iface[0]": "wifi-iface", "wireless.@wifi-iface[0].mode": "ap",
			"wireless.@wifi-iface[0].device": "radio0", "wireless.radio0": "wifi-device",
			"wireless.@wifi-iface[0].key": "old-ap-secret-01",
		}}}, d)
	}
	k.verifyFiles = func(d ckeys.Desired) ([]string, error) { return nil, nil }
	err := k.verify(rstore.Verdict{Code: rstore.F5, Reason: "internal"})
	if err == nil || !strings.Contains(err.Error(), "wireless.@wifi-iface[0].key") {
		t.Fatalf("read-back error %v: want the key name", err)
	}
	if strings.Contains(err.Error(), "old-ap-secret-01") {
		t.Fatal("read-back error carries a secret value")
	}
}

type mapUCI struct{ m map[string]string }

func (u *mapUCI) Get(k string) (string, bool, error) { v, ok := u.m[k]; return v, ok, nil }
func (u *mapUCI) Batch(string) error                 { return nil }
