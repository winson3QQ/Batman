// #255 owner reset (docs/design/255-owner-reset.md §3.6; trace A5, A6, A8, A10): the 「恢復出廠設定」 page, its row on
// 「更多」, and the node page's 「再確認一次」. The request goes through the real OpSession and OwnerConsole over a fake
// session (op_session_test's Fx, owner_console_reset_test's ResetSession); the search and the removal are fakes here
// (their own tests: reset_check_test.dart, more_pages_test.dart 'removal').
//
// Negative controls (mutants, never committed; run 2026-12-05, results in the PR):
//   MW1 the page of a node in a network still shows the button  -> 'A6' fails
//   MW2 the recheck removes without the dialog                   -> 'A5: ... 取消 keeps the record' fails
//   MW3 the manual note is never shown                           -> 'A8' fails
//   MW4 the 「不是清除」 sentence dropped from the question          -> 'A10' fails
//   MW5 the node page never offers the recheck                   -> 'node page: ... when the node is not found' fails
//   MW6 the help page keeps the old sentence                     -> 'A10: the help page' fails
import 'package:batman_app/say.dart' show stripMarkers;
import 'package:batman_app/src/flows/owner_console.dart' show resetDoneLine;
import 'package:batman_app/src/flows/reset_flow.dart' show resetManualNote;
import 'package:batman_app/src/nodelink/app_link.dart';
import 'package:batman_app/src/nodelink/core.dart';
import 'package:batman_app/src/rust/frb_generated.dart';
import 'package:batman_app/ui/more_pages.dart';
import 'package:batman_app/ui/node_page.dart';
import 'package:batman_app/ui/reset_page.dart';
import 'package:batman_app/ui/settings_page.dart' show PhoneLostPage;
import 'package:batman_app/ui/ui_state.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import '../flows/op_session_test.dart' show Fx;
import '../flows/owner_console_reset_test.dart' show ResetSession;
import 'more_pages_test.dart' show Rust, read, view;
import 'pages_test.dart' show app, host, id;
import 'ui_state_test.dart' show MemStore;

class Fakes {
  Fakes(this.f, {this.found = true, this.removeErr});
  final Fx f;
  bool? found;
  String? removeErr;
  final log = <String>[];
  late final deps = ResetPageDeps(
    op: f.d,
    search: (budget, gone) async {
      log.add('search ${budget.inSeconds}');
      return found;
    },
    remove: () async {
      log.add('remove');
      return removeErr;
    },
  );
}

