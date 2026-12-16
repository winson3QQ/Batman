// #463 「換一個位址」 on the node's 「更多」 page (owner 2026-12-13: first card, under 國家; trace 463-trace.md §9 A2,
// A3). The row shows the node's own address and is closed, with the reason, while the node applies a change; the page
// names the consequence (the TAK server) and its result is the address the node reports afterwards.
// Negative control: before the code there was no row (more-repick), no page and no repickFlow.
import 'package:batman_app/src/flows/repick_flow.dart' show repickPollEvery;
import 'package:batman_app/src/nodelink/app_link.dart';
import 'package:batman_app/src/nodelink/core.dart';
import 'package:batman_app/src/rust/api/owner.dart' show RepickResult, StatusView;
import 'package:batman_app/src/rust/frb_generated.dart';
import 'package:batman_app/ui/more_pages.dart';
import 'package:batman_app/ui/repick_page.dart';
import 'package:batman_app/ui/ui_state.dart';
import 'package:batman_app/ui/widgets.dart' show Btn;
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import '../flows/op_session_test.dart' show Fx;
import '../flows/repick_flow_test.dart' show RSession;
import '../support/fake_node.dart' as nus show FakeRust;
import 'pages_test.dart' show app, host, id;
import 'ui_state_test.dart' show MemStore;

StatusView viewA(String addr) => StatusView(
    color: 'green',
    row: '3',
    sentence: '已連上隊伍網路',
    lagNote: '',
    warning: '',
    note: '',
    nodeState: 2,
    netId: '',
    version: 'v',
    tech: const [],
    fresh: true,
    rateNote: '',
    unfinished: '',
    unfinishedUnderVerdict: false,
    maintNote: '',
    canLeave: true,
    timeAuto: false,
    timeLines: const [],
    silentUnsaved: false,
    silentOnAir: false,
    op: '',
    addr: addr);

void readA(AppLink a, StatusView v) => a.link.core.states[id]!
  ..kind = Kind.read
  ..view = 'green'
  ..readAt = a.link.now()
  ..extra = v
  ..last = Concl.read;

