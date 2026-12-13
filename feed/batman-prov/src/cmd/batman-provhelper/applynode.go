package main

// The runtime apply on the node (#255, docs/design/255-radio-owner-design-v3.md §5.2): the real steps behind
// converge.Runtime and applierDeps — every command with its own time limit — and their wiring into the node.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"batman-prov/ckeys"
	"batman-prov/converge"
	"batman-prov/node"
	"batman-prov/provstore"
	"batman-prov/rstore"
	"batman-prov/rwrite"
	"batman-prov/stage2"
)

const (
	applySettleFor  = 20 * time.Second // A2
	applyStage1For  = 8 * time.Second  // A5
	applyRadioFor   = 30 * time.Second // A8
	applyExecFor    = 10 * time.Second // one read of the node's state
	applySvcExecFor = 20 * time.Second // A10: one init script
	applySvcFor     = 60 * time.Second // A10: the whole step
)

// liveIdentity is what a chip image's key store offers (keystore.SE.LiveID); a file image has no such thing.
type liveIdentity interface {
	LiveID() (string, error)
}

// runT runs one command with a time limit and the helper's clean environment; rc 0 = nil.
func runT(limit time.Duration, name string, args ...string) (string, error) {
	rc, out := provstore.Exec(limit, cleanEnv, nil, name, args...)
	if rc != 0 {
		return out, fmt.Errorf("%s: rc %d", filepath.Base(name), rc)
	}
	return out, nil
}

// nodeKernPhys lists every wireless phy of the kernel (from sysRoot, / on the node): the netifd radio whose path is
// the phy's device (netifd's own rule; "" = none) and the phy's network devices that are UP. Anything that cannot be
// read is an error: this is what "the radio is off" is decided from.
func nodeKernPhys(sysRoot string, st map[string]*radioStatus) ([]kernPhy, error) {
	// Glob gives no error for a directory it cannot read: a sysfs that is not there must not read as "no radio up"
	// (code review MINOR-2). No ieee80211 class at all = no wireless driver loaded = no phy.
	if _, err := os.ReadDir(filepath.Join(sysRoot, "sys/class/net")); err != nil {
		return nil, err
	}
	if _, err := os.ReadDir(filepath.Join(sysRoot, "sys/class/ieee80211")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	phys, err := filepath.Glob(filepath.Join(sysRoot, "sys/class/ieee80211/*"))
	if err != nil {
		return nil, err
	}
	nets, err := filepath.Glob(filepath.Join(sysRoot, "sys/class/net/*"))
	if err != nil {
		return nil, err
	}
	var out []kernPhy
	for _, p := range phys {
		dev, err := filepath.EvalSymlinks(filepath.Join(p, "device"))
		if err != nil {
			return nil, err
		}
		k := kernPhy{Name: filepath.Base(p)}
		for name, r := range st {
			if r.Config.Path != "" && strings.HasSuffix(filepath.ToSlash(dev), "/"+r.Config.Path) {
				if k.Radio != "" {
					return nil, fmt.Errorf("%s is the device of two radios", k.Name)
				}
				k.Radio = name
			}
		}
		for _, n := range nets {
			l, err := filepath.EvalSymlinks(filepath.Join(n, "phy80211"))
			if err != nil {
				// not a wireless device; ENOTDIR: a plain file of a driver (bonding_masters), not a device at all
				if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
					continue
				}
				return nil, err
			}
			if filepath.Base(l) != k.Name {
				continue
			}
			b, err := os.ReadFile(filepath.Join(n, "flags"))
			if err != nil {
				return nil, err
			}
			if _, perr := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(string(b)), "0x"), 16, 32); perr != nil {
				return nil, fmt.Errorf("%s: flags %q: %v", filepath.Base(n), strings.TrimSpace(string(b)), perr)
			}
			if linkFlagsUp(string(b)) {
				k.UpDevs = append(k.UpDevs, filepath.Base(n))
			}
		}
		out = append(out, k)
	}
	return out, nil
}

// phyDevs: the phy of a radio and every network device of it (for the generated config names).
func phyDevs(radio string) (phy string, devs []string, err error) {
	st, err := nodeWirelessStatus()
	if err != nil {
		return "", nil, err
	}
	if st[radio] == nil {
		return "", nil, fmt.Errorf("%s: netifd does not list it", radio)
	}
	phys, err := nodeKernPhys("/", st)
	if err != nil {
		return "", nil, err
	}
	for _, p := range phys {
		if p.Radio != radio {
			continue
		}
		nets, err := filepath.Glob("/sys/class/net/*")
		if err != nil {
			return "", nil, err
		}
		for _, n := range nets {
			if l, err := filepath.EvalSymlinks(filepath.Join(n, "phy80211")); err == nil && filepath.Base(l) == p.Name {
				devs = append(devs, filepath.Base(n))
			}
		}
		return p.Name, devs, nil
	}
	return "", nil, fmt.Errorf("%s: no phy in the kernel", radio)
}