void main() {
  final rust = Rust();
  setUpAll(() => RustLib.initMock(api: rust));
  tearDown(AppLink.forgetForTest);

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

  /// the page over a base route (完成 after a removal goes back to the first route)
  Future<(Fakes, AppLink)> open(WidgetTester t,
      {bool member = false, bool recheck = false, bool? found = true, String? removeErr, bool viaNode = false}) async {
    final f = Fx(rust, make: ResetSession.new);
    final k = Fakes(f, found: found, removeErr: removeErr);
    final a = app();
    if (member) read(a, view(netId: 'ab12', canLeave: true));
    final ui = UiState(MemStore()..ids = [id]);
    await t.runAsync(ui.load);
    final page = ResetPage(app: a, ui: ui, id: id, recheck: recheck, deps: k.deps);
    await t.pumpWidget(host(Builder(
        builder: (c) => TextButton(
            onPressed: () => Navigator.of(c).push(MaterialPageRoute(
                builder: (_) => viaNode ? MorePage(app: a, ui: ui, id: id, resetDeps: k.deps) : page)),
            child: const Text('base')))));
    await t.tap(find.text('base'));
    await t.pump();
    await t.pump(const Duration(seconds: 1));
    return (k, a);
  }

  Future<void> close(WidgetTester t, AppLink a) async {
    a.link.dispose();
    await t.pumpWidget(const SizedBox());
  }

  testWidgets('A10: the question says what is forgotten, the networks, the QR, and that this is not a wipe', (t) async {
    final (k, a) = await open(t);
    expect(find.byKey(const Key('reset-title')), findsOneWidget);
    for (final l in resetAskLines) {
      expect(find.text(l), findsOneWidget);
    }
    expect(find.textContaining('這不是清除'), findsOneWidget);
    expect(find.textContaining('重新燒錄或換新卡'), findsOneWidget);
    expect(find.textContaining('請管理員換密碼'), findsOneWidget);
    expect(find.textContaining('QR 碼'), findsOneWidget);
    expect(find.byKey(const Key('reset-go')), findsOneWidget);
    expect(k.f.acq, isEmpty, reason: 'nothing happens before the button');
    expect(k.log, isEmpty);
    await close(t, a);
  });

  testWidgets('the 「更多」 row opens the page; 取消 sends nothing and comes back', (t) async {
    final (k, a) = await open(t, viaNode: true);
    expect(find.text('恢復出廠設定'), findsOneWidget);
    await t.ensureVisible(find.byKey(const Key('more-reset')));
    await t.tap(find.byKey(const Key('more-reset')));
    await t.pumpAndSettle();
    expect(find.byType(ResetPage), findsOneWidget);
    await t.tap(find.text('取消'));
    await t.pumpAndSettle();
    expect(find.byType(ResetPage), findsNothing);
    expect(find.byType(MorePage), findsOneWidget);
    expect(k.f.acq, isEmpty);
    expect(k.log, isEmpty);
    await close(t, a);
  });

  testWidgets('A6: a node that is in a network -> 「請先離開網路」, no button, nothing sent', (t) async {
    final (k, a) = await open(t, member: true);
    expect(find.byKey(const Key('reset-leave-first')), findsOneWidget);
    expect(find.text(resetLeaveFirst), findsOneWidget);
    expect(find.byKey(const Key('reset-go')), findsNothing);
    expect(find.text(resetAskLines.first), findsNothing);
    expect(k.f.acq, isEmpty);
    expect(k.log, isEmpty);
    await close(t, a);
  });

  testWidgets('A3: sent, the node proved itself -> the record is removed; 完成 goes back to the first page', (t) async {
    final (k, a) = await open(t);
    (k.f.rigs.first.session as ResetSession).searchS = 90;
    await t.tap(find.byKey(const Key('reset-go')));
    await settle(t, k.f);
    expect((k.f.rigs.first.session as ResetSession).asked, ['op/nonce', 'reset']);
    expect(k.log, ['search 90', 'remove']);
    expect(find.textContaining(stripMarkers(resetDoneLine)), findsOneWidget);
    expect(find.byKey(const Key('reset-manual')), findsNothing);
    await t.tap(find.byKey(const Key('reset-done')));
    await t.pumpAndSettle();
    expect(find.text('base'), findsOneWidget);
    expect(find.byType(ResetPage), findsNothing);
    await close(t, a);
  });

  testWidgets('A8: sent, the node was not found -> the record stays, and the page says what to do by hand', (t) async {
    final (k, a) = await open(t, found: false);
    await t.tap(find.byKey(const Key('reset-go')));
    await settle(t, k.f);
    expect(k.log, ['search 150']);
    expect(find.byKey(const Key('reset-manual')), findsOneWidget);
    expect(find.text(resetManualNote), findsOneWidget);
    expect(find.textContaining('再確認一次'), findsWidgets);
    expect(find.textContaining(stripMarkers(resetDoneLine)), findsNothing);
    await close(t, a);
  });

  testWidgets('A2: a refusal that changed nothing -> its line, no search, no removal, no manual note', (t) async {
    final (k, a) = await open(t);
    (k.f.rigs.first.session as ResetSession)
      ..searchS = 0
      ..detail = '[REQ_FAIL] 恢復出廠沒有成功：節點的儲存有問題';
    await t.tap(find.byKey(const Key('reset-go')));
    await settle(t, k.f);
    expect(k.log, isEmpty);
    expect(find.textContaining('節點的儲存有問題'), findsOneWidget);
    expect(find.textContaining('REQ_FAIL'), findsNothing, reason: 'markers are not shown');
    expect(find.byKey(const Key('reset-manual')), findsNothing);
    await close(t, a);
  });

  testWidgets('proven, but the removal failed -> the removal\'s line; 完成 goes back one page only', (t) async {
    final (k, a) = await open(t, removeErr: '沒有辦法先留一份副本，所以沒有移除。紀錄維持原樣。');
    await t.tap(find.byKey(const Key('reset-go')));
    await settle(t, k.f);
    expect(k.log, ['search 150', 'remove']);
    expect(find.textContaining('沒有辦法先留一份副本'), findsOneWidget);
    expect(find.textContaining(stripMarkers(resetDoneLine)), findsNothing);
    await close(t, a);
  });

  testWidgets('A5: 「再確認一次」 sends nothing; found -> it asks first, 取消 keeps the record', (t) async {
    final (k, a) = await open(t, recheck: true);
    await t.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
    await t.pumpAndSettle();
    expect(k.log, ['search 30']);
    expect(k.f.acq, isEmpty, reason: 'no request, no login');
    expect(find.byKey(const Key('remove-title')), findsOneWidget);
    expect(find.textContaining('節點回報它已經恢復出廠。'), findsOneWidget);
    expect(find.textContaining('要再新增，用機身上的 QR 碼。'), findsOneWidget);
    expect(find.textContaining('重新燒錄'), findsNothing, reason: 'a reset node needs no re-flash');
    await t.tap(find.descendant(of: find.byType(AlertDialog), matching: find.text('取消')));
    await t.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
    await t.pumpAndSettle();
    expect(k.log, ['search 30']);
    expect(find.textContaining(stripMarkers(resetDoneLine)), findsNothing);
    await close(t, a);
  });

  testWidgets('A5: 「再確認一次」, found and 移除 -> removed, back to the first page', (t) async {
    final (k, a) = await open(t, recheck: true);
    await t.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
    await t.pumpAndSettle();
    await t.tap(find.widgetWithText(FilledButton, '移除'));
    await t.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
    await t.pumpAndSettle();
    expect(k.log, ['search 30', 'remove']);
    expect(find.textContaining(stripMarkers(resetDoneLine)), findsOneWidget);
    await t.tap(find.byKey(const Key('reset-done')));
    await t.pumpAndSettle();
    expect(find.text('base'), findsOneWidget);
    await close(t, a);
  });

  // #255 (reproduced on the chip node 2026-12-12: its helper stopped, the node still valid and still this phone's):
  // 「再確認一次」 that proves nothing must not point the owner at 「從這支手機移除這台節點」 — the owner did not reset
  // anything here, and a node that is only not serving is still theirs. Negative control: the note shown whenever
  // the search ran (as before) -> FAIL.
  testWidgets('A5 / A8: 「再確認一次」 and not found -> no question, nothing removed, no removal hint', (t) async {
    final (k, a) = await open(t, recheck: true, found: false);
    await t.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
    await t.pumpAndSettle();
    expect(k.log, ['search 30']);
    expect(find.byKey(const Key('remove-title')), findsNothing);
    expect(find.byKey(const Key('reset-manual')), findsNothing);
    expect(find.textContaining('移除'), findsNothing);
    expect(find.text('沒有找到已恢復出廠的這台節點。手機裡的紀錄沒有改動。'), findsOneWidget);
    expect(find.textContaining('不確定有沒有完成'), findsNothing, reason: 'nothing was being done here');
    await close(t, a);
  });

  testWidgets('A10: the help page (換手機／手機遺失) says where the reset is and that it is not a wipe', (t) async {
    await t.pumpWidget(host(const PhoneLostPage()));
    expect(find.textContaining('節點頁「更多」裡的「恢復出廠設定」會讓節點忘記這支手機'), findsOneWidget);
    expect(find.textContaining('它不是清除'), findsOneWidget);
    expect(find.textContaining('這一版沒有「恢復出廠設定」'), findsNothing);
  });

  testWidgets('#255 owner 2026-12-16: the lost-phone page covers the leader\'s own phone and the way back per kind of node', (t) async {
    await t.pumpWidget(host(const PhoneLostPage()));
    expect(find.textContaining('隊長的手機遺失：這一版只有隊長一位管理者'), findsOneWidget);
    expect(find.textContaining('有安全晶片的節點，機身上的 QR 燒錄後仍然可以用'), findsOneWidget);
    expect(find.textContaining('沒有晶片的節點燒錄後是新的身分'), findsOneWidget);
    expect(find.textContaining('之後的版本會加上多位管理者'), findsOneWidget);
    // the old sentence said every reflashed node gets a new QR — wrong for a node with the chip
    expect(find.textContaining('燒完是新的身分和新的 QR'), findsNothing);
  });

  for (final why in [Why.notFound, Why.refused]) {
    testWidgets('node page: 「再確認一次」 ${why == Why.notFound ? 'when the node is not found' : 'not for another reason'}', (t) async {
      final a = app();
      a.link.core.states[id]!
        ..kind = Kind.unreachable
        ..why = why
        ..last = why == Why.notFound ? Concl.notFound : Concl.reason;
      await t.pumpWidget(host(NodePage(app: a, id: id, ui: UiState(MemStore()))));
      expect(find.byKey(const Key('node-recheck')), why == Why.notFound ? findsOneWidget : findsNothing);
      await close(t, a);
    });
  }
}
