// #255 radio owner design v3 §10b / §8 (checklist ⑦ 「套用退回重開時的倒數與鎖定」): what the app shows and closes
// while a node is away for a change the app sent, and afterwards.
//   - the countdown 「重開中，約 N 秒後回來」 only for a reboot (the answer's key 5, or the link going during an
//     in-place apply); an apply in place has no countdown;
//   - while either runs: 恢復出廠設定 and 移除 are closed, and nothing invites a re-claim;
//   - the node reports `failed(reboot)` (S5′) -> 「請將節點斷電重開」, never a hint to remove a node the phone owns;
//   - the window passed and the node was not read again -> says so, with the same next step.
// Negative controls: in the PR (each rule switched off in turn -> the test named there FAILS).
import 'package:batman_app/src/nodelink/app_link.dart';
import 'package:batman_app/src/nodelink/core.dart';
import 'package:batman_app/src/rust/api/owner.dart' show StatusView;
import 'package:batman_app/src/rust/frb_generated.dart';
import 'package:batman_app/ui/home_logic.dart';
import 'package:batman_app/ui/home_page.dart' show nodeInfo;
import 'package:batman_app/ui/more_pages.dart';
import 'package:batman_app/ui/node_page.dart';
import 'package:batman_app/ui/ui_state.dart';
import 'package:batman_app/ui/widgets.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import '../support/fake_node.dart' as nus show FakeRust;
import 'pages_test.dart' show app, host, id;
import 'ui_state_test.dart' show MemStore;

StatusView view({String op = '', String color = 'green', String sentence = '已連上隊伍網路'}) => StatusView(
    color: color,
    row: '3',
    sentence: sentence,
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
    op: op, addr: '');

/// A clock the test moves: UiState and the "read at" times below use the same one.
class Clock {
  DateTime t = DateTime.utc(2026, 12, 13, 8);
  DateTime call() => t;
  void add(int s) => t = t.add(Duration(seconds: s));
}

UiState uiAt(Clock c) => UiState(MemStore())..now = c.call;

void readNow(AppLink a, StatusView v, DateTime wall) {
  a.link.core.states[id]!
    ..kind = Kind.read
    ..view = v.color
    ..readAt = a.link.now()
    ..extra = v
    ..last = Concl.read;
  a.link.readWall[id] = wall;
}

void lost(AppLink a, {bool strangers = false}) => a.link.core.states[id]!
  ..kind = Kind.unreachable
  ..why = Why.notFound
  ..last = Concl.notFound
  ..strangers = strangers;

NodeInfo info({StatusView? v, Why? why, int downLeft = 0, bool overdue = false, bool read = false}) {
  final s = NodeState()
    ..kind = v != null || read ? Kind.read : (why != null ? Kind.unreachable : Kind.unread)
    ..why = why
    ..view = v?.color ?? ''
    ..last = v != null ? Concl.read : null;
  return NodeInfo(
      id: 'rb1',
      name: '節點 RB1',
      state: s,
      fresh: v != null,
      shownWhy: why,
      view: v,
      downLeft: downLeft,
      overdue: overdue,
      readWall: v != null || read ? DateTime(2026, 12, 13, 8) : null);
}

