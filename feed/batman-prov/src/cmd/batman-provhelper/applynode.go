package main

// The runtime apply on the node (#255, docs/design/255-radio-owner-design-v3.md §5.2): the real steps behind
// converge.Runtime and applierDeps — every command with its own time limit — and their wiring into the node.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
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

// phyOfRadio: the kernel phy whose device is the radio's path (netifd's own rule).
func phyOfRadio(path string) string {
	if path == "" {
		return ""
	}
	phys, _ := filepath.Glob("/sys/class/ieee80211/*")
	for _, p := range phys {
		dev, err := filepath.EvalSymlinks(filepath.Join(p, "device"))
		if err == nil && strings.HasSuffix(dev, "/"+path) {
			return filepath.Base(p)
		}
	}
	return ""
}

// devsOfPhy: the network devices of a phy.
func devsOfPhy(phy string) []string {
	var out []string
	nets, _ := filepath.Glob("/sys/class/net/*")
	for _, n := range nets {
		if l, err := filepath.EvalSymlinks(filepath.Join(n, "phy80211")); err == nil && filepath.Base(l) == phy {
			out = append(out, filepath.Base(n))
		}
	}
	return out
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
	radioPath := func(radio string) (string, error) {
		st, err := nodeWirelessStatus()
		if err != nil {
			return "", err
		}
		if st[radio] == nil {
			return "", fmt.Errorf("%s: netifd does not list it", radio)
		}
		return st[radio].Config.Path, nil
	}
	return radioSys{
		status: nodeWirelessStatus,
		reload: func() error { _, err := runT(applyRadioFor, "/bin/ubus", "call", "network", "reload"); return err },
		wifiUp: func(r string) error { _, err := runT(applyRadioFor, "/sbin/wifi", "up", r); return err },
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
		confHash: func(r string) string {
			path, err := radioPath(r)
			if err != nil {
				return ""
			}
			return radioConfHash(phyOfRadio(path))
		},
		upDevs: func(r string) ([]string, error) {
			path, err := radioPath(r)
			if err != nil {
				return nil, err
			}
			phy := phyOfRadio(path)
			if phy == "" {
				return nil, nil // no phy: no interface of it can be up
			}
			var up []string
			for _, d := range devsOfPhy(phy) {
				b, err := os.ReadFile(filepath.Join("/sys/class/net", d, "flags"))
				if err != nil {
					return nil, err
				}
				if linkFlagsUp(string(b)) {
					up = append(up, d)
				}
			}
			return up, nil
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

// radioConfHash: one hash over the generated hostapd / supplicant configs of a phy and of its devices ("" = none).
func radioConfHash(phy string) string {
	if phy == "" {
		return ""
	}
	var parts []string
	names := []string{"hostapd-" + phy + ".conf", "hostapd_s1g-" + phy + ".conf"}
	for _, d := range devsOfPhy(phy) {
		names = append(names, "wpa_supplicant-"+d+".conf", "wpa_supplicant_s1g-"+d+".conf")
	}
	for _, n := range names {
		if h, err := fileSHA256(filepath.Join(genConfDir, n)); err == nil {
			parts = append(parts, n+":"+h)
		}
	}
	return strings.Join(parts, " ")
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
	var run *applyRun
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
					conf[name] = rs.confHash(name)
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
				in := radioPlanIn{Status: status, WantAP: d.AP != nil && !d.RadioOff, WantMesh: d.Mesh != nil && !d.RadioOff,
					ShaBefore: run.shaBefore, ShaNow: sha, Changed: run.changed, ConfBefore: run.confBefore,
					Get: func(k string) (string, bool) { v, ok, err := ckeys.NodeUCI.Get(k); return v, ok && err == nil }}
				run.mu.Unlock()
				p, err := buildRadioPlan(in)
				if err != nil {
					return err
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
		verdict: func() string { c, _ := converge.ReadVerdict(rundir, bootID()); return c },
		apply: func(op []byte, extend func() bool) converge.Outcome {
			run = &applyRun{}
			return converge.Apply(env, rt(op, extend))
		},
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
		f.servicesOK = servicesUp()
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
	applyServices(core, gateAllows, enabled, run)
	if v0 == converge.F1 {
		if _, err := os.Stat(firstloadInit); err == nil {
			c := exec.CommandContext(context.Background(), firstloadInit, "boot")
			c.Env = cleanEnv
			c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			if err := c.Start(); err != nil {
				logf("apply: firstload: %v", err)
			} else {
				go c.Wait()
			}
		}
	}
	applyServices(payload, gateAllows, enabled, run)
	for _, g := range stage2.GuardiansToStart("/", rundir, rstore.Valid, func(n string) bool {
		_, err := runT(applySvcExecFor, "/etc/init.d/"+n, "running")
		return err == nil
	}) {
		run(g, "start")
	}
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
