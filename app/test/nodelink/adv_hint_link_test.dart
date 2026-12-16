// #329 rotating identifier (329-rotating-id-plan.md v6.1 §8, S7 / S9): NodeLink hands every scan result's hint to
// the scheduler, and rebuilds the resolver when the record list was read again. Fake radio, fake prober, manual clock;
// the resolver here reads the first byte of the Manufacturer Data (1 -> Y1, 2 -> Y2) for the records it was built for.
import 'dart:async';
import 'dart:typed_data';

import 'package:batman_app/src/nodelink/ble_gate.dart';
import 'package:batman_app/src/nodelink/core.dart';
import 'package:batman_app/src/nodelink/lease.dart';
import 'package:batman_app/src/nodelink/node_link.dart';
import 'package:flutter_test/flutter_test.dart';

import 'login_for_test.dart' show LoginProber;
import 'node_link_test.dart' show Clock, Radio, FakeProber;

Uint8List adv(int n) => Uint8List.fromList([n]);

/// [closed] gets the ids of a resolver that NodeLink closed.
Resolver byFirstByte(List<String> ids, [List<List<String>>? closed]) => Resolver((mfr) {
      final id = 'Y${mfr[0]}';
      return ids.contains(id) ? id : null;
    }, () => closed?.add(ids));

/// A radio whose scan gives [first] the moment it is listened to (before the caller's `await` of the scan start ends).
class EagerRadio extends Radio {
  final List<String> first = [];
  @override
  Stream<(String, Uint8List?)> scan() {
    scans++;
    late final StreamController<(String, Uint8List?)> c;
    c = StreamController<(String, Uint8List?)>(
        sync: true,
        onListen: () {
          for (final a in first) {
            c.add((a, mfr[a]));
          }
        });
    return c.stream;
  }
}

class Rig {
  Rig(this.recs, {Map<String, String> owner = const {}, Map<String, String> login = const {}, Radio? radio, ResolverBuilder? build})
      : radio = radio ?? Radio() {
    reg = LeaseRegistry(after: clock.after);
    gate = BleGate(this.radio, reg, now: () => clock.t, after: clock.after);
    prober = FakeProber(owner);
    loginProber = LoginProber(login);
    nl = NodeLink(
      core: NodeLinkCore(recs),
      gate: gate,
      reg: reg,
      prober: prober,
      readRecords: () async => recs,
      now: () => clock.t,
      after: clock.after,
      trace: traces.add,
      loginProber: loginProber,
      keysOk: () async => true,
      buildResolver: build ?? (ids) async => byFirstByte(ids),
    );
  }
  List<Rec> recs;
  final clock = Clock();
  final Radio radio;
  final traces = <String>[];
  late final LeaseRegistry reg;
  late final BleGate gate;
  late final FakeProber prober;
  late final LoginProber loginProber;
  late final NodeLink nl;
}

