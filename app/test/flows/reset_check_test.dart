// #255 owner reset (docs/design/255-owner-reset.md §3.6; trace A3, A4, A8, A9): ResetCheck on the real BleGate and
// lease registry, over a fake radio whose nodes keep the real node's limits. The cryptography of the proof is
// tested in Rust (batman-proto tests/resetprobe.rs); here the probe is a fake with the same ends, and what is tested
// is who gets a handshake, how often, and that only `proven` makes the search say yes.
//
// The fake node's limits and where each comes from (design rule: a test double enforces what makes the real one
// refuse):
//   - 20 handshakes a minute, the 21st is not answered     feed/batman-prov/src/provd/server.go:37 `HandshakesMin`
//   - one connection at a time; no advert while connected   #329 design §1.2 N8 (test/nodelink/sim.dart `Dev`)
//   - STATUS is readable without a handshake                 provd's STATUS characteristic (lib/claim.dart `_find`)
// Not enforced here: the ~5 s without adverts after a disconnect (N8) — the search waits 5 s per address anyway;
// covered by the device test FR-N (the reset on a real node, found by the phone).
//
// Negative controls (mutants, never committed; run 2026-12-05, results in the PR):
//   ME1 no STATUS check before the handshake        -> 'strangers get no handshake' fails
//   ME2 a probe that ended without proof counts      -> 'an impostor ... is never a yes' fails
//   ME3 adverts of this phone's claimed nodes tried  -> 'while the node still advertises as claimed ...' fails
//   ME5 an error opening the record ends the search     -> 'the record does not open at first ...' fails
//   ME4 no 5 s between tries of one address          -> 'an impostor ...' fails (the node's limit is hit: 9 refused)
import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:batman_app/src/flows/reset_check.dart';
import 'package:batman_app/src/nodelink/ble_gate.dart';
import 'package:batman_app/src/nodelink/lease.dart';
import 'package:batman_app/src/rust/api/reset.dart';
import 'package:flutter_test/flutter_test.dart';

import '../nodelink/ble_gate_test.dart' show Clock;

const id = '0000000000000c4f2a';

// the fake protocol: msg1 [1] -> msg2 [2] (this node, unclaimed) or [9] (anything else); id/prove [3] -> [4] good, [5] bad
class Node {
  Node(this.addr, {this.state = 'unclaimed', this.last4 = '4f2a', this.mine = false, this.genuine = true, this.proves = true});
  final String addr;
  String state;
  String? last4;

  /// its advert resolves to one of this phone's claimed nodes
  bool mine;

  /// answers the unclaimed handshake bound to [id] (else msg2 does not decrypt)
  bool genuine;
  bool proves;
  bool on = true;
  bool silent = false; // never answers a frame
  bool connected = false;
  int connects = 0, statusReads = 0, refused = 0;
  final handshakes = <int>[];
  final tries = <int>[]; // the time of every handshake's first message, answered or not
  final tx = StreamController<List<int>>.broadcast(sync: true);
  StreamController<bool>? conn;
}

class Air implements BleBackend {
  Air(this.clock);
  final Clock clock;
  final nodes = <String, Node>{};
  final _states = StreamController<(String, bool, int?)>.broadcast(sync: true);
  StreamController<(String, Uint8List?)>? _scan;
  int scans = 0;

  Node add(Node n) => nodes[n.addr] = n;

  /// every node that is on and not connected advertises once
  void beacon() {
    final s = _scan;
    if (s == null || s.isClosed) return;
    for (final n in nodes.values) {
      if (n.on && !n.connected) s.add((n.addr, n.mine ? Uint8List.fromList([0x77]) : null));
    }
  }

  @override
  Stream<(String, Uint8List?)> scan() {
    scans++;
    final c = _scan = StreamController<(String, Uint8List?)>();
    return c.stream;
  }

  @override
  Stream<bool> connect(String address, Duration timeout) {
    final n = nodes[address]!;
    n.connects++;
    late StreamController<bool> c;
    c = StreamController<bool>(onCancel: () {
      if (identical(n.conn, c)) {
        n.connected = false;
        _states.add((address, false, null));
      }
    });
    if (!n.on || n.connected) {
      scheduleMicrotask(() => c.add(false)); // one connection at a time; a node that is off is not there
    } else {
      n.connected = true;
      n.conn = c;
      scheduleMicrotask(() => c.add(true));
    }
    return c.stream;
  }

  @override
  Stream<(String, bool, int?)> get linkStates => _states.stream;
  @override
  Future<int> requestMtu(String address, int mtu) async => 247;

  @override
  Future<List<int>> read(String address, Char c) async {
    final n = nodes[address]!;
    if (c == Char.status) {
      n.statusReads++;
      return utf8.encode('${n.state}|${n.last4 ?? ''}');
    }
    return [0];
  }