func nodeWirelessStatus() (map[string]*radioStatus, error) {
	out, err := runT(applyExecFor, "/bin/ubus", "call", "network.wireless", "status")
	if err != nil {
		return nil, err
	}
	return parseWirelessStatus([]byte(out))
}

// nodeRadioSys is the node.
func nodeRadioSys() radioSys {
	return radioSys{
		status: nodeWirelessStatus,
		reload: func() error { _, err := runT(applyRadioFor, "/bin/ubus", "call", "network", "reload"); return err },
		wifiUp: func(r string) error { _, err := runT(applyRadioFor, "/sbin/wifi", "up", r); return err },
		// #463 (design v3 §5.5): dnsmasq takes the new phone range; the kernel's addresses are the applied truth
		dhcpReload: func() error { _, err := runT(applyRadioFor, "/etc/init.d/dnsmasq", "reload"); return err },
		kernAddr: func() ([]string, error) {
			out, err := runT(applyExecFor, "/sbin/ip", "-4", "-o", "addr", "show", "dev", "br-ahwlan")
			if err != nil {
				return nil, err
			}
			return parseKernAddr(out)
		},
		apKick: nodeAPKick, // #463 trace L2
		log:    logf,
		ifSSID: func(dev string) (string, error) {
			out, err := runT(applyExecFor, "/usr/sbin/iw", "dev", dev, "info")
			return iwSSID(out), err
		},
		meshUp: func() bool {
			_, err := runT(applyExecFor, "/bin/sh", "-c", ". /usr/lib/batman/meshjoin.sh && meshjoin_radio_up")
			return err == nil
		},
		hardif: func(dev string) bool {
			out, err := runT(applyExecFor, "/usr/sbin/batctl", "if")
			return err == nil && batctlHasIf(out, dev)
		},
		confHash: func(r string) (string, error) {
			phy, devs, err := phyDevs(r)
			if err != nil {
				return "", err
			}
			return radioConfHash(phy, devs)
		},
		kernPhys: func() ([]kernPhy, error) {
			st, err := nodeWirelessStatus()
			if err != nil {
				return nil, err
			}
			return nodeKernPhys("/", st)
		},
		radioDown: func(r string) error {
			arg, _ := json.Marshal(map[string]string{"device": r})
			_, err := runT(applyRadioFor, "/bin/ubus", "call", "network.wireless", "down", string(arg))
			return err
		},
		linkDown: func(r, dev string) error {
			if _, err := runT(applyExecFor, "/sbin/ip", "link", "set", "dev", dev, "down"); err != nil {
				return err
			}
			if t, _, _ := ckeys.NodeUCI.Get("wireless." + r + ".type"); t == "morse" { // Q8: the HaLow driver needs the delete
				runT(applyExecFor, "/usr/sbin/iw", "dev", dev, "del")
			}
			return nil
		},
		sleep: time.Sleep,
		now:   time.Now,
	}
}

// radioConfHash: one hash over the generated hostapd / supplicant configs of a phy and of its devices. "" = none of
// them exists; a file that is there and cannot be read is an error (never "it changed").
func radioConfHash(phy string, devs []string) (string, error) {
	var parts []string
	names := []string{"hostapd-" + phy + ".conf", "hostapd_s1g-" + phy + ".conf"}
	for _, d := range devs {
		names = append(names, "wpa_supplicant-"+d+".conf", "wpa_supplicant_s1g-"+d+".conf")
	}
	for _, n := range names {
		h, err := fileSHA256(filepath.Join(genConfDir, n))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		parts = append(parts, n+":"+h)
	}
	return strings.Join(parts, " "), nil
}

// applyRun is what the steps of one apply hand each other.
type applyRun struct {
	mu         sync.Mutex
	liveID     string
	shaBefore  string
	confBefore map[string]string
	changed    []string
	radioEnd   int // uptime (s) when the radio step ended
}

