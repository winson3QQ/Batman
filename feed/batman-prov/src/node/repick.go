package node

// addr.repick (#463, docs/design/463-address-plan-design-v3.md §5.5, §7; trace 463-trace.md §4 R1-R3): the owner's way
// out of an address clash. Owner-op (signature over the request, one-time nonce — R44); not a member verb (R68). A
// random node address and phone range from the local random source only (never neighbour data, never a probe of the
// network), written to R in one commit like every open; the applier puts it on the node in this boot, or the armed
// reboot does (S11 writes R's address on every boot). The reply names the new address (key 1) — display only: the
// App's result is the status read-back (key 17).
//
// Refused: in an OTA trial and after a committed factory reset (dispatchR's gates, as for every state-changing verb),
// while a change is applying (busy), and while silenced (applying it needs the network up; silence.exit first).
// provd refuses it over the HTTP path (design §4: only over BLE).

import (
	"crypto/rand"

	"batman-prov/cbor"
	"batman-prov/ckeys"
	"batman-prov/proto"
	"batman-prov/provstore"
	"batman-prov/rstore"
)

func (n *Node) repickR(body cbor.Map, signer []byte) (cbor.Map, *Error) {
	if len(body.Without(31)) != 0 {
		return nil, fail(ESchema, "addr/repick takes no arguments")
	}
	op, err := proto.ArgsHash(body)
	if err != nil {
		return nil, fail(ESchema, "%v", err)
	}
	addr, err := ckeys.RandomAddr(rand.Reader)
	if err != nil {
		return nil, fail(EApply, "%v", err)
	}
	// last_op kind "settings", not a new kind: an older image judges an auth.cbor whose last_op kind it does not know
	// as broken (rstore.Kinds), so a new kind would turn a downgrade into f5 broken (design §8: R's format unchanged)
	rep, e := n.reboot("settings", op, signer, func() *Error {
		if a, _ := n.r.Store.Effective(); a != nil && a.EMCON {
			return fail(EState, "silenced: end the silence first")
		}
		return nil
	}, func(a *rstore.Auth, _ *rstore.Cfg, _ *provstore.Record) error {
		host := ""
		if a.Cont != nil {
			host = a.Cont.Hostname
		}
		a.Cont = &rstore.Cont{Hostname: host, Addr: addr}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return openReply(op, rep, 1, addr.IPAddr), nil
}
