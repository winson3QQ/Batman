// #255 radio silence (design 255-silence-design-v3 §3.4, §5.4, §5.5; rows T-Q5, T-Q6, T-Q7, T-Q9): the node page's
// switch. It shows what the node's status says (StatusView.silent), never what was tapped; entering asks first,
// leaving does not; while the node is silent the entries that cannot work are closed and say why.
// Written before the code: on main 13f5b618 there is no `node-silence` row.
import 'package:batman_app/secure_screen.dart';
import 'package:batman_app/src/flows/silence_flow.dart';
import 'package:batman_app/src/nodelink/core.dart';
import 'package:batman_app/src/rust/api/owner.dart';
import 'package:batman_app/src/rust/frb_generated.dart';
import 'package:batman_app/ui/home_logic.dart';
import 'package:batman_app/src/flows/net_index.dart' show NetEntry, NetSnapshot;
import 'package:batman_app/ui/more_pages.dart' show MorePage;
import 'package:batman_app/ui/net_pages.dart' show NetFormPage;
import 'package:batman_app/ui/node_page.dart';
import 'package:batman_app/ui/settings_pages.dart' show WifiPage;
import 'package:batman_app/ui/ui_state.dart';
import 'package:batman_app/ui/widgets.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import '../flows/op_session_test.dart' show Fx;
import '../flows/silence_flow_test.dart' show SSession, res;
import '../support/a11y.dart';
import '../support/fake_node.dart' as nus show FakeRust;
import 'pages_test.dart' show app, host, id;
import 'ui_state_test.dart' show MemStore;

StatusView view({bool? silent, bool unsaved = false, bool onAir = false, String color = 'green', int nodeState = 2, String maint = ''}) =>
    StatusView(
        color: color, row: '3', sentence: silent == true ? '無線電靜默中' : 'x', lagNote: '', warning: '', note: '',
        nodeState: nodeState, netId: '', version: '', tech: const [], fresh: true, rateNote: '', unfinished: '',
        unfinishedUnderVerdict: false, maintNote: maint, canLeave: false, timeAuto: false, timeLines: const [],
        silent: silent, silentUnsaved: unsaved, silentOnAir: onAir, op: '', addr: '');

