// #255 bench finding (2026-12-05, card swap): a node that is up and near but no longer knows this phone ended as
// 「手機連不到…可能沒開機或太遠」. The core records that a scanned device answered a login made with the record
// without recognising it (NodeState.strangers); the node page adds what that may mean.
import 'package:batman_app/src/nodelink/core.dart';
import 'package:flutter_test/flutter_test.dart';

import 'sim.dart';

const s = 1000;

void main() {
  test('a device near answers but does not know the record -> 沒找到 with strangers', () {
    final w = World();
    w.dev('a1', mode: Mode.foreignUndecryptable); // the re-flashed node: it answers, the record does not open it
    final ph = w.phone('p', [const Rec('Y1', 1)]);
    ph.core.startup(0, Page.home);
    w.run(200 * s);
    final st = ph.core.states['Y1']!;
    expect((st.kind, st.why), (Kind.unreachable, Why.notFound), reason: ph.core.log.join('\n'));
    expect(st.strangers, isTrue, reason: ph.core.log.join('\n'));
    // it stays true in the rounds after (the address is not tried again for this record, the memo is what counts)
    w.run(400 * s);
    expect(ph.core.states['Y1']!.strangers, isTrue, reason: ph.core.log.join('\n'));
  });

  test('control: nothing near -> 沒找到 without strangers', () {
    final w = World();
    final ph = w.phone('p', [const Rec('Y1', 1)]);
    ph.core.startup(0, Page.home);
    w.run(200 * s);
    final st = ph.core.states['Y1']!;
    expect((st.kind, st.why, st.strangers), (Kind.unreachable, Why.notFound, false), reason: ph.core.log.join('\n'));
  });

  test('control: a device near that never answers -> without strangers', () {
    final w = World();
    w.dev('a1', mode: Mode.foreignSilent);
    final ph = w.phone('p', [const Rec('Y1', 1)]);
    ph.core.startup(0, Page.home);
    w.run(300 * s);
    expect(ph.core.states['Y1']!.strangers, isFalse, reason: ph.core.log.join('\n'));
  });

  test('the node is read again -> strangers is cleared', () {
    final w = World();
    w.dev('a1', mode: Mode.foreignUndecryptable);
    final d = w.dev('a2', id: 'Y1')..on = false;
    final ph = w.phone('p', [const Rec('Y1', 1)]);
    ph.core.startup(0, Page.home);
    w.run(200 * s);
    expect(ph.core.states['Y1']!.strangers, isTrue, reason: ph.core.log.join('\n'));
    d.on = true;
    w.run(500 * s);
    final st = ph.core.states['Y1']!;
    expect((st.kind, st.strangers), (Kind.read, false), reason: ph.core.log.join('\n'));
  });
}
