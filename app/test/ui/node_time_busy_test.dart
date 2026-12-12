// #255 (moved from #174, 174-rtc-trace.md:185): 「校正時間」 while the node applies a change. time/set answers E_BUSY:
// the row shows no sentence and cannot be tapped again; the time is owed (TimeAuto, test/flows/time_set_test.dart).
// Negative control: `timeBusy()` always false -> FAIL (the busy line is shown).
import 'package:batman_app/src/flows/time_set.dart';
import 'package:batman_app/src/nodelink/core.dart';
import 'package:batman_app/src/rust/frb_generated.dart';
import 'package:batman_app/ui/node_page.dart';
import 'package:batman_app/ui/ui_state.dart';
import 'package:batman_app/ui/widgets.dart' show BatRow;
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import '../flows/op_session_test.dart' show Fx;
import '../flows/time_set_test.dart' show TSession, answers, busy;
import '../support/fake_node.dart' as nus show FakeRust;
import 'pages_test.dart' show app, host, id, sv;
import 'ui_state_test.dart' show MemStore;

void main() {
  final rust = nus.FakeRust();
  setUpAll(() => RustLib.initMock(api: rust));
  // long: the retry must not fire inside this test (2026-12-12, CI: with 300 ms a slow runner let the refresh and the
  // resend happen before the expects, and the row was back to 「校正時間」). The page cancels its timer when it goes.
  setUp(() => timeBusyRetry = const Duration(hours: 1));
  tearDown(() {
    timeBusyRetry = const Duration(seconds: 10);
    answers.clear();
  });

  Future<void> settle(WidgetTester t, Fx f) async {
    for (var i = 0; i < 6; i++) {
      await t.runAsync(() async {
        for (final r in f.rigs) {
          await r.clock.run(500);
        }
      });
      await t.pump(const Duration(milliseconds: 100));
    }
  }

  testWidgets('a busy node: no sentence, the row is off, one time/set', (t) async {
    answers.add(busy);
    final f = Fx(rust, logins: 2, make: TSession.new);
    final a = app();
    a.link.core.states[id]!
      ..kind = Kind.read
      ..view = 'green'
      ..readAt = a.link.now()
      ..extra = sv('green')
      ..last = Concl.read;
    await t.pumpWidget(host(NodePage(app: a, id: id, ui: UiState(MemStore()), deps: f.d)));
    await t.pump();
    BatRow row() => t.widget<BatRow>(find.byKey(const Key('node-time')));
    expect(row().title, '校正時間');
    await t.ensureVisible(find.byKey(const Key('node-time')));
    await t.tap(find.byKey(const Key('node-time')));
    await settle(t, f);
    expect((f.rigs.first.session as TSession).asked, ['time/set']);
    expect(find.textContaining('忙碌'), findsNothing);
    expect(find.textContaining('沒有成功'), findsNothing);
    expect(row().onTap, isNull, reason: 'owed: not tapped again');
    expect(row().title, '正在校正時間…');
    await t.pumpWidget(const SizedBox()); // the page goes: its retry timer is cancelled (no pending timer left)
  });
}
