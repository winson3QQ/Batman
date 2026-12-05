// #255 owner reset (docs/design/255-owner-reset.md §3.6): find the node that was asked to reset and make it prove it
// is in the factory state. An OK to `reset` is not proof, and neither is an advert that looks right: the phone's node
// record may go only when [ResetCheck.run] returns true, which needs Rust's ResetProbe to end `proven` on one
// connection (the unclaimed handshake bound to the full device id, the certificate pinned at claim time, id/prove).
//
// What the search costs the nodes around (the real node's limits: provd/server.go `HandshakesMin` = 20 handshakes a
// minute, one connection at a time):
// - an address whose advert belongs to a node this phone has claimed is never connected to (a node that still
//   advertises as claimed has not been reset);
// - before a handshake the STATUS characteristic is read (no handshake, no quota): only a node that says
//   "unclaimed" with this id's last four characters gets one;
// - one address is tried at most once in [every] (5 s).
// Nothing is written to the phone here and nothing is asked of a node besides the handshake and id/prove.
import 'dart:async';
import 'dart:typed_data';

import '../nodelink/ble_gate.dart';
import '../nodelink/lease.dart';
import '../rust/api/reset.dart' show ProbeStep, ResetProbe;

class ResetCheck {
  ResetCheck({
    required this.gate,
    required this.hint,
    required this.openRecord,
    required this.status,
    required this.frameLimit,
    required this.start,
    required this.now,
    required this.after,
    this.log,
  });

  final BleGate gate;

  /// Which of this phone's claimed nodes an advert belongs to (NodeLink.hintOf); null = none.
  final String? Function(Uint8List? mfr) hint;

  /// The plain node record of [id] (store + Keystore), or null when it is gone.
  final Future<Uint8List?> Function(String id) openRecord;

  /// The STATUS characteristic decoded (Rust's decodeStatus): (state, the id's last four or null).
  final (String, String?) Function(List<int> raw) status;

  /// Rust's frameLimit (CTRL key 3 and the MTU).
  final Future<int> Function(List<int> ctrl, int mtu) frameLimit;

  /// Rust's ResetProbe.start.
  final (ResetProbe, ProbeStep) Function(Uint8List record, int frameLimit) start;

  final int Function() now;
  final After after;

  /// Lines without node data (a type, a reason word).
  final void Function(String line)? log;

  /// design §3.6: the node is looked for every 5 s.
  static const every = Duration(seconds: 5);

  /// One address: the connect and everything before the handshake's answer, then the proof.
  static const linkMax = Duration(seconds: 8);
  static const proofMax = Duration(seconds: 10);
  static const idle = Duration(milliseconds: 300);
  static const scanRetry = Duration(seconds: 2);
  static const openRetry = Duration(seconds: 2);

  /// The last two characters of an address: enough to tell tries apart in a log, never the address.
  static String _tail(String a) => a.length < 2 ? a : '…${a.substring(a.length - 2)}';

  Future<void> _sleep(Duration d) {
    final c = Completer<void>();
    after(d, () => c.isCompleted ? null : c.complete());
    return c.future;
  }

