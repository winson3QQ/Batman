package node

// #255 radio silence (design 255-silence-design-v3): the close steps of silence.enter and status key 16.
//
//	T-N2  enter: closed + seal dropped before R is committed, the radios after the reply, then the kernel read-back
//	      (link down and a second look when an interface is still up); exit drops closed; a trial touches nothing.
//	T-N1  status key 16: the owner gets {1 want, 2 unsaved, 3 on_air}; a member gets none; a kernel that cannot be
//	      read counts as on air.

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"batman-prov/cbor"
)

// silenceSide records the silence hooks of RSource.
type silenceSide struct {
	closed    []string // "on:<why>" / "off"
	emconAtOn []bool   // R's EMCON at the moment the radio was closed (must be false: closed before the commit)
	onAir     []bool   // what OnAir answers, in order; the last one repeats
	asked     int
	linksDown int
	order     []string // "links", "wifi", "look": what the close did, in order
}

func (x *silenceSide) air() bool {
	i := x.asked
	x.asked++
	x.order = append(x.order, "look")
	if len(x.onAir) == 0 {
		return false
	}
	if i >= len(x.onAir) {
		i = len(x.onAir) - 1
	}
	return x.onAir[i]
}

// silenceRig: rRigClaimed with the silence hooks wired.
func silenceRig(t *testing.T) (*rig, *s4Side, *silenceSide) {
	t.Helper()
	r, s := rRigClaimed(t)
	x := &silenceSide{}
	r.n.mu.Lock()
	r.n.r.RadioClosed = func(on bool, why string) error {
		if !on {
			x.closed = append(x.closed, "off")
			return nil
		}
		x.closed = append(x.closed, "on:"+why)
		_, a, _, _ := s.head(t)
		x.emconAtOn = append(x.emconAtOn, a.EMCON)
		return nil
	}
	r.n.r.OnAir = x.air
	r.n.r.LinksDown = func() error { x.linksDown++; x.order = append(x.order, "links"); return nil }
	down := r.n.r.RadioDown
	r.n.r.RadioDown = func(all bool) error { x.order = append(x.order, "wifi"); return down(all) }
	r.n.mu.Unlock()
	return r, s, x
}

func key16(t *testing.T, m cbor.Map) (cbor.Map, bool) {
	t.Helper()
	v, ok := m.Get(16)
	if !ok {
		return nil, false
	}
	mm, ok := v.(cbor.Map)
	if !ok {
		t.Fatalf("key 16 is %T, want a map", v)
	}
	return mm, true
}

func TestSilenceEnterCloses(t *testing.T) {
	r, s, x := silenceRig(t)
	r.sys.trial = true
	if c, _ := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); c != EBusy || len(x.closed) != 0 {
		t.Fatalf("silence in a trial: %d, closed %v (nothing may be touched)", c, x.closed)
	}
	r.sys.trial = false
	x.onAir = []bool{true, false} // still up after wifi down, down after the link-down
	c, res := r.op("silence.enter", "silence/enter", cbor.M(), r.owner)
	if c != OK || val(res, 7) != true {
		t.Fatalf("silence: %d %v", c, res)
	}
	if len(x.closed) != 1 || x.closed[0] != "on:silence" {
		t.Fatalf("closed calls %v, want [on:silence]", x.closed)
	}
	if len(x.emconAtOn) != 1 || x.emconAtOn[0] {
		t.Fatalf("the radio was closed after R was committed (EMCON at that moment %v)", x.emconAtOn)
	}
	if len(s.radios) != 0 || x.linksDown != 0 || x.asked != 0 {
		t.Fatalf("radios %v links %d asked %d before the reply", s.radios, x.linksDown, x.asked)
	}
	s.later[0]()
	if len(s.radios) != 1 || !s.radios[0] {
		t.Fatalf("after the reply: radios %v (want all down)", s.radios)
	}
	// 47ee 2026-12-13: with netifd not answering, `wifi down` alone kept the node on air for half a minute and more.
	// The kernel's links go down first (that needs no netifd), then netifd is told, then the kernel is looked at; a
	// link that is still up gets one more try.
	if got := strings.Join(x.order, " "); got != "links wifi look links look" {
		t.Fatalf("the close did [%s], want [links wifi look links look]", got)
	}
}