void main() {
  final rust = nus.FakeRust();
  setUpAll(() => RustLib.initMock(api: rust));
  setUp(() {
    RSession.answer = 'ok';
    RSession.result = const RepickResult(addr: '10.41.72.239', applyS: 200, rebootS: -1);
    RSession.addrs = ['10.41.72.239'];
    RSession.dropAfterPages = -1;
    repickPollEvery = const Duration(milliseconds: 5);
  });
  tearDown(() {
    repickPollEvery = const Duration(seconds: 2);
    AppLink.forgetForTest();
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

  testWidgets('the row: on the 更多 page with the node\'s own address; closed while the node applies a change', (t) async {
    final a = app();
    readA(a, viewA('10.41.167.68'));
    final ui = UiState(MemStore());
    await t.pumpWidget(host(MorePage(app: a, ui: ui, id: id)));
    expect(find.byKey(const Key('more-repick')), findsOneWidget);
    expect(find.text(Btn.repick), findsOneWidget);
    expect(find.text('現在 10.41.167.68'), findsOneWidget);
    ui.markApply(id, 60);
    await t.pumpWidget(const SizedBox());
    await t.pumpWidget(host(MorePage(app: a, ui: ui, id: id)));
    expect(find.text(awayLocked), findsWidgets, reason: 'closed with the reason, like the reset');
  });

  testWidgets('the page: the sentence names the TAK server; one tap ends with the address read back', (t) async {
    final f = Fx(rust, logins: 2, make: RSession.new);
    final a = app();
    readA(a, viewA('10.41.167.68'));
    await t.pumpWidget(host(RepickPage(app: a, ui: UiState(MemStore()), id: id, deps: f.d)));
    expect(find.textContaining('TAK'), findsOneWidget);
    expect(find.text('現在的位址 10.41.167.68'), findsOneWidget);
    (f.rigs.first.session as RSession).applyStates = ['ok'];
    await t.tap(find.widgetWithText(FilledButton, Btn.repick));
    await settle(t, f);
    expect(find.text('新位址 10.41.72.239'), findsOneWidget);
    expect((f.rigs.first.session as RSession).asked.first, 'addr/repick');
  });

  testWidgets('the page: refused -> the node\'s line, no new address', (t) async {
    RSession.answer = 'refused';
    final f = Fx(rust, logins: 2, make: RSession.new);
    final a = app();
    readA(a, viewA('10.41.167.68'));
    await t.pumpWidget(host(RepickPage(app: a, ui: UiState(MemStore()), id: id, deps: f.d)));
    await t.tap(find.widgetWithText(FilledButton, Btn.repick));
    await settle(t, f);
    expect(find.textContaining('靜默中'), findsOneWidget);
    expect(find.textContaining('新位址'), findsNothing);
  });

  // #255 §10b (real-device finding 2026-12-14, 47ee): while the node applies the address in place it is closed for the
  // other pages (reset, removal) with no countdown; when the link goes meanwhile it is on its fallback reboot — the
  // countdown (at most downDefaultS) and still closed for the apply's own limit, and the page says where it is going,
  // not 「結果不明」. Negative control: on main e7410705 both FAIL (busyLeft 0; the unclear line, downLeft 0).
  testWidgets('applying in place: the node is closed for the other pages, no countdown', (t) async {
    final f = Fx(rust, logins: 2, make: RSession.new);
    final a = app();
    readA(a, viewA('10.41.167.68'));
    final ui = UiState(MemStore());
    await t.pumpWidget(host(RepickPage(app: a, ui: ui, id: id, deps: f.d)));
    (f.rigs.first.session as RSession).applyStates = ['pending'];
    await t.tap(find.widgetWithText(FilledButton, Btn.repick));
    await settle(t, f);
    expect(find.text('節點正在換位址…'), findsOneWidget);
    expect((ui.busyLeft(id) > 150, ui.downLeft(id)), (true, 0));
    await t.pumpWidget(const SizedBox());
    await settle(t, f);
  });

  testWidgets('the link goes while the node applies: the countdown of its fallback reboot; never 結果不明', (t) async {
    RSession.dropAfterPages = 2;
    final f = Fx(rust, logins: 2, make: RSession.new);
    final a = app();
    readA(a, viewA('10.41.167.68'));
    final ui = UiState(MemStore());
    await t.pumpWidget(host(RepickPage(app: a, ui: ui, id: id, deps: f.d)));
    (f.rigs.first.session as RSession).applyStates = ['pending'];
    await t.tap(find.widgetWithText(FilledButton, Btn.repick));
    await settle(t, f);
    expect(find.text('節點重新開機後會換到 10.41.72.239'), findsOneWidget);
    expect(find.textContaining('結果不明'), findsNothing);
    expect(ui.downLeft(id), inInclusiveRange(130, 150), reason: 'downDefaultS, not the whole 200 s');
    expect(ui.busyLeft(id), inInclusiveRange(160, 200), reason: 'closed for the apply\'s own limit');
  });

  // the node reported the in-place apply: the wait ends at once, as on the settings pages (setAndReadBack clearDown).
  // Negative control: the clearDown removed -> FAILS (busyLeft still ~200).
  testWidgets('applied in place and reported: the node is open again at once', (t) async {
    final f = Fx(rust, logins: 2, make: RSession.new);
    final a = app();
    readA(a, viewA('10.41.167.68'));
    final ui = UiState(MemStore());
    await t.pumpWidget(host(RepickPage(app: a, ui: ui, id: id, deps: f.d)));
    (f.rigs.first.session as RSession).applyStates = ['pending', 'ok'];
    await t.tap(find.widgetWithText(FilledButton, Btn.repick));
    await settle(t, f);
    expect(find.text('新位址 10.41.72.239'), findsOneWidget);
    expect((ui.busyLeft(id), ui.downLeft(id), ui.overdue(id)), (0, 0, false));
  });
}