  @override
  Stream<List<int>> subscribe(String address, Char c) => nodes[address]!.tx.stream;

  @override
  Future<void> write(String address, Char c, List<int> value) async {
    final n = nodes[address]!;
    if (n.silent) return;
    if (value[0] == 1) {
      n.tries.add(clock.t);
      // provd/server.go:37: 20 handshakes a minute; one over is not answered
      n.handshakes.removeWhere((t) => clock.t - t >= 60000);
      if (n.handshakes.length >= 20) {
        n.refused++;
        return;
      }
      n.handshakes.add(clock.t);
      final ok = n.genuine && n.state == 'unclaimed';
      scheduleMicrotask(() => n.tx.add([ok ? 2 : 9]));
    } else if (value[0] == 3) {
      scheduleMicrotask(() => n.tx.add([n.proves ? 4 : 5]));
    }
  }
}

class FakeProbe implements ResetProbe {
  static int started = 0;
  bool disposed = false;
  static ProbeStep _w(int f) => ProbeStep(frames: [Uint8List.fromList([f])], done: false, proven: false, why: '');
  static ProbeStep _end(bool proven, String why) => ProbeStep(frames: const [], done: true, proven: proven, why: why);

  @override
  ProbeStep? onFrame({required List<int> frame}) => switch (frame[0]) {
        2 => _w(3),
        4 => _end(true, ''),
        5 => _end(false, 'certificate'),
        _ => _end(false, 'handshake'),
      };

  @override
  void dispose() => disposed = true;
  @override
  bool get isDisposed => disposed;
  @override
  dynamic noSuchMethod(Invocation i) => throw UnimplementedError('${i.memberName}');
}

class Rig {
  Rig() {
    reg = LeaseRegistry(after: clock.after);
    air = Air(clock);
    gate = BleGate(air, reg, now: () => clock.t, after: clock.after);
    lease = reg.acquire('確認恢復出廠', LeaseKind.session)!;
    check = ResetCheck(
      gate: gate,
      hint: (mfr) => mfr == null ? null : 'own',
      openRecord: (i) async {
        opens++;
        if (openErrs > 0) {
          openErrs--;
          throw StateError('keystore busy');
        }
        return record;
      },
      status: (raw) {
        final p = utf8.decode(raw).split('|');
        return (p[0], p[1].isEmpty ? null : p[1]);
      },
      frameLimit: (ctrl, mtu) async => 244,
      start: (rec, fl) {
        FakeProbe.started++;
        final p = FakeProbe();
        probes.add(p);
        return (p, FakeProbe._w(1));
      },
      now: () => clock.t,
      after: clock.after,
      log: logs.add,
    );
    FakeProbe.started = 0;
  }
  final clock = Clock();
  late final LeaseRegistry reg;
  late final Air air;
  late final BleGate gate;
  late final Lease lease;
  late final ResetCheck check;
  Uint8List? record = Uint8List(8);
  int openErrs = 0, opens = 0; // the next [openErrs] openings of the record throw
  final probes = <FakeProbe>[];
  final logs = <String>[];

  /// runs the search while the clock goes on in 100 ms steps, the nodes advertising at each; [at]: things that happen
  /// at a time (ms). Returns (the answer, the time it took).
  Future<(bool, int)> search(int budgetS, {Map<int, void Function()> at = const {}}) async {
    bool? r;
    unawaited(check.run(lease, id, Duration(seconds: budgetS)).then((x) => r = x));
    final t0 = clock.t;
    final todo = Map.of(at);
    for (var i = 0; i < (budgetS + 60) * 10 && r == null; i++) {
      for (final k in todo.keys.toList()) {
        if (clock.t - t0 >= k) todo.remove(k)!();
      }
      air.beacon();
      await Future<void>.delayed(Duration.zero);
      clock.advance(100);
      await Future<void>.delayed(Duration.zero);
    }
    expect(r, isNotNull, reason: 'the search did not end');
    return (r!, clock.t - t0);
  }
}