// nodeApply builds the applier's dependencies on the node. lk is the Store's own helper.flock.
func nodeApply(n *node.Node, st *rwrite.Store, lk *helperLock, rundir string, rom ckeys.Rom, ks any) applierDeps {
	rs := nodeRadioSys()
	wirelessSHA := func() (string, error) { return fileSHA256(wirelessFile) }
	run := &applyRun{} // this apply's own: nodeApply is called once per applier (wireR)
	keys := nodeKeys(rundir)
	keys.onChanged = func(c []string) { run.mu.Lock(); run.changed = append([]string(nil), c...); run.mu.Unlock() }
	env := converge.Env{
		RunDir: rundir, BootID: bootID,
		Mount: converge.MountP5(converge.P5Dev),
		Unmount: func(dir string) error { // as p5Mount.unmount: EBUSY for a moment after the child, then detach
			var err error
			for i := 0; i < unmountTries; i++ {
				if err = syscall.Unmount(dir, 0); err == nil || !errors.Is(err, syscall.EBUSY) {
					return err
				}
				time.Sleep(unmountPause)
			}
			return syscall.Unmount(dir, syscall.MNT_DETACH)
		},
		Stage1:       converge.RuntimeStage1(helperBin, func() string { run.mu.Lock(); defer run.mu.Unlock(); return run.liveID }),
		Keys:         keys.apply,
		Log:          logf,
		Timeout:      applyStage1For,
		Verify:       verifyWithLog(rundir, logf),
		WirelessHash: wirelessSHA,
	}
	staged := func() error { return uciSaveDirClean(uciSaveDir) }
	rt := func(op []byte, extend func() bool) converge.Runtime {
		return converge.Runtime{
			Op: op,
			Settle: func() error {
				if err := radioSettle(rs, applySettleFor); err != nil {
					return err
				}
				sha, err := wirelessSHA()
				if err != nil {
					return err
				}
				st, err := rs.status()
				if err != nil {
					return err
				}
				conf := map[string]string{}
				for name := range st {
					if h, err := rs.confHash(name); err == nil {
						conf[name] = h
					} else {
						conf[name] = "unread: " + err.Error() // equals no later hash: "changed" is then never proven by it
					}
				}
				run.mu.Lock()
				run.shaBefore, run.confBefore = sha, conf
				run.mu.Unlock()
				return nil
			},
			Identity: func() error {
				li, ok := ks.(liveIdentity)
				if !ok {
					return nil // a file image: the live identity is R's own node_id, read by the child
				}
				id, err := li.LiveID()
				if err != nil {
					return err
				}
				run.mu.Lock()
				run.liveID = id
				run.mu.Unlock()
				return nil
			},
			Lock:      lk.lock,
			Staged:    staged,
			LockFiles: func() error { return lockAccessFiles(rom, ckeys.Node.ApplyAccess) },
			Radio: func() error {
				a, c, err := rstore.LoadWork(filepath.Join(rundir, converge.WorkDir))
				if err != nil {
					return err
				}
				d, err := ckeys.Compute(rstore.Valid, a, c, rom)
				if err != nil {
					return err
				}
				sha, err := wirelessSHA()
				if err != nil {
					return err
				}
				status, err := rs.status()
				if err != nil {
					return err
				}
				run.mu.Lock()
				ssid := ""
				if d.AP != nil {
					ssid = d.AP.SSID
				}
				in := radioPlanIn{Status: status, WantAP: d.AP != nil && !d.RadioOff, WantMesh: d.Mesh != nil && !d.RadioOff,
					APSSID:    ssid,
					ShaBefore: run.shaBefore, ShaNow: sha, Changed: run.changed, ConfBefore: run.confBefore,
					Get: func(k string) (string, bool) { v, ok, err := ckeys.NodeUCI.Get(k); return v, ok && err == nil }}
				run.mu.Unlock()
				p, err := buildRadioPlan(in)
				if err != nil {
					return err
				}
				if p.NetChanged && d.Cont != nil && ckeys.AddrOK(d.Cont.Addr) {
					p.WantAddr = d.Cont.Addr.IPAddr // #463: the step passes only when the kernel has R's address
				}
				logf("apply: radio step: reload %v, enabled [%s], AP %v, mesh %v", p.FileChanged, strings.Join(p.Enabled, " "),
					p.APRadio != "", p.MeshRadio != "")
				err = radioStep(rs, p, applyRadioFor)
				run.mu.Lock()
				run.radioEnd = uptime()
				run.mu.Unlock()
				return err
			},
			Extend: extend,
		}
	}
	return applierDeps{
		verdict:   func() string { c, _ := converge.ReadVerdict(rundir, bootID()); return c },
		apply:     func(op []byte, extend func() bool) converge.Outcome { return converge.Apply(env, rt(op, extend)) },
		extend:    st.Extend,
		rebootNow: st.RebootNow,
		report:    st.Report,
		services:  func(v0 string) { applyServicesStep(rundir, v0) },
		judge: func(kind string) string {
			run.mu.Lock()
			since := run.radioEnd
			run.mu.Unlock()
			return applyJudgeOnce(st, rundir, kind, since)
		},
		refresh: n.RereadCaches,
		done:    n.ApplyDone,
		sleep:   time.Sleep,
		now:     time.Now,
		rundir:  rundir,
		boot:    bootID(),
		log:     logf,
	}
}

