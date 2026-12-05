package main

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

// The advertisement's ManufacturerData is replaced, never merged: after a registration without the identifier
// (the node lost its owner: owner reset, #255) BlueZ must read an empty field. Negative control: setMfr that only
// adds the new keys to the old map (what godbus's prop.Properties.Set does) -> the old identifier is still there.
func TestAdvPropsFieldIsReplaced(t *testing.T) {
	a := &advProps{}
	mfrOf := func() map[uint16]dbus.Variant {
		all, e := a.GetAll(advIface)
		if e != nil {
			t.Fatalf("GetAll: %v", e)
		}
		m, ok := all["ManufacturerData"].Value().(map[uint16]dbus.Variant)
		if !ok {
			t.Fatalf("ManufacturerData is %T, want a{qv}", all["ManufacturerData"].Value())
		}
		return m
	}
	if n := len(mfrOf()); n != 0 {
		t.Fatalf("a new advertisement carries %d field(s), want none", n)
	}
	a.SetMfrForTest(map[uint16]dbus.Variant{0xffff: dbus.MakeVariant([]byte{1, 2, 3, 4, 5, 6})})
	if n := len(mfrOf()); n != 1 {
		t.Fatalf("with an identifier: %d field(s), want 1", n)
	}
	a.SetMfrForTest(map[uint16]dbus.Variant{})
	if n := len(mfrOf()); n != 0 {
		t.Fatalf("after a registration without the identifier the old one is still there (%d field)", n)
	}
	if got := mfrOf(); got == nil {
		t.Fatal("ManufacturerData must stay a (possibly empty) dictionary")
	}
	if s := dbus.SignatureOf(mfrOf()).String(); s != "a{qv}" {
		t.Fatalf("signature %s, want a{qv}", s)
	}
	if _, e := a.GetAll("org.example.Other"); e == nil {
		t.Fatal("another interface must be refused")
	}
	if v, e := a.Get(advIface, "Type"); e != nil || v.Value() != "peripheral" {
		t.Fatalf("Get Type = %v, %v", v, e)
	}
	if e := a.Set(advIface, "Type", dbus.MakeVariant("broadcast")); e == nil {
		t.Fatal("Set must be refused")
	}
}

func (a *advProps) SetMfrForTest(m map[uint16]dbus.Variant) { busAdv{nil, a}.SetMfr(m) }