  /// Look for node [id] for [budget] under [lease] (a session lease nobody else uses meanwhile). True only when a
  /// node proved it is [id] in the factory state. False: not found, not proven, the lease went, [gone], or the
  /// record could not be opened — in every such case the caller leaves the record alone.
  Future<bool> run(Lease lease, String id, Duration budget, {bool Function()? gone}) async {
    final end = now() + budget.inMilliseconds;
    bool live() => lease.valid && !(gone?.call() ?? false) && now() < end;
    // The record is opened with the phone's key, which another reader may be using at this moment (seen on a phone,
    // 2026-12-05: one PlatformException right after the node's OK ended the whole search). An error is tried again
    // for as long as the search may run; a record that is not there (null) ends it at once.
    Uint8List? rec;
    while (true) {
      try {
        rec = await openRecord(id);
        break;
      } catch (e) {
        log?.call('reset check: the record did not open (${e.runtimeType})');
        if (!live()) return false;
        await _sleep(openRetry);
        if (!live()) return false;
      }
    }
    if (rec == null || id.length < 4) return false;
    final want = id.substring(id.length - 4).toLowerCase();
    final plain = <String>{}; // addresses whose last advert was not one of this phone's claimed nodes
    final tried = <String, int>{};
    final cls = <String, bool>{}; // what each address was last logged as
    GateScan? scan;
    try {
      while (live()) {
        final s = scan;
        if (s == null || !s.open) {
          try {
            scan = await gate.scan(lease.token, (a, mfr) {
              final mine = hint(mfr) != null;
              mine ? plain.remove(a) : plain.add(a);
              // one line per address and change: which adverts the search may try (the field's size only, never
              // its bytes). This line showed a node that kept sending its old field after a reset (2026-12-05)
              if (cls[a] != mine) {
                cls[a] = mine;
                log?.call('reset check: ${_tail(a)} advertises ${mine ? 'as a node of this phone' : 'as no node of this phone'} (${mfr?.length ?? 0} B)');
              }
            });
          } on Refused {
            scan = null;
            await _sleep(scanRetry);
          }
          continue;
        }
        String? next;
        var oldest = 0;
        for (final a in plain) {
          final t = tried[a];
          if (t != null && now() - t < every.inMilliseconds) continue;
          if (next == null || (t ?? -1) < oldest) {
            next = a;
            oldest = t ?? -1;
          }
        }
        if (next == null) {
          await _sleep(idle);
          continue;
        }
        tried[next] = now();
        final t0 = now();
        final ok = await _one(lease, next, rec, want);
        log?.call('reset check: ${_tail(next)} ${ok ? 'proven' : 'no'} after ${now() - t0} ms (${plain.length} to try)');
        if (ok) return true;
      }
      return false;
    } finally {
      await scan?.stop();
    }
  }

  /// One address, bounded by [linkMax] + [proofMax] whatever the platform does; the link is closed at the end.
  Future<bool> _one(Lease lease, String addr, Uint8List rec, String want) async {
    final result = Completer<bool>();
    void done(bool v) => result.isCompleted ? null : result.complete(v);
    GateLink? link;
    StreamSubscription<List<int>>? sub;
    StreamSubscription<bool>? state;
    ResetProbe? probe;
    final stop = after(linkMax + proofMax, () => done(false));

    Future<void> work() async {
      final l = link = gate.connect(lease.token, addr, timeout: linkMax);
      state = l.state.listen((up) => up ? null : done(false), onError: (Object _) => done(false));
      final first = Completer<bool>();
      final s0 = l.state.listen((up) => first.isCompleted ? null : first.complete(up),
          onError: (Object _) => first.isCompleted ? null : first.complete(false));
      final stopFirst = after(linkMax, () => first.isCompleted ? null : first.complete(false));
      final up = await first.future;
      stopFirst();
      await s0.cancel();
      if (!up || result.isCompleted) return done(false);
      final (st, l4) = status(await l.read(Char.status));
      if (result.isCompleted) return;
      // not unclaimed, or another node: no handshake is spent on it
      if (st != 'unclaimed' || (l4 ?? '').toLowerCase() != want) {
        log?.call('reset check: ${_tail(addr)} is $st, ${(l4 ?? '').toLowerCase() == want ? 'this node' : 'another node'}');
        return done(false);
      }
      final mtu = await l.requestMtu(517);
      if (result.isCompleted) return;
      final fl = await frameLimit(await l.read(Char.ctrl), mtu);
      if (result.isCompleted) return;
      final (p, firstStep) = start(rec, fl);
      probe = p;
      Future<void> act(ProbeStep? step) async {
        if (step == null || result.isCompleted) return;
        if (step.done) {
          if (!step.proven) log?.call('reset check: not proven (${step.why})');
          return done(step.proven);
        }
        for (final f in step.frames) {
          if (result.isCompleted) return;
          await l.write(Char.rx, f);
        }
      }

      var chain = Future<void>.value();
      sub = l.subscribe(Char.tx).listen((f) {
        chain = chain.then((_) => act(p.onFrame(frame: f))).catchError((Object _) => done(false));
      }, onError: (Object _) => done(false));
      await act(firstStep);
    }

    unawaited(work().catchError((Object e) {
      log?.call('reset check: ${_tail(addr)} ${e is Refused ? 'refused by the gate ($e)' : e.runtimeType}');
      done(false);
    }));
    final ok = await result.future; // never completes with an error
    stop();
    // the clean-up never changes the answer
    try {
      await sub?.cancel();
    } catch (_) {}
    try {
      await state?.cancel();
    } catch (_) {}
    try {
      probe?.dispose();
    } catch (_) {}
    try {
      await link?.close();
    } catch (_) {}
    return ok;
  }
}