void main() {
  test('A3 / A4: the node reboots and comes back unclaimed -> it proves itself, once; the link and scan are closed', () async {
    final r = Rig();
    final n = r.air.add(Node('aa', state: 'claimed', last4: null, mine: true));
    final (ok, took) = await r.search(150, at: {
      10000: () => n.on = false, // the reboot
      40000: () {
        n
          ..on = true
          ..state = 'unclaimed'
          ..last4 = '4f2a'
          ..mine = false;
      },
    });
    expect(ok, isTrue);
    expect(took, lessThan(50000));
    expect(n.handshakes.length, 1, reason: 'one handshake, on the node that says it is unclaimed with this id');
    expect((r.gate.links, r.gate.scans), (0, 0));
    expect(r.probes.every((p) => p.disposed), isTrue);
  });

  test('while the node still advertises as claimed by this phone it is never connected to; time runs out -> no', () async {
    final r = Rig();
    final n = r.air.add(Node('aa', state: 'claimed', last4: null, mine: true));
    final (ok, took) = await r.search(30);
    expect(ok, isFalse);
    expect(took, inInclusiveRange(30000, 31000));
    expect((n.connects, n.handshakes.length, FakeProbe.started), (0, 0, 0));
    expect((r.gate.links, r.gate.scans), (0, 0));
  });

  test('strangers get no handshake: another phone\'s claimed node, an unclaimed node with another id', () async {
    final r = Rig();
    final other = r.air.add(Node('bb', state: 'claimed', last4: null));
    final fresh = r.air.add(Node('cc', state: 'unclaimed', last4: '9999'));
    final (ok, _) = await r.search(30);
    expect(ok, isFalse);
    expect((other.handshakes.length, fresh.handshakes.length, FakeProbe.started), (0, 0, 0),
        reason: 'STATUS is read first; a handshake only for "unclaimed" with this id\'s last four');
    expect(other.statusReads, greaterThan(0));
    expect(other.statusReads, lessThanOrEqualTo(7), reason: 'one address at most once in 5 s');
  });

  test('A4: an impostor with the same last four (its handshake does not hold) is never a yes, and is not hammered', () async {
    final r = Rig();
    final n = r.air.add(Node('dd', genuine: false));
    final (ok, _) = await r.search(150);
    expect(ok, isFalse);
    expect(n.refused, 0, reason: 'the search stays under the node\'s 20 handshakes a minute');
    expect(n.connects, inInclusiveRange(10, 31), reason: 'at most one try every 5 s for 150 s');
    final gaps = [for (var i = 1; i < n.tries.length; i++) n.tries[i] - n.tries[i - 1]];
    expect(gaps.every((g) => g >= 5000), isTrue, reason: 'design §3.6: one address is tried every 5 s, not faster: $gaps');
    expect(r.logs.where((l) => l.contains('not proven (handshake)')), isNotEmpty);
  });

  test('A4: the right handshake and certificate but a wrong id/prove is not proof', () async {
    final r = Rig();
    r.air.add(Node('ee', proves: false));
    final (ok, _) = await r.search(30);
    expect(ok, isFalse);
    expect(r.logs.where((l) => l.contains('not proven (certificate)')), isNotEmpty);
  });

  test('a node that never answers costs one attempt\'s time, and the search goes on to the real one', () async {
    final r = Rig();
    final mute = r.air.add(Node('f1')..silent = true);
    final n = r.air.add(Node('f2'));
    final (ok, took) = await r.search(150);
    expect(ok, isTrue);
    expect(took, lessThan(25000), reason: 'linkMax + proofMax for the silent one, then the next address');
    expect((mute.connects, n.handshakes.length), (1, 1));
    expect(r.gate.links, 0);
  });

  test('the lease goes during the search -> no, at once, nothing left open', () async {
    final r = Rig();
    r.air.add(Node('aa', state: 'claimed', last4: null));
    final (ok, took) = await r.search(150, at: {7000: () => r.lease.release()});
    expect(ok, isFalse);
    expect(took, lessThan(10000));
    expect((r.gate.links, r.gate.scans), (0, 0));
  });

  // found on a phone (N3 run 7, 2026-12-05): one error opening the record right after the node's OK ended the search
  test('the record does not open at first (the key is busy): tried again, and the node is still proven', () async {
    final r = Rig()..openErrs = 2;
    r.air.add(Node('aa'));
    final (ok, took) = await r.search(150);
    expect(ok, isTrue);
    expect(r.opens, 3);
    expect(took, inInclusiveRange(4000, 12000), reason: 'two waits of 2 s, then the search');
    expect(r.logs.where((l) => l.contains('the record did not open (StateError)')).length, 2);
  });

  test('the record never opens: no when the time is up, and the radio is not used', () async {
    final r = Rig()..openErrs = 1000;
    r.air.add(Node('aa'));
    final (ok, took) = await r.search(30);
    expect(ok, isFalse);
    expect(took, inInclusiveRange(30000, 33000));
    expect(r.air.scans, 0);
    expect(r.opens, inInclusiveRange(10, 17), reason: 'every 2 s, not a spin');
  });

  test('a record that does not open: no, and the radio is not used', () async {
    final r = Rig()..record = null;
    r.air.add(Node('aa'));
    final (ok, _) = await r.search(30);
    expect(ok, isFalse);
    expect(r.air.scans, 0);
  });
}