void main() {
  setUpAll(() => RustLib.initMock(api: nus.FakeRust()));

  group('UiState: what the app waits for', () {
    test('a reboot: counts down, closes the node, and is overdue when the window passes with no read', () {
      final c = Clock();
      final u = uiAt(c);
      expect((u.downLeft('n'), u.busyLeft('n'), u.overdue('n')), (0, 0, false));
      u.markDown('n', 150);
      expect((u.downLeft('n'), u.busyLeft('n'), u.overdue('n')), (150, 150, false));
      c.add(149);
      expect((u.downLeft('n'), u.busyLeft('n'), u.overdue('n')), (1, 1, false));
      c.add(1);
      expect((u.downLeft('n'), u.busyLeft('n'), u.overdue('n')), (0, 0, true));
      c.add(UiState.overdueForS - 1);
      expect(u.overdue('n'), isTrue, reason: 'said for a while');
      c.add(1);
      expect(u.overdue('n'), isFalse, reason: 'then forgotten: the ordinary words, with their way out, come back');
    });

    // code review MAJOR-1: the seconds come from the node. Whatever it says, the node's reset is not closed for
    // longer than maxWaitS, and a huge value never turns into "overdue at once".
    test('the seconds are the node\'s: bounded', () {
      for (final huge in [1000000000000, 0x7fffffffffffffff]) {
        final c = Clock();
        final u = uiAt(c);
        u.markDown('n', huge, inS: huge);
        expect((u.downLeft('n'), u.busyLeft('n'), u.overdue('n')), (UiState.maxWaitS, UiState.maxWaitS, false), reason: '$huge');
        c.add(UiState.maxWaitS + UiState.rebootGraceS);
        u.seen('n', c.t, op: 'ok');
        expect(u.overdue('n'), isFalse, reason: 'the grace is bounded too: a read ends it');
        u.markApply('n', huge);
        expect((u.busyLeft('n'), u.overdue('n')), (UiState.maxWaitS, false), reason: '$huge');
        u.markFallback('n', huge);
        expect(u.downLeft('n'), UiState.maxWaitS);
      }
    });

    // code review MAJOR-2: the link going during an apply starts the countdown and must not open the node earlier
    test('a fallback reboot during an apply: the countdown, and the node stays closed for the apply\'s own limit', () {
      final c = Clock();
      final u = uiAt(c);
      u.markApply('n', 483);
      c.add(10);
      u.markFallback('n', 150);
      expect((u.downLeft('n'), u.busyLeft('n')), (150, 473));
      c.add(150);
      expect((u.downLeft('n'), u.busyLeft('n'), u.overdue('n')), (0, 323, false), reason: 'still closed, not overdue');
      // asked again: the countdown does not start over
      u.markFallback('n', 150);
      expect(u.downLeft('n'), 0);
      // the node answers 「still applying」: it is not rebooting
      u.markApply('m', 483);
      u.markFallback('m', 150);
      c.add(5);
      u.seen('m', c.t, op: 'pending');
      expect((u.downLeft('m'), u.busyLeft('m')), (0, 478));
      // nothing was waited for: a plain reboot
      u.markFallback('k', 150);
      expect((u.downLeft('k'), u.busyLeft('k')), (150, 150));
    });

    test('the record is removed: nothing is waited for under that id', () async {
      final c = Clock();
      final u = UiState(MemStore()..ids = ['n'])..now = c.call;
      await u.load();
      u.markStuck('n');
      await u.forget('n');
      expect((u.busyLeft('n'), u.overdue('n')), (0, false));
    });

    test('an apply in place: no countdown, the node is closed, overdue at the limit', () {
      final c = Clock();
      final u = uiAt(c);
      u.markApply('n', 483);
      expect((u.downLeft('n'), u.busyLeft('n'), u.overdue('n')), (0, 483, false));
      c.add(483);
      expect((u.downLeft('n'), u.busyLeft('n'), u.overdue('n')), (0, 0, true));
    });

    test('a read ends it: after a reboot only a read from after the node came back', () {
      final c = Clock();
      final u = uiAt(c);
      u.markDown('n', 150);
      c.add(4);
      u.seen('n', c.t, op: '');
      expect(u.downLeft('n'), 146, reason: 'read before the node went down (it reboots some seconds after its answer)');
      c.add(5 + UiState.rebootGraceS - 4 - 1);
      u.seen('n', c.t, op: 'ok');
      expect(u.downLeft('n'), 121, reason: 'one second before reboot_in_s + the grace');
      c.add(1);
      u.seen('n', c.t, op: 'ok');
      expect((u.downLeft('n'), u.busyLeft('n'), u.overdue('n')), (0, 0, false));
      // a node that said it reboots later (20 s for a network switch): the grace follows
      u.markDown('n', 170, inS: 20);
      c.add(40);
      u.seen('n', c.t, op: 'ok');
      expect(u.downLeft('n'), 130, reason: 'read before it went down');
      c.add(5);
      u.seen('n', c.t, op: 'ok');
      expect(u.downLeft('n'), 0);
      // overdue, then read: over
      u.markDown('n', 150);
      c.add(200);
      expect(u.overdue('n'), isTrue);
      u.seen('n', c.t, op: 'failed');
      expect(u.overdue('n'), isFalse);
    });

    test('a read ends an apply at once, unless the node says it is still applying or stuck', () {
      final c = Clock();
      final u = uiAt(c);
      u.markApply('n', 483);
      c.add(1);
      u.seen('n', c.t, op: 'pending');
      expect(u.busyLeft('n'), 482, reason: 'still applying: still closed');
      u.seen('n', c.t, op: 'stuck');
      expect(u.busyLeft('n'), 482);
      u.seen('n', c.t.subtract(const Duration(seconds: 5)), op: 'ok');
      expect(u.busyLeft('n'), 482, reason: 'a read from before the change says nothing about it');
      u.seen('n', c.t, op: 'ok');
      expect((u.busyLeft('n'), u.overdue('n')), (0, false));
    });

    test('markStuck: overdue at once; clearDown ends anything; nothing reaches the record', () async {
      final c = Clock();
      final s = MemStore()..ids = ['n'];
      final u = UiState(s)..now = c.call;
      await u.load();
      final before = s.writes;
      u.markStuck('n');
      expect((u.downLeft('n'), u.busyLeft('n'), u.overdue('n')), (0, 0, true));
      u.clearDown('n');
      expect(u.overdue('n'), isFalse);
      u.markApply('n', 0);
      u.markDown('n', -1);
      expect((u.busyLeft('n'), u.overdue('n')), (0, false), reason: 'no seconds: nothing is expected');
      expect(s.writes, before);
    });
  });

  group('the row of a node', () {
    test('rebooting: the countdown, also when the node was read before and when the phone already gave up finding it', () {
      const want = '重開中，約 29 秒後回來';
      expect(nodeRowWords(info(downLeft: 29), firstRounds: false).$2, want);
      expect(nodeRowWords(info(downLeft: 29, read: true), firstRounds: false).$2, want,
          reason: 'a settings change reboots a node the phone has read: not 「上次讀取…」');
      expect(nodeRowWords(info(downLeft: 29, why: Why.notFound), firstRounds: false).$2, want);
      expect(nodeRowWords(info(downLeft: 29, why: Why.notFound), firstRounds: false).$1, Look.busy);
      // negative controls: no window -> the old words
      expect(nodeRowWords(info(read: true), firstRounds: false).$2, startsWith('上次讀取'));
      expect(nodeRowWords(info(why: Why.notFound), firstRounds: false).$2, '手機連不到這台節點');
      // a reason that is not about reach is never covered by the countdown
      expect(nodeRowWords(info(downLeft: 29, why: Why.identity), firstRounds: false).$2, '身分和這支手機記錄的不同');
      expect(nodeRowWords(info(downLeft: 29, why: Why.bluetoothOff), firstRounds: false).$2, '藍牙沒有打開');
    });

    test('the window passed with no read: says so', () {
      expect(nodeRowWords(info(overdue: true), firstRounds: false).$2, overdueRow);
      expect(nodeRowWords(info(overdue: true, read: true), firstRounds: false).$2, overdueRow);
      expect(nodeRowWords(info(overdue: true, why: Why.notFound), firstRounds: false).$2, overdueRow);
      expect(nodeRowWords(info(overdue: true, why: Why.notFound), firstRounds: false).$1, Look.warn);
      expect(nodeRowWords(info(overdue: true, why: Why.identity), firstRounds: false).$2, '身分和這支手機記錄的不同');
    });

    test('S5′: a fresh read that says failed(reboot) -> 請將節點斷電重開, whatever the verdict says', () {
      final (look, text, _) = nodeRowWords(info(v: view(op: 'stuck')), firstRounds: false);
      expect((look, text), (Look.bad, needsPowerCycle));
      for (final op in ['', 'pending', 'ok', 'isolated', 'failed']) {
        expect(nodeRowWords(info(v: view(op: op)), firstRounds: false).$2, '已連上隊伍網路', reason: op);
      }
    });

    test('the home page says it too', () {
      HomeHero home(List<NodeInfo> ns) => decideHome(HomeInputs(nodes: ns, blocked: null, firstRoundIds: const {}, todos: 0));
      final stuck = home([info(v: view(op: 'stuck'))]);
      expect((stuck.look, stuck.text), (Look.bad, '節點 RB1：$needsPowerCycle'));
      expect(home([info(v: view())]).text, isNot(contains(needsPowerCycle)), reason: 'negative control');
      // rebooting, and the phone already gave up finding it: still the countdown, not 「手機連不到」
      expect(home([info(downLeft: 29, why: Why.notFound)]).text, '節點 RB1 重開中，約 29 秒後回來');
      expect(home([info(why: Why.notFound)]).text, contains('手機連不到'), reason: 'negative control');
    });
  });

  group('nodeInfo: the read ends the wait', () {
    test('a fresh read from after the change clears it; one that says pending does not', () {
      final c = Clock();
      final u = uiAt(c);
      final a = app();
      u.markApply(id, 483);
      c.add(2);
      readNow(a, view(op: 'pending'), c.t);
      expect(nodeInfo(a, id, u).busyLeft, 481);
      readNow(a, view(op: 'ok'), c.t);
      final n = nodeInfo(a, id, u);
      expect((n.busyLeft, n.overdue), (0, false));
    });

    // #255 §10b (real-device finding 2026-12-14, 47ee): the home row and the node page count down while the node
    // reboots — also when the phone read it just before the change. That read says how the node WAS (「已連上隊伍網
    // 路」); it is not how it is while it reboots. A read from before the countdown began is not fresh for the pages;
    // UiState.seen is unchanged (it never ended a wait with such a read). Negative control: on main e7410705 the
    // first two FAIL (the row says 「已連上隊伍網路」).
    test('a fresh read from before a fallback reboot does not hide the countdown', () {
      final c = Clock();
      final u = uiAt(c);
      final a = app();
      readNow(a, view(op: 'ok'), c.t);
      c.add(5);
      u.markApply(id, 200);
      c.add(8);
      u.markFallback(id, 150);
      final n = nodeInfo(a, id, u);
      expect((n.fresh, n.rebooting), (false, true));
      expect(nodeRowWords(n, firstRounds: false).$2, '重開中，約 150 秒後回來');
    });

    test('a fresh read from before an announced reboot does not hide the countdown', () {
      final c = Clock();
      final u = uiAt(c);
      final a = app();
      readNow(a, view(op: 'ok'), c.t);
      c.add(3);
      u.markDown(id, 150);
      final n = nodeInfo(a, id, u);
      expect((n.fresh, n.rebooting), (false, true));
    });

    test('negative control: an apply in place has no countdown; the read stays what the pages show', () {
      final c = Clock();
      final u = uiAt(c);
      final a = app();
      readNow(a, view(op: 'ok'), c.t);
      c.add(5);
      u.markApply(id, 200);
      final n = nodeInfo(a, id, u);
      expect((n.fresh, n.rebooting), (true, false));
    });

    test('a read from after the node came back is fresh again and ends the wait', () {
      final c = Clock();
      final u = uiAt(c);
      final a = app();
      u.markApply(id, 200);
      c.add(8);
      u.markFallback(id, 150);
      c.add(60);
      readNow(a, view(op: 'ok'), c.t);
      final n = nodeInfo(a, id, u);
      expect((n.fresh, n.rebooting, n.downLeft, n.busyLeft), (true, false, 0, 0));
    });

    // security review (2026-12-14) LOW 4: a read the phone took while the node applied (it said pending), before the
    // link went, is not a read of the rebooting node: it does not end the fallback countdown. Negative control:
    // markFallback keeping the apply's start -> FAILS (downLeft 0).
    test('a pending read from during the apply does not cancel the fallback countdown', () {
      final c = Clock();
      final u = uiAt(c);
      final a = app();
      u.markApply(id, 200);
      c.add(2);
      readNow(a, view(op: 'pending'), c.t);
      c.add(4);
      u.markFallback(id, 150);
      final n = nodeInfo(a, id, u);
      expect((n.downLeft, n.rebooting), (150, true));
    });

    test('downLeft, busyLeft and overdue come from UiState', () {
      final c = Clock();
      final u = uiAt(c);
      final a = app();
      lost(a);
      u.markDown(id, 150);
      var n = nodeInfo(a, id, u);
      expect((n.downLeft, n.busyLeft, n.overdue), (150, 150, false));
      c.add(151);
      n = nodeInfo(a, id, u);
      expect((n.downLeft, n.busyLeft, n.overdue), (0, 0, true));
    });
  });

  group('node page', () {
    testWidgets('rebooting: the countdown, no "may be off or too far", no re-claim line, no 再確認一次', (t) async {
      final c = Clock();
      final u = uiAt(c);
      final a = app();
      lost(a, strangers: true);
      u.markDown(id, 150);
      await t.pumpWidget(host(NodePage(app: a, id: id, ui: u)));
      expect(find.text('重開中，約 150 秒後回來'), findsOneWidget);
      expect(find.textContaining('節點可能沒開機'), findsNothing);
      expect(find.textContaining('重新認領'), findsNothing);
      expect(find.byKey(const Key('node-recheck')), findsNothing);
    });

    testWidgets('negative control: the same node with nothing expected keeps the old lines and the button', (t) async {
      final a = app();
      lost(a, strangers: true);
      await t.pumpWidget(host(NodePage(app: a, id: id, ui: uiAt(Clock()))));
      expect(find.textContaining('節點可能沒開機'), findsOneWidget);
      expect(find.textContaining('重新認領'), findsOneWidget);
      expect(find.byKey(const Key('node-recheck')), findsOneWidget);
    });

    testWidgets('overdue: says so and what to do; never a re-claim line or the path that ends in a removal', (t) async {
      final c = Clock();
      final u = uiAt(c);
      final a = app();
      lost(a, strangers: true);
      u.markDown(id, 150);
      c.add(151);
      await t.pumpWidget(host(NodePage(app: a, id: id, ui: u)));
      expect(find.text(overdueRow), findsOneWidget);
      expect(find.textContaining(overdueNext), findsOneWidget);
      expect(find.textContaining('重新認領'), findsNothing);
      expect(find.byKey(const Key('node-recheck')), findsNothing);
    });

    testWidgets('S5′: a fresh read with failed(reboot) -> 請將節點斷電重開', (t) async {
      final c = Clock();
      final a = app();
      readNow(a, view(op: 'stuck', color: 'red', sentence: '這台的無線電沒有正常運作'), c.t);
      await t.pumpWidget(host(NodePage(app: a, id: id, ui: uiAt(c))));
      expect(find.text(needsPowerCycle), findsOneWidget);
    });
  });

  group('更多', () {
    BatRow row(WidgetTester t, Key k) => t.widget<BatRow>(find.byKey(k));
    const reset = Key('more-reset'), remove = Key('more-remove');

    testWidgets('while the node reboots or applies: 恢復出廠設定 and 移除 are closed, with the reason', (t) async {
      for (final reboot in [true, false]) {
        final c = Clock();
        final u = uiAt(c);
        final a = app();
        readNow(a, view(op: reboot ? '' : 'pending'), c.t);
        reboot ? u.markDown(id, 150) : u.markApply(id, 483);
        await t.pumpWidget(host(MorePage(key: ValueKey(reboot), app: a, ui: u, id: id)));
        await t.pump();
        for (final k in [reset, remove]) {
          expect(row(t, k).enabled, isFalse, reason: '$k reboot=$reboot');
          expect(row(t, k).sub, awayLocked, reason: '$k reboot=$reboot');
        }
        await t.tap(find.byKey(remove), warnIfMissed: false);
        await t.pump();
        expect(find.byType(AlertDialog), findsNothing, reason: 'the removal question does not open');
      }
    });

    testWidgets('negative control: nothing expected -> both open', (t) async {
      final c = Clock();
      final a = app();
      readNow(a, view(), c.t);
      await t.pumpWidget(host(MorePage(app: a, ui: uiAt(c), id: id)));
      await t.pump();
      expect(row(t, reset).enabled, isTrue);
      expect(row(t, remove).enabled, isTrue);
      expect(row(t, remove).sub, isNot(awayLocked));
    });

    testWidgets('over (the node was read again, or the window passed): both open again', (t) async {
      final c = Clock();
      final u = uiAt(c);
      final a = app();
      readNow(a, view(), c.t);
      u.markDown(id, 150);
      c.add(151);
      await t.pumpWidget(host(MorePage(app: a, ui: u, id: id)));
      await t.pump();
      expect(row(t, reset).enabled, isTrue, reason: 'a node that never came back can still be reset or removed');
      expect(row(t, remove).enabled, isTrue);
    });
  });
}