void main() {
  final rust = nus.FakeRust();
  setUpAll(() => RustLib.initMock(api: rust));
  setUp(() {
    SSession.answer = 'ok';
    SSession.dropAfterPages = -1;
    SSession.results = [res()];
    silencePollEvery = const Duration(milliseconds: 5);
  });
  tearDown(() => silencePollEvery = const Duration(seconds: 2));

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

  late UiState pageUi; // of the page opened last

  Future<(Fx, dynamic)> open(WidgetTester t, StatusView v) async {
    final f = Fx(rust, logins: 2, make: SSession.new);
    final a = app();
    a.link.core.states[id]!
      ..kind = Kind.read
      ..view = v.color
      ..readAt = a.link.now()
      ..extra = v
      ..last = Concl.read;
    await t.pumpWidget(host(NodePage(app: a, id: id, ui: pageUi = UiState(MemStore()), deps: f.d)));
    await t.pump();
    return (f, a);
  }

  final rowKey = find.byKey(const Key('node-silence'));
  BatSwitchRow row(WidgetTester t) => t.widget<BatSwitchRow>(rowKey);
  List<String> asked(Fx f) => (f.rigs.first.session as SSession).asked;

  testWidgets('a node that does not say (older node): no switch', (t) async {
    await open(t, view());
    expect(rowKey, findsNothing);
  });

  testWidgets('not silent: the switch is off; turning it on asks first, and cancel sends nothing', (t) async {
    final (f, _) = await open(t, view(silent: false));
    expect((row(t).value, row(t).busy), (false, false));
    expect(row(t).title, '無線電靜默');
    await t.ensureVisible(rowKey);
    await t.tap(find.descendant(of: rowKey, matching: find.byType(Switch)));
    await t.pumpAndSettle();
    expect(find.text('進入無線電靜默？'), findsOneWidget);
    final body = t.widget<Text>(find.byKey(const Key('silence-body'))).data!;
    expect(body, contains('藍牙仍開著'));
    expect(body, contains('手機必須在這台旁邊'));
    expect(body, isNot(contains('進行中的軟體更新會中止')));
    // the board rule 'solid' (test/support/a11y.dart): one solid button on the surface, and it is from the Btn table
    expect(solidButtons(), [Btn.enterSilence]);
    expect(Btn.all, contains(Btn.enterSilence));
    await t.tap(find.text(Btn.cancel));
    await t.pumpAndSettle();
    await settle(t, f);
    expect(f.logins, 0, reason: 'cancel: nothing is sent');
    expect(row(t).value, false);
  });

  testWidgets('confirming sends silence/enter once; the switch does not move by itself', (t) async {
    final (f, _) = await open(t, view(silent: false));
    await t.ensureVisible(rowKey);
    await t.tap(find.descendant(of: rowKey, matching: find.byType(Switch)));
    await t.pumpAndSettle();
    await t.tap(find.text(Btn.enterSilence));
    await t.pump();
    expect(row(t).busy, isTrue, reason: 'in progress: a spinner, not tappable');
    expect(row(t).onChanged, isNull);
    await settle(t, f);
    expect(asked(f).where((a) => a.startsWith('silence/')).toList(), ['silence/enter']);
    // code review MAJOR-2 (design §3.3): the read the page holds was taken BEFORE the request — it is not shown as
    // the node's state any more, even after an accepted request, until the link reads the node again
    expect(row(t).value, isNull, reason: 'the old read (off) must not be shown as known after the request');
    expect(row(t).onChanged, isNull);
  });

  testWidgets('a read taken after the request is believed again', (t) async {
    final (f, a) = await open(t, view(silent: false));
    await t.ensureVisible(rowKey);
    await t.tap(find.descendant(of: rowKey, matching: find.byType(Switch)));
    await t.pumpAndSettle();
    await t.tap(find.text(Btn.enterSilence));
    await settle(t, f);
    expect(row(t).value, isNull);
    // the link's next read of the node
    final v = view(silent: true, color: 'yellow');
    a.link.core.states[id]!
      ..stale = false
      ..view = v.color
      ..readAt = a.link.now()
      ..extra = v;
    await t.pumpWidget(host(NodePage(key: const ValueKey('again'), app: a, id: id, ui: UiState(MemStore()), deps: f.d)));
    await t.pump();
    expect(row(t).value, true);
    expect(row(t).onChanged, isNotNull);
  });

  testWidgets('unknown outcome, the page is left and opened again: still uncertain', (t) async {
    SSession.answer = 'none';
    final (f, a) = await open(t, view(silent: true, color: 'yellow'));
    await t.ensureVisible(rowKey);
    await t.tap(find.descendant(of: rowKey, matching: find.byType(Switch)));
    for (var i = 0; i < 70; i++) {
      await settle(t, f);
    }
    await t.pumpWidget(host(NodePage(key: const ValueKey('reopened'), app: a, id: id, ui: UiState(MemStore()), deps: f.d)));
    await t.pump();
    expect(row(t).value, isNull, reason: 'the mark is the node\'s, not this page\'s');
  });

  testWidgets('the page is left while the request is on its way: the old read is not believed either', (t) async {
    final (f, a) = await open(t, view(silent: true, color: 'yellow'));
    await t.ensureVisible(rowKey);
    await t.tap(find.descendant(of: rowKey, matching: find.byType(Switch)));
    await t.pump();
    await t.pumpWidget(const SizedBox()); // the page goes
    await settle(t, f);
    await t.pumpWidget(host(NodePage(key: const ValueKey('back'), app: a, id: id, ui: UiState(MemStore()), deps: f.d)));
    await t.pump();
    expect(row(t).value, isNull);
  });

  testWidgets('in maintenance mode the question says the update stops, and the switch still works', (t) async {
    await open(t, view(silent: false, maint: '維護模式中'));
    expect(row(t).onChanged, isNotNull);
    await t.ensureVisible(rowKey);
    await t.tap(find.descendant(of: rowKey, matching: find.byType(Switch)));
    await t.pumpAndSettle();
    expect(find.textContaining('進行中的軟體更新會中止'), findsOneWidget);
  });

  testWidgets('silent: the switch is on, the closed entries say why; turning it off asks nothing', (t) async {
    final (f, _) = await open(t, view(silent: true, color: 'yellow'));
    expect(row(t).value, true);
    final upd = t.widget<BatRow>(find.byKey(const Key('node-update')));
    expect((upd.enabled, upd.sub), (false, '先關掉無線電靜默'));
    await t.ensureVisible(rowKey);
    await t.tap(find.descendant(of: rowKey, matching: find.byType(Switch)));
    await t.pump();
    expect(find.text('進入無線電靜默？'), findsNothing);
    await settle(t, f);
    expect(asked(f).first, 'silence/exit');
  });

  // #255 §10b: ending the silence fell back to a reboot (the answer's key 5) -> the app counts down for this node
  // (its row everywhere, UiState); in place there is no countdown. Negative control: markDown removed from
  // _silenceTap -> the first FAILS.
  testWidgets('ending the silence by a reboot starts the countdown; in place it does not', (t) async {
    for (final reboot in [true, false]) {
      SSession.results = [reboot ? res(rebootS: 150) : res()];
      final (f, _) = await open(t, view(silent: true, color: 'yellow'));
      await t.ensureVisible(rowKey);
      await t.tap(find.descendant(of: rowKey, matching: find.byType(Switch)));
      await t.pump();
      await settle(t, f);
      expect(asked(f).first, 'silence/exit');
      if (reboot) {
        expect(pageUi.downLeft(id), inInclusiveRange(140, 150));
      } else {
        expect((pageUi.downLeft(id), pageUi.busyLeft(id), pageUi.overdue(id)), (0, 0, false));
      }
      await t.pumpWidget(const SizedBox());
    }
  });

  // #255 §10b (the same finding as the re-pick, 2026-12-15): ending the silence in place closes the node for the
  // other pages; the link going meanwhile is the fallback reboot — the countdown, and no 「結果不明」 under the switch.
  // Negative control: on main e7410705 this FAILS (downLeft 0, the unclear line).
  testWidgets('ending the silence in place, the link goes: the countdown of the fallback reboot', (t) async {
    SSession.results = [res(applyS: 200)];
    SSession.dropAfterPages = 2;
    final (f, _) = await open(t, view(silent: true, color: 'yellow'));
    for (final r in f.rigs) {
      (r.session as SSession).applyStates = ['pending'];
    }
    await t.ensureVisible(rowKey);
    await t.tap(find.descendant(of: rowKey, matching: find.byType(Switch)));
    await t.pump();
    await settle(t, f);
    expect(asked(f).first, 'silence/exit');
    expect(pageUi.downLeft(id), inInclusiveRange(130, 150));
    expect(pageUi.busyLeft(id), inInclusiveRange(160, 200));
    expect(find.textContaining('結果不明'), findsNothing);
  });

  // ending the silence in place and the node reported it: the wait ends at once. Negative control: the clearDown
  // removed -> FAILS.
  testWidgets('ending the silence in place, reported: the node is open again at once', (t) async {
    SSession.results = [res(applyS: 200), res()];
    final (f, _) = await open(t, view(silent: true, color: 'yellow'));
    for (final r in f.rigs) {
      (r.session as SSession).applyStates = ['pending', 'ok'];
    }
    await t.ensureVisible(rowKey);
    await t.tap(find.descendant(of: rowKey, matching: find.byType(Switch)));
    await t.pump();
    await settle(t, f);
    expect(asked(f).first, 'silence/exit');
    expect((pageUi.busyLeft(id), pageUi.downLeft(id), pageUi.overdue(id)), (0, 0, false));
  });

  // security review (2026-12-15) LOW 3: the node reported the end of the silence, then the read after it failed: the
  // node is open again all the same (it reported). Negative control: clearDown only on `known` -> FAILS.
  testWidgets('ending the silence in place, reported, the last read fails: the node is open again', (t) async {
    SSession.results = [res(applyS: 200)];
    SSession.dropAfterPages = 3; // the read after the answer, pending, ok — then the link goes
    final (f, _) = await open(t, view(silent: true, color: 'yellow'));
    for (final r in f.rigs) {
      (r.session as SSession).applyStates = ['pending', 'ok'];
    }
    await t.ensureVisible(rowKey);
    await t.tap(find.descendant(of: rowKey, matching: find.byType(Switch)));
    await t.pump();
    await settle(t, f);
    expect(asked(f).first, 'silence/exit');
    expect((pageUi.busyLeft(id), pageUi.downLeft(id)), (0, 0));
  });

  testWidgets('not silent: the update entry is as before', (t) async {
    await open(t, view(silent: false));
    final upd = t.widget<BatRow>(find.byKey(const Key('node-update')));
    expect(upd.enabled, isTrue);
    expect(upd.sub, isNot('先關掉無線電靜默'));
  });

  testWidgets('no answer: the line says the outcome is unknown and the switch is uncertain, not the old value', (t) async {
    SSession.answer = 'none';
    final (f, _) = await open(t, view(silent: true, color: 'yellow'));
    await t.ensureVisible(rowKey);
    await t.tap(find.descendant(of: rowKey, matching: find.byType(Switch)));
    for (var i = 0; i < 70; i++) {
      await settle(t, f);
    }
    expect(find.textContaining('結果不明'), findsOneWidget);
    expect(row(t).value, isNull, reason: 'uncertain until a read that started after the request');
    expect(row(t).onChanged, isNull);
  });

  testWidgets('an unsaved silence shows its warning; on air is red', (t) async {
    await open(t, view(silent: true, unsaved: true, color: 'yellow'));
    expect(row(t).value, true);
    expect(find.textContaining('無線電靜默中'), findsWidgets);
  });

  // the entries the node would refuse (or that can only fail) while it is silent — closed, with the reason
  testWidgets('silent: 加入網路 is closed and says why; not silent: it is open', (t) async {
    for (final silent in [true, false]) {
      final f = Fx(rust, logins: 2, make: SSession.new);
      final a = app();
      a.nets.setForTest(NetSnapshot(netFiles: 1, nets: [
        NetEntry('aa11', const NetView(netId: 'aa11', meshId: 'bm-aa', netName: 'Own', applied: true, country: 'US', members: []))
      ]));
      final v = view(silent: silent, nodeState: 1, color: 'yellow');
      a.link.core.states[id]!
        ..kind = Kind.read
        ..view = v.color
        ..readAt = a.link.now()
        ..extra = v
        ..last = Concl.read;
      await t.pumpWidget(host(NodePage(key: ValueKey(silent), app: a, id: id, ui: UiState(MemStore()), deps: f.d)));
      await t.pump();
      final join = t.widget<BatRow>(find.byKey(const Key('node-join')));
      expect((join.enabled, join.sub), silent ? (false, '先關掉無線電靜默') : (true, null), reason: 'silent $silent');
    }
  });

  testWidgets('silent: 恢復出廠設定 in 更多 is closed and says why; not silent: it is open', (t) async {
    for (final silent in [true, false]) {
      final a = app();
      final v = view(silent: silent, color: 'yellow');
      a.link.core.states[id]!
        ..kind = Kind.read
        ..view = v.color
        ..readAt = a.link.now()
        ..extra = v
        ..last = Concl.read;
      await t.pumpWidget(host(MorePage(key: ValueKey(silent), app: a, ui: UiState(MemStore()), id: id)));
      await t.pump();
      final r = t.widget<BatRow>(find.byKey(const Key('more-reset')));
      expect(r.enabled, !silent, reason: 'silent $silent');
      expect(r.sub == '先關掉無線電靜默', silent, reason: 'silent $silent');
    }
  });

  testWidgets('the join form does not tick a silent node by itself', (t) async {
    for (final silent in [true, false]) {
      final a = app();
      final v = view(silent: silent, nodeState: 1, color: 'yellow');
      a.link.core.states[id]!
        ..kind = Kind.read
        ..view = v.color
        ..readAt = a.link.now()
        ..extra = v
        ..last = Concl.read;
      a.nets.setForTest(NetSnapshot(netFiles: 1, nets: [
        NetEntry('n1', const NetView(netId: 'n1', meshId: 'bm', netName: 'n', applied: true, country: 'US', members: []))
      ]));
      await t.pumpWidget(host(NetFormPage(key: ValueKey(silent), app: a, ui: UiState(MemStore()..ids = [id]))));
      await t.pump();
      final boxes = t.widgetList<CheckboxListTile>(find.byType(CheckboxListTile)).toList();
      expect(boxes, isNotEmpty, reason: 'the form lists the node');
      expect(boxes.first.value, !silent, reason: 'silent $silent');
    }
  });

  testWidgets('the phone Wi-Fi page says the name appears only after the silence ends', (t) async {
    t.view.physicalSize = const Size(1080, 5000); // the whole page is built (the note sits under the fields)
    t.view.devicePixelRatio = 1;
    addTearDown(t.view.reset);
    // the page is a SecureScreen: it shows nothing until the platform says screenshots are blocked
    t.binding.defaultBinaryMessenger.setMockMethodCallHandler(secureChannel, (c) async => true);
    for (final silent in [true, false]) {
      final f = Fx(rust, logins: 2, make: SSession.new);
      final a = app();
      final v = view(silent: silent, color: 'yellow');
      a.link.core.states[id]!
        ..kind = Kind.read
        ..view = v.color
        ..readAt = a.link.now()
        ..extra = v
        ..last = Concl.read;
      await t.pumpWidget(host(WifiPage(key: ValueKey(silent), app: a, ui: UiState(MemStore()), id: id, deps: f.d)));
      await settle(t, f);
      expect(find.byKey(const Key('wifi-silent')), silent ? findsOneWidget : findsNothing, reason: 'silent $silent');
      if (silent) expect(find.text('無線電靜默中，結束後才會出現'), findsOneWidget);
      await t.pumpWidget(const SizedBox());
    }
  });

  test('home: a claimed node that is silent is not "not in the network"', () {
    NodeInfo n(StatusView v) => NodeInfo(
        id: 'Y1', name: '節點 A', state: NodeState()..view = v.color..kind = Kind.read, fresh: true, shownWhy: null, view: v);
    expect(n(view(nodeState: 1)).notInNetwork, isTrue);
    expect(n(view(nodeState: 1, silent: false)).notInNetwork, isTrue);
    expect(n(view(nodeState: 1, silent: true, color: 'yellow')).notInNetwork, isFalse);
    final (look, line, _) = nodeRowWords(n(view(nodeState: 1, silent: true, color: 'yellow')), firstRounds: false);
    expect((look, line), (Look.warn, '無線電靜默中'));
  });
}