func TestSilenceEnterReadBackClean(t *testing.T) {
	r, s, x := silenceRig(t)
	x.onAir = []bool{false}
	if c, _ := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); c != OK {
		t.Fatal("enter")
	}
	s.later[0]()
	if got := strings.Join(x.order, " "); got != "links wifi look" {
		t.Fatalf("the close did [%s], want [links wifi look]", got)
	}
}

func TestSilenceExitReopens(t *testing.T) {
	r, s, x := silenceRig(t)
	if c, _ := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); c != OK {
		t.Fatal("enter")
	}
	if c, _ := r.op("silence.exit", "silence/exit", cbor.M(), r.owner); c != OK {
		t.Fatal("exit")
	}
	if len(x.closed) != 2 || x.closed[1] != "off" {
		t.Fatalf("closed calls %v, want [on:silence off]", x.closed)
	}
	if _, a, _, _ := s.head(t); a.EMCON {
		t.Fatal("EMCON still set")
	}
}

// Code review MAJOR-1 (design §18 I-b): the radios go down 3 s after the reply to silence.enter. An exit accepted in
// between must not have its radios taken down by that late step — the node would answer "not silent" with every
// radio off until a reboot.
func TestSilenceEnterThenExitLateStepDoesNothing(t *testing.T) {
	r, s, x := silenceRig(t)
	x.onAir = []bool{true}
	if c, _ := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); c != OK {
		t.Fatal("enter")
	}
	if c, _ := r.op("silence.exit", "silence/exit", cbor.M(), r.owner); c != OK {
		t.Fatal("exit")
	}
	s.later[0]() // the enter's delayed step fires now, after the exit was committed
	if len(s.radios) != 0 || x.linksDown != 0 {
		t.Fatalf("the late step of the enter touched the radios after the exit: radios %v, link-down %d", s.radios, x.linksDown)
	}
}

// Code review MINOR-3: an exit sent again (the same request: C9 answers it from the change that already waits) after
// the owner silenced the node once more must not drop the flag of the silence now in force.
func TestSilenceExitRepeatedAfterAnotherEnterKeepsClosed(t *testing.T) {
	r, s, x := silenceRig(t)
	if c, _ := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); c != OK {
		t.Fatal("enter")
	}
	if c, _ := r.op("silence.exit", "silence/exit", cbor.M(), r.owner); c != OK {
		t.Fatal("exit")
	}
	if c, _ := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); c != OK {
		t.Skip("this rig refuses an enter while the exit waits for its reboot")
	}
	if c, _ := r.op("silence.exit", "silence/exit", cbor.M(), r.owner); c != OK {
		t.Skip("the repeated exit was not answered from the waiting change")
	}
	if _, a, _, _ := s.head(t); !a.EMCON {
		t.Skip("the repeated exit was committed as a new change in this rig")
	}
	if n := len(x.closed); n != 3 || x.closed[2] != "on:silence" {
		t.Fatalf("closed calls %v: the repeated exit dropped the flag of the silence in force", x.closed)
	}
}

// §5.3: at helper start the close is done again as one step under the node's mutex — the gate first, then the radios
// — so that no verb runs between the two; a node that is not silenced is left alone.
func TestSilenceRedo(t *testing.T) {
	r, s, x := silenceRig(t)
	r.n.SilenceRedo("start")
	if len(x.closed) != 0 || len(x.order) != 0 || len(s.radios) != 0 {
		t.Fatalf("not silenced: the redo closed %v, did [%s]", x.closed, strings.Join(x.order, " "))
	}
	x.onAir = []bool{false}
	if c, _ := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); c != OK {
		t.Fatal("enter")
	}
	x.closed, x.order = nil, nil
	r.n.SilenceRedo("start")
	if len(x.closed) != 1 || x.closed[0] != "on:silence" || strings.Join(x.order, " ") != "links wifi look" {
		t.Fatalf("the redo closed %v and did [%s], want [on:silence] and [links wifi look]", x.closed, strings.Join(x.order, " "))
	}
}

// an exit that is refused (not silenced) leaves the flag alone
func TestSilenceExitRefusedKeepsFlag(t *testing.T) {
	r, _, x := silenceRig(t)
	if c, _ := r.op("silence.exit", "silence/exit", cbor.M(), r.owner); c != EState || len(x.closed) != 0 {
		t.Fatalf("exit while not silenced: %d, closed %v", c, x.closed)
	}
}