void main() {
  test('S7: every scan result reaches the scheduler with its hint: B first without one (resolver not built yet), then '
      'with one -> tried at once', () async {
    final built = Completer<void>();
    final rig = Rig([const Rec('Y1', 1)], owner: {'B': 'Y1'}, build: (ids) async {
      await built.future;
      return byFirstByte(ids);
    });
    rig.nl.core.isY['A'] = 'Y1'; // its last address, not in the air: an unknown address waits for the 30 s window
    rig.radio.mfr['B'] = adv(1);
    await rig.nl.start(Page.home);
    await rig.clock.run(500);
    rig.radio.scanCtl.add('B');
    await rig.clock.run(3000);
    expect(rig.prober.probes, isEmpty, reason: 'no hint yet: B is an unknown address');
    built.complete();
    await rig.clock.run(200);
    rig.radio.scanCtl.add('B'); // the same address again, as a scan reports it over and over
    await rig.clock.run(1000);
    expect(rig.prober.probes, ['B×Y1'], reason: rig.nl.core.log.join('\n'));
    expect(rig.clock.t, lessThan(6000));
    expect(rig.nl.core.states['Y1']!.kind, Kind.read);
    expect(rig.traces.where((t) => t.startsWith('adv resolver 1: ? of 1 record(s) opened')), hasLength(1));
  });

  // code review A M-5: a resolver that resolves to none leaves NodeLink exactly as with no resolver at all — the same
  // attempts at the same times and the same scheduler log. (Design §8 S4 in the scheduler — a null hint is no hint —
  // is held by the existing suite: a null hint read as 「像 Y」 fails core_test / core2_test.)
  test('a resolver that resolves to none = no resolver (same attempts, same log)', () async {
    var asked = 0;
    Future<(List<String>, List<String>)> run(ResolverBuilder build) async {
      final rig = Rig([const Rec('Y1', 1)], owner: {'B': 'Y1'}, build: build);
      rig.radio.mfr['B'] = adv(9); // resolves to no record of this phone
      await rig.nl.start(Page.home);
      for (var t = 500; t <= 70000; t += 500) {
        if (t == 3000) rig.radio.scanCtl.add('B');
        if (t == 3500) rig.radio.scanCtl.add('C');
        if (t % 5000 == 0) rig.radio.scanCtl.add('B'); // seen again and again, as a scan reports it
        await rig.clock.run(500);
      }
      return (List<String>.of(rig.prober.probes), List<String>.of(rig.nl.core.log));
    }

    final never = Completer<Resolver>();
    final withResolver = await run((ids) async => Resolver((mfr) {
          asked++;
          return byFirstByte(ids).resolve(mfr);
        }));
    final without = await run((ids) => never.future);
    expect(asked, greaterThan(0), reason: 'review A MINOR-1: the resolver was installed and asked');
    expect(withResolver.$1, isNotEmpty, reason: 'the world has attempts to compare');
    expect(withResolver.$1, without.$1);
    expect(withResolver.$2, without.$2);
  });

  test('S7: Manufacturer Data that resolves to none, or none at all, changes nothing', () async {
    final rig = Rig([const Rec('Y1', 1)], owner: {'B': 'Y1'});
    rig.nl.core.isY['A'] = 'Y1';
    rig.radio.mfr['B'] = adv(7); // not a node of this phone
    await rig.nl.start(Page.home);
    await rig.clock.run(500);
    rig.radio.scanCtl.add('B');
    rig.radio.scanCtl.add('C');
    await rig.clock.run(3000);
    expect(rig.prober.probes, isEmpty);
    expect(rig.nl.core.log.where((l) => l.contains(' like ')), isEmpty);
  });

  test('S7: loginFor: a hint seen before the login object exists is replayed into it', () async {
    final radio = EagerRadio()
      ..first.add('B')
      ..mfr['B'] = adv(1);
    final rig = Rig([const Rec('Y1', 1)], login: {'B': 'ok'}, radio: radio);
    rig.nl.core.isY['A'] = 'Y1';
    await rig.nl.start(Page.other);
    await rig.clock.run(200); // the resolver is built
    final lease = (await rig.nl.acquire('建立網路', LeaseKind.session))!;
    LoginForResult? r;
    unawaited(rig.nl.loginFor(lease, 'Y1').then((x) => r = x));
    await rig.clock.run(2000);
    expect(rig.loginProber.probes, ['B'], reason: 'B was seen once, at the scan start, with its hint\n${rig.nl.core.log.join('\n')}');
    expect(r?.end, LoginForEnd.ok);
    await r!.handoff!.close();
  });

  test('S7: loginFor: a hint that arrives later is planned at once', () async {
    final rig = Rig([const Rec('Y1', 1)], login: {'B': 'ok'});
    rig.nl.core.isY['A'] = 'Y1';
    await rig.nl.start(Page.other);
    await rig.clock.run(200);
    final lease = (await rig.nl.acquire('建立網路', LeaseKind.session))!;
    LoginForResult? r;
    unawaited(rig.nl.loginFor(lease, 'Y1').then((x) => r = x));
    await rig.clock.run(300);
    rig.radio.scanCtl.add('B'); // no Manufacturer Data in this result
    await rig.clock.run(3000);
    expect(rig.loginProber.probes, isEmpty);
    rig.radio.mfr['B'] = adv(1);
    rig.radio.scanCtl.add('B');
    await rig.clock.run(1000);
    expect(rig.loginProber.probes, ['B']);
    expect(r?.end, LoginForEnd.ok);
    await r!.handoff!.close();
  });

  test('S9: a record written under a lease: the resolver is rebuilt at the release and the new node resolves',
      () async {
    final closed = <List<String>>[];
    final rig = Rig([const Rec('Y1', 1)], owner: {'B': 'Y2'}, build: (ids) async => byFirstByte(ids, closed));
    rig.radio.mfr['B'] = adv(2);
    await rig.nl.start(Page.home);
    await rig.clock.run(500);
    rig.radio.scanCtl.add('B');
    await rig.clock.run(500);
    expect(rig.nl.core.log.where((l) => l.contains('B like')), isEmpty, reason: 'Y2 is no record of this phone yet');
    expect(closed, isEmpty);
    final lease = (await rig.nl.acquire('認領', LeaseKind.session))!;
    rig.recs = [const Rec('Y1', 1), const Rec('Y2', 2)]; // the claim wrote node/Y2
    await lease.release();
    await rig.clock.run(7000); // the round 6 s after the release
    rig.radio.scanCtl.add('B');
    await rig.clock.run(1000);
    expect(rig.nl.core.log.where((l) => l.contains('B like Y2')), hasLength(1), reason: rig.nl.core.log.join('\n'));
    expect(rig.traces.where((t) => t.startsWith('adv resolver 2: ? of 2 record(s) opened')), hasLength(1), reason: '${rig.traces}');
    expect(closed, [
      ['Y1']
    ], reason: 'the replaced resolver was closed (its keys wiped), the new one not');
    await rig.nl.dispose();
    expect(closed, [
      ['Y1'],
      ['Y1', 'Y2']
    ], reason: 'dispose closes the installed one');
  });

  test('S9: a build that fails keeps the last resolver; the trace names the error type only', () async {
    var n = 0;
    final rig = Rig([const Rec('Y1', 1)], owner: {'B': 'Y1'}, build: (ids) async {
      if (++n > 1) throw StateError('secret detail');
      return byFirstByte(ids);
    });
    rig.nl.core.isY['A'] = 'Y1';
    rig.radio.mfr['B'] = adv(1);
    await rig.nl.start(Page.home);
    await rig.clock.run(500);
    final lease = (await rig.nl.acquire('設定', LeaseKind.session))!;
    await lease.release();
    await rig.clock.run(7000);
    expect(n, 2);
    rig.radio.scanCtl.add('B');
    await rig.clock.run(1000);
    expect(rig.prober.probes, ['B×Y1'], reason: 'the resolver of the first build still gives the hint');
    expect(rig.traces.where((t) => t.contains('adv resolver 2 failed (StateError)')), hasLength(1));
    expect(rig.traces.where((t) => t.contains('secret detail')), isEmpty);
  });

  test('S9: two builds overlap: the one of the newer record list stays, whichever ends last', () async {
    final slow = Completer<void>();
    var n = 0;
    final closed = <List<String>>[];
    final rig = Rig([const Rec('Y1', 1)], owner: {'B': 'Y2'}, build: (ids) async {
      if (++n == 1) await slow.future; // the build at start is still opening records
      return byFirstByte(ids, closed);
    });
    rig.radio.mfr['B'] = adv(2);
    await rig.nl.start(Page.home);
    await rig.clock.run(500);
    final lease = (await rig.nl.acquire('認領', LeaseKind.session))!;
    rig.recs = [const Rec('Y1', 1), const Rec('Y2', 2)];
    await lease.release();
    await rig.clock.run(1000);
    slow.complete(); // the older build (Y1 only) ends after the newer one
    await rig.clock.run(6000);
    rig.radio.scanCtl.add('B');
    await rig.clock.run(1000);
    expect(rig.nl.core.log.where((l) => l.contains('B like Y2')), hasLength(1), reason: rig.nl.core.log.join('\n'));
    expect(rig.traces.where((t) => t.startsWith('adv resolver 1:')), isEmpty, reason: 'the older build was not installed');
    expect(closed, [
      ['Y1']
    ], reason: 'and it was closed');
  });

  // code review B MINOR-2: the trace says how many of the records asked for opened, so a field log shows why a node
  // got no hint
  test('the resolver trace counts the records that opened', () async {
    final rig = Rig([const Rec('Y1', 1), const Rec('Y2', 1)], owner: {'B': 'Y1'}, build: (ids) async => Resolver((mfr) => null, null, 1));
    await rig.nl.start(Page.home);
    await rig.clock.run(500);
    expect(rig.traces.where((t) => t.startsWith('adv resolver 1: 1 of 2 record(s) opened')), hasLength(1), reason: '${rig.traces}');
  });

  test('S9: a resolver that throws gives no hint, and the scan goes on', () async {
    final rig = Rig([const Rec('Y1', 1)], owner: {'B': 'Y1'}, build: (ids) async => Resolver((mfr) => throw StateError('x')));
    rig.radio.mfr['B'] = adv(1);
    await rig.nl.start(Page.home);
    await rig.clock.run(500);
    rig.radio.scanCtl.add('B');
    await rig.clock.run(2000);
    expect(rig.prober.probes, ['B×Y1'], reason: 'tried as an unknown address (Y1 has no memo)');
    expect(rig.nl.core.log.where((l) => l.contains(' like ')), isEmpty);
  });


  // ---- #255 cold start (design 255-coldstart-hint-design-v2.md §16) ------------------------------------------------
  // Two records; B is Y2's, C is Y1's. The scan reports B at 100 ms and C at 300 ms and NEVER again: the hints can
  // only come from re-feeding what was scanned when the resolver is installed (round-1 B1 of the design review).
  Future<(Rig, List<String>)> coldStart({required int buildMs, bool fail = false, bool never = false}) async {
    final built = Completer<void>();
    final rig = Rig([const Rec('Y1', 1), const Rec('Y2', 1)], owner: {'B': 'Y2', 'C': 'Y1'}, build: (ids) async {
      await built.future;
      if (fail) throw StateError('keystore');
      return byFirstByte(ids);
    });
    rig.radio.mfr['B'] = adv(2);
    rig.radio.mfr['C'] = adv(1);
    if (!never) rig.clock.after(Duration(milliseconds: buildMs), built.complete);
    await rig.nl.start(Page.home);
    await rig.clock.run(100);
    rig.radio.scanCtl.add('B');
    await rig.clock.run(200);
    rig.radio.scanCtl.add('C');
    return (rig, rig.prober.probes);
  }

  test('#255 T1: the resolver arrives at 500 ms; the addresses seen before it are re-fed -> no wrong pair is tried',
      () async {
    final (rig, probes) = await coldStart(buildMs: 500);
    await rig.clock.run(6000);
    expect(probes, isNotEmpty, reason: rig.nl.core.log.join('\n'));
    expect(probes.where((p) => p == 'B×Y1' || p == 'C×Y2'), isEmpty, reason: 'a guess was tried:\n${rig.nl.core.log.join('\n')}');
    expect(rig.nl.core.states['Y1']!.kind, Kind.read);
    expect(rig.nl.core.states['Y2']!.kind, Kind.read);
  });

  test('#255 T2: the resolver never comes: unknown addresses wait for the bound (600 + 300 x 2 = 1200 ms), then as today',
      () async {
    final (rig, probes) = await coldStart(buildMs: 0, never: true);
    await rig.clock.run(700); // t = 1000
    expect(probes, isEmpty, reason: 'inside the bound no unknown address is tried');
    await rig.clock.run(3000);
    expect(probes, isNotEmpty, reason: 'after the bound the scheduler tries unknown addresses as today');
  });

  test('#255 T3: the build fails: the wait ends at once', () async {
    final (rig, probes) = await coldStart(buildMs: 400, fail: true);
    await rig.clock.run(300); // t = 600: failed at 400, well inside the 1200 ms bound
    expect(probes, isNotEmpty, reason: 'a failed build ends the wait (fail-open to today)\n${rig.nl.core.log.join('\n')}');
  });

  test('#255 T5: dispose while waiting cancels the wait timer (no pump after dispose)', () async {
    final (rig, probes) = await coldStart(buildMs: 0, never: true);
    await rig.nl.dispose();
    await rig.clock.run(3000);
    expect(probes, isEmpty);
  });

  test('#255 T3b: a failed first build ends the wait; the rebuild after a record re-read never waits', () async {
    final (rig, probes) = await coldStart(buildMs: 400, fail: true);
    await rig.clock.run(300);
    expect(rig.nl.core.hintsPending, isFalse);
    expect(probes, isNotEmpty);
  });

  test('#255 T8: a page flow\'s own login (loginFor) is not held by the cold-start wait', () async {
    final built = Completer<void>(); // never completes: the wait lasts its whole bound (1200 ms for two records)
    final rig = Rig([const Rec('Y1', 1), const Rec('Y2', 1)], login: {'B': 'ok'}, build: (ids) async {
      await built.future;
      return byFirstByte(ids);
    });
    await rig.nl.start(Page.other);
    await rig.clock.run(100);
    final lease = (await rig.nl.acquire('建立網路', LeaseKind.session))!;
    LoginForResult? r;
    unawaited(rig.nl.loginFor(lease, 'Y1').then((x) => r = x));
    await rig.clock.run(300); // the flow's scan is listening
    rig.radio.scanCtl.add('B');
    await rig.clock.run(400); // t = 800, inside the wait
    expect(rig.nl.core.hintsPending, isTrue);
    expect(rig.loginProber.probes, ['B'], reason: 'loginFor tries the unknown address without waiting');
    expect(r?.end, LoginForEnd.ok);
    await r!.handoff!.close();
  });

  test('#255 code review M1: addresses of the scan before a lease are not re-fed into the round after it', () async {
    final rig = Rig([const Rec('Y1', 1)], owner: {'B': 'Y1'});
    rig.radio.mfr['B'] = adv(1);
    await rig.nl.start(Page.home);
    await rig.clock.run(100);
    rig.radio.scanCtl.add('B');
    await rig.clock.run(3000); // B read through its hint
    expect(rig.prober.probes, ['B×Y1']);
    final seenAt = rig.nl.core.lastSeen['B'];
    final lease = (await rig.nl.acquire('新增節點', LeaseKind.session))!; // the scan stops (_dropAll)
    await lease.release(); // records re-read -> a rebuild installs a resolver -> re-feed
    await rig.clock.run(200);
    expect(rig.nl.core.lastSeen['B'], seenAt, reason: 'a re-feed of the old scan would make B look seen now (its memo would not age)');
    await rig.clock.run(8000);
    expect(rig.prober.probes, ['B×Y1'], reason: 'B was not reported again after the lease: nothing may try it\n${rig.nl.core.log.join('\n')}');
  });
}