// applyJudgeOnce is one round of A11: the boot's ok condition (sl3Judge), with "the generation this boot applied is
// HEAD" read as "the working copy holds this change as pending" (an Audit or a close may have moved HEAD since), and
// JOINED counted only when joinwatch said it after the radio step ended.
func applyJudgeOnce(st *rwrite.Store, rundir, kind string, radioEnd int) string {
	code, _ := converge.ReadSettled(rundir, bootID())
	var op []byte
	if a, _ := st.Effective(); a != nil && a.LastOp != nil {
		op = a.LastOp.Op
	}
	werr := converge.HoldsOp(filepath.Join(rundir, converge.WorkDir), op)
	f := bootFacts{joined: joinedSince(rundir, radioEnd)}
	switch kind {
	case "claim":
		f.servicesOK = servicesUpT()
	default:
		if a, _ := st.Effective(); a != nil {
			if rec, err := provstore.Decode(a.Record); err == nil {
				f.member = rec.State == provstore.Member
				f.silent = a.EMCON
			}
		}
		_, merr := runT(applyExecFor, "/bin/sh", "-c", ". /usr/lib/batman/meshjoin.sh && meshjoin_radio_up")
		f.meshUp = merr == nil
		out, err := runT(applyExecFor, "/bin/ubus", "call", "network.wireless", "status")
		f.radiosUp = err == nil && radiosUp([]byte(out))
	}
	return sl3Judge(kind, code, 1, 1, werr, f)
}

// joinedSince: joinwatch's state is "JOINED <uptime> …" with an uptime not before since.
func joinedSince(rundir string, since int) bool {
	b, err := os.ReadFile(filepath.Join(rundir, "joinwatch.state"))
	if err != nil {
		return false
	}
	f := strings.Fields(string(b))
	if len(f) < 2 || f[0] != "JOINED" {
		return false
	}
	at, err := strconv.ParseFloat(f[1], 64)
	return err == nil && int(at) >= since
}

// applyServicesStep is A10, in the boot's order: the gated services that are not payload guardians follow the gate;
// after a claim (V0 f1) firstload runs detached, as rcS would have run it; then the payload guardians. Each init
// script has its own limit and the whole step has one; a script that hangs is killed and the rest goes on.
func applyServicesStep(rundir, v0 string) {
	end := time.Now().Add(applySvcFor)
	run := func(name, action string) {
		if !time.Now().Before(end) {
			logf("apply: services: out of time, %s %s not done", action, name)
			return
		}
		_, err := runT(applySvcExecFor, "/etc/init.d/"+name, action)
		logf("apply: %s %s (%v)", action, name, err)
	}
	enabled := func(n string) bool { m, _ := filepath.Glob("/etc/rc.d/S[0-9][0-9]" + n); return len(m) > 0 }
	var core, payload []string
	for _, n := range gatedServices() {
		if strings.HasPrefix(n, "batman-payload-") {
			payload = append(payload, n)
		} else {
			core = append(core, n)
		}
	}
	applyServices(core, gateAllowsT, enabled, run)
	if v0 == converge.F1 {
		// as rcS runs it: its boot() writes the latches and stops the guardians before it returns, and detaches the
		// loader itself — so the guardians below are started only where firstload does not start them
		if _, err := os.Stat(firstloadInit); err == nil {
			_, err := runT(applySvcExecFor, firstloadInit, "boot")
			logf("apply: firstload boot (%v)", err)
		}
	}
	applyServices(payload, gateAllowsT, enabled, run)
	for _, g := range stage2.GuardiansToStart("/", rundir, rstore.Valid, func(n string) bool {
		_, err := runT(applySvcExecFor, "/etc/init.d/"+n, "running")
		return err == nil
	}) {
		run(g, "start")
	}
}

// gateAllowsT is gateAllows with a time limit and the helper's clean environment (the applier's path).
func gateAllowsT(n string) bool {
	_, err := runT(applyExecFor, "/bin/sh", "-c", ". \"$1\" && batman_gate \"$2\"", "gate", gateScript, n)
	return err == nil
}

// servicesUpT is servicesUp with a time limit on every command (the applier asks once a second).
func servicesUpT() bool {
	for _, n := range gatedServices() {
		if !gateAllowsT(n) {
			continue
		}
		out, err := runT(applyExecFor, "/bin/ubus", "call", "service", "list", `{"name":"`+n+`"}`)
		if err != nil {
			return false
		}
		if cf, run := procdRunning([]byte(out), n); cf && !run {
			return false
		}
	}
	return true
}

// nodeRuntimeOK is H2: the helper can apply a change in this boot.
func nodeRuntimeOK(st *rwrite.Store) func() bool {
	return func() bool {
		if st.Degraded() {
			return false
		}
		if err := uciSaveDirClean(uciSaveDir); err != nil {
			logf("apply: not at runtime (%v): this change reboots", err)
			return false
		}
		return true
	}
}