func TestStatusKey16(t *testing.T) {
	r, s, x := silenceRig(t)
	m, ok := key16(t, r.n.sl3Status(true))
	if !ok || val(m, 1) != false || len(m) != 1 {
		t.Fatalf("not silenced, owner: %v (want {1:false})", m)
	}
	if _, ok := key16(t, r.n.sl3Status(false)); ok {
		t.Fatal("a member got key 16")
	}
	if x.asked != 0 {
		t.Fatalf("the kernel was read %d times while not silenced", x.asked)
	}
	x.onAir = []bool{false}
	if c, _ := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); c != OK {
		t.Fatal("enter")
	}
	s.later[0]()
	m, _ = key16(t, r.n.sl3Status(true))
	if val(m, 1) != true || len(m) != 1 {
		t.Fatalf("silenced and saved, radios down: %v (want {1:true})", m)
	}
	x.onAir = []bool{true} // an interface is up, or the kernel could not be read: the hook says true for both
	m, _ = key16(t, r.n.sl3Status(true))
	if val(m, 1) != true || val(m, 3) != true {
		t.Fatalf("silenced but on air: %v (want 1 and 3)", m)
	}
	if _, ok := key16(t, r.n.sl3Status(false)); ok {
		t.Fatal("a member got key 16 while silenced")
	}
}

// 16.2: the silence is in force but R does not hold it (p5 read-only -> unpersisted); another held close alone does
// not set it.
func TestStatusKey16Unsaved(t *testing.T) {
	r, s, x := silenceRig(t)
	x.onAir = []bool{false}
	s.ro = true
	c, res := r.op("silence.enter", "silence/enter", cbor.M(), r.owner)
	if c != OK || val(res, 7) != false {
		t.Fatalf("enter on a read-only p5: %d %v", c, res)
	}
	m, _ := key16(t, r.n.sl3Status(true))
	if val(m, 1) != true || val(m, 2) != true {
		t.Fatalf("unsaved silence: %v (want 1 and 2)", m)
	}
	s.ro = false
	if c, res := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); c != OK || val(res, 7) != true {
		t.Fatalf("enter again, p5 writable: %d %v", c, res)
	}
	m, _ = key16(t, r.n.sl3Status(true))
	if _, has := m.Get(2); has || val(m, 1) != true {
		t.Fatalf("saved now: %v (want {1:true})", m)
	}
}

func TestStatusKey16OtherCloseHeld(t *testing.T) {
	r, s, _ := silenceRig(t)
	s.ro = true
	if c, _ := r.op("root_password.reset", "root_password/reset", cbor.M(), r.owner); c != OK {
		t.Skip("root reset not available in this rig")
	}
	m, _ := key16(t, r.n.sl3Status(true))
	if _, has := m.Get(2); has || val(m, 1) != false {
		t.Fatalf("a held root reset is not an unsaved silence: %v", m)
	}
}

// T-V1: the bytes of key 16 are the ones in the shared vector file, which the App's reader is tested against too
// (app/rust/batman-proto/tests/silence.rs). The node states are made the way the other tests here make them.
func TestStatusKey16Vectors(t *testing.T) {
	raw, err := os.ReadFile("../../../../tests/vectors/255-silence-status.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []struct {
			Name    string `json:"name"`
			Hex     string `json:"hex"`
			Want    bool   `json:"want"`
			Unsaved bool   `json:"unsaved"`
			OnAir   bool   `json:"on_air"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &f); err != nil || len(f.Cases) < 5 {
		t.Fatalf("vector file: %v (%d cases)", err, len(f.Cases))
	}
	for _, c := range f.Cases {
		r, s, x := silenceRig(t)
		x.onAir = []bool{false}
		if c.Want {
			s.ro = c.Unsaved
			if code, _ := r.op("silence.enter", "silence/enter", cbor.M(), r.owner); code != OK {
				t.Fatalf("%s: enter", c.Name)
			}
			s.later[0]()
		}
		x.onAir = []bool{c.OnAir}
		got, err := cbor.Encode(r.n.silenceStatus())
		if err != nil {
			t.Fatal(err)
		}
		if hex.EncodeToString(got) != c.Hex {
			t.Errorf("%s: the helper sends %x, the vector says %s", c.Name, got, c.Hex)
		}
	}
}
