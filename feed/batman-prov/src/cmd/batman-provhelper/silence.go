package main

// #255 radio silence (255-silence-design-v3 §3.1, §3.2, §5.3): the helper's side of the close.

import "errors"

// silenceOnAir: the node may still be transmitting — a wireless interface of the kernel is UP, or the kernel could
// not be read. Read from sysfs only (no ubus): when netifd does not answer is when the answer matters most. "An
// interface exists" is not "on air" (after wifi down the AP's device stays, down).
func silenceOnAir(sysRoot string) bool {
	phys, err := nodeKernPhys(sysRoot, nil)
	if err != nil {
		return true
	}
	for _, p := range phys {
		if len(p.UpDevs) > 0 {
			return true
		}
	}
	return false
}

// silenceLinksDown sets every wireless interface that is UP down — the read-back's second try. The radio of each phy
// comes from netifd when it answers (the HaLow driver needs the device deleted, which linkDown decides by radio);
// else the kernel alone is read and the link is only set down.
func silenceLinksDown(sys radioSys, sysRoot string) error {
	phys, err := sys.kernPhys()
	if err != nil {
		if phys, err = nodeKernPhys(sysRoot, nil); err != nil {
			return err
		}
	}
	var errs []error
	for _, p := range phys {
		for _, d := range p.UpDevs {
			if !reIfName.MatchString(d) {
				continue
			}
			errs = append(errs, sys.linkDown(p.Radio, d))
		}
	}
	return errors.Join(errs...)
}

// silenceRedoAtStart is §5.3's one rule: at helper start the close is done again when the node should be silent, this
// boot's verdict is valid, and a radio is — or may be — up. A node that booted silenced has its radios disabled and is
// left alone; f5 is left alone (joinwatch's rescue reboot must not be switched off by a closed flag).
//
// degraded (I9: unpersisted.cbor was broken, this boot only silences): the close is done whether or not a radio is up
// yet — this boot's uci does not have the radios disabled, so without the gate closed they would still come up.
func silenceRedoAtStart(want bool, verdict string, onAir, degraded bool) bool {
	return want && verdict == "valid" && (onAir || degraded)
}
