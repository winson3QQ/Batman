// #255 (checklist ⑦ 「換金鑰的預告與事後確認」, the reduced scope the owner chose on 2026-12-13; the two known
// shortcomings of 255-app-switch-design-v3.md §19): what the pages show after a node took a key switch this phone
// sent. No polling, no count, nothing stored.
//   - owner 2026-12-13 (after the device run): while a network's key change is going on — from this phone's first
//     switch of one of its nodes until UiState.rekeySettleS after its last — the "no other node is linked" verdict
//     of EVERY node of that network is said as what it is then: 「正在換新密碼 — 全部節點都換好之後才會連上」, yellow,
//     not 「…請找維修人員」, red;
//   - a node that said it reboots to change over: the countdown of radio owner design v3 §10b;
//   - 8.4 has a way to the team status page.
// Negative controls: in the PR (each rule switched off in turn -> the test named there FAILS).
import 'dart:typed_data';

import 'package:batman_app/src/flows/rekey_send.dart';
import 'package:batman_app/src/nodelink/core.dart';
import 'package:batman_app/src/rust/api/owner.dart' show StatusView;
import 'package:batman_app/src/rust/frb_generated.dart';
import 'package:batman_app/ui/home_logic.dart';
import 'package:batman_app/ui/home_page.dart' show nodeInfo;
import 'package:batman_app/ui/node_page.dart';
import 'package:batman_app/ui/ui_state.dart';
import 'package:batman_app/ui/widgets.dart';
import 'package:flutter_test/flutter_test.dart';

import '../flows/rekey_send_test.dart' show SendFx, SendSession;
import '../support/fake_node.dart' as nus show FakeRust, netId;
import 'pages_test.dart' show app, host, id;
import 'reboot_window_test.dart' show Clock, readNow, uiAt;
import 'ui_state_test.dart' show MemStore;

const heavy = '附近沒有收到其他節點的訊號 — 請確認隊員的節點已開機、在附近、網路名稱和隊長的相同；仍然如此請找維修人員';

const net = 'aa11';

StatusView view(String row, {String color = 'red', String sentence = heavy, String op = '', String warning = '', String netId = net}) =>
    StatusView(
    color: color,
    row: row,
    sentence: sentence,
    lagNote: '',
    warning: warning,
    note: '',
    nodeState: 2,
    netId: netId,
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

NodeInfo info(StatusView v, {bool settling = true, bool fresh = true}) {
  final s = NodeState()
    ..kind = Kind.read
    ..view = v.color
    ..last = Concl.read;
  return NodeInfo(
      id: 'rb1', name: '節點 RB1', state: s, fresh: fresh, shownWhy: null, view: v, settling: settling, readWall: DateTime(2026, 12, 13, 8));
}

void main() {
  final rust = nus.FakeRust();
  setUpAll(() => RustLib.initMock(api: rust));

  group('UiState.keySwitched', () {
    test('in place: the whole network settles until a while after its last switch; no countdown, nothing closed', () {
      final c = Clock();
      final u = uiAt(c);
      expect(u.settling(net), isFalse);
      u.keySwitched('n', -1, net);
      expect((u.settling(net), u.downLeft('n'), u.busyLeft('n'), u.overdue('n')), (true, 0, 0, false));
      expect(u.settling('bb22'), isFalse, reason: 'another network');
      expect(u.settling(''), isFalse, reason: 'a node in no network');
      u.keySwitched('x', -1, ''); // a switch whose network is not known settles nothing
      expect(u.settling(''), isFalse);
      c.add(UiState.rekeySettleS - 1);
      expect(u.settling(net), isTrue);
      u.keySwitched('m', -1, net); // the leader reached the next node: the time runs from here
      c.add(UiState.rekeySettleS - 1);
      expect(u.settling(net), isTrue, reason: 'each switch of the network starts the time again');
      c.add(1);
      expect(u.settling(net), isFalse, reason: 'after it every node\'s own sentence returns');
    });

    test('a read taken before the first switch of the network is not softened (a later switch does not move it)', () {
      final c = Clock();
      final u = uiAt(c);
      final before = c.t;
      c.add(1);
      u.keySwitched('n', -1, net);
      final between = c.t;
      c.add(60);
      u.keySwitched('m', -1, net);
      expect(u.settling(net, readAt: before), isFalse);
      expect(u.settling(net, readAt: between), isTrue);
    });

    test('the node said it reboots to change over: the countdown too (the grace follows its 20 s)', () {
      final c = Clock();
      final u = uiAt(c);
      u.keySwitched('n', 170, net);
      expect((u.settling(net), u.downLeft('n'), u.busyLeft('n')), (true, 170, 170));
      c.add(40);
      u.seen('n', c.t, op: 'ok');
      expect(u.downLeft('n'), 130, reason: 'a read from before it went down');
      c.add(10);
      u.seen('n', c.t, op: 'ok');
      expect((u.downLeft('n'), u.settling(net)), (0, true));
    });

    test('the record is removed: its countdown goes; the network\'s change stays', () async {
      final u = UiState(MemStore()..ids = ['n']);
      await u.load();
      u.keySwitched('n', 170, net);
      await u.forget('n');
      expect((u.settling(net), u.busyLeft('n')), (true, 0));
    });
  });

  group('the verdict right after a switch', () {
    test('"no other node is linked" rows are said as expected, yellow; every other verdict as it is', () {
      for (final row in ['6', '7', '8a', '8', '9a', '9c']) {
        final n = info(view(row));
        expect((n.settled, n.color, n.sentence), (true, 'yellow', settleLine), reason: row);
        expect(nodeRowWords(n, firstRounds: false).$1, Look.warn, reason: row);
        expect(nodeRowWords(n, firstRounds: false).$2, settleLine, reason: row);
      }
      // linked, radio off, no key, fault, booting, unknown, silent: untouched
      for (final row in ['3', '4', '5', '5″', "5'", 'B', 'U', '1', '2', "2'", 'S', 'S!']) {
        final n = info(view(row));
        expect((n.settled, n.color, n.sentence), (false, 'red', heavy), reason: row);
      }
    });

    test('negative controls: no switch sent, an old read, or a node that says it is stuck -> the node\'s own words', () {
      expect(nodeRowWords(info(view('7'), settling: false), firstRounds: false).$2, heavy);
      expect(nodeRowWords(info(view('7'), settling: false), firstRounds: false).$1, Look.bad);
      expect(info(view('7'), fresh: false).settled, isFalse);
      expect(nodeRowWords(info(view('7', op: 'stuck')), firstRounds: false).$2, needsPowerCycle);
      expect((info(view('7', op: 'stuck')).settled, info(view('7', op: 'stuck')).color), (false, 'red'));
    });

    test('the home page: not 「有問題」 in red; the settle line in yellow', () {
      HomeHero home(List<NodeInfo> ns) => decideHome(HomeInputs(nodes: ns, blocked: null, firstRoundIds: const {}, todos: 0));
      final h = home([info(view('7'))]);
      expect((h.look, h.text), (Look.warn, '節點 RB1：$settleLine'));
      final old = home([info(view('7'), settling: false)]);
      expect((old.look, old.text), (Look.bad, '節點 RB1：$heavy'), reason: 'negative control');
    });

    test('nodeInfo takes it from UiState, for a read taken after the switch only', () {
      final c = Clock();
      final u = uiAt(c);
      final a = app();
      readNow(a, view('7'), c.t);
      expect(nodeInfo(a, id, u).settled, isFalse);
      c.add(1);
      u.keySwitched(id, -1, net);
      expect(nodeInfo(a, id, u).settled, isFalse, reason: 'that read is from before the switch: the node\'s own words');
      readNow(a, view('7'), c.t);
      expect(nodeInfo(a, id, u).settled, isTrue);
      c.add(UiState.rekeySettleS);
      readNow(a, view('7'), c.t);
      expect(nodeInfo(a, id, u).settled, isFalse);
    });

    test('owner 2026-12-13: a node of the same network that has not changed yet is softened too; another network not', () {
      final c = Clock();
      final u = uiAt(c);
      final a = app();
      u.keySwitched('some-other-node', -1, net); // the leader switched another node of this network
      readNow(a, view('7'), c.t);
      expect(nodeInfo(a, id, u).settled, isTrue, reason: 'device run 2026-12-13: 5B63 said 請找維修人員 here');
      readNow(a, view('7', netId: 'bb22'), c.t);
      expect(nodeInfo(a, id, u).settled, isFalse, reason: 'another network');
      readNow(a, view('7', netId: ''), c.t);
      expect(nodeInfo(a, id, u).settled, isFalse, reason: 'in no network');
    });

    testWidgets('the node page shows it', (t) async {
      final c = Clock();
      final u = uiAt(c);
      final a = app();
      u.keySwitched(id, -1, net);
      readNow(a, view('7'), c.t);
      await t.pumpWidget(host(NodePage(app: a, id: id, ui: u)));
      expect(find.text(settleLine), findsOneWidget);
      expect(find.textContaining('請找維修人員'), findsNothing);
    });
  });

  group('sendNewKey tells the app', () {
    const taken = '[UPDATED] 節點 …0001 已收下新密碼，約半分鐘後換過去';
    tearDown(() => SendSession.sendText = '[UPDATED] 節點 …0001 已換成新密碼');

    Future<List<(String, int, String)>> run(String text, {int awayS = -1}) async {
      SendSession.sendText = text;
      final f = SendFx(rust)..records['net/${nus.netId}'] = Uint8List(4);
      for (final r in f.rigs) {
        (r.session as SendSession).awayS = awayS;
      }
      final got = <(String, int, String)>[];
      final d = SendDeps(op: f.d.op, readRecord: f.d.readRecord, confirm: f.d.confirm, switched: (i, s, n) => got.add((i, s, n)));
      await f.run(() => sendNewKey(d, 'bcm-0001', gone: () => false));
      return got;
    }

    test('已收下: told once, with the seconds of the reboot the node announced (or -1) and the node\'s network', () async {
      expect(await run(taken), [('bcm-0001', -1, nus.netId)]);
      expect(await run(taken, awayS: 170), [('bcm-0001', 170, nus.netId)]);
    });

    test('any other end: not told', () async {
      for (final text in [
        '[UPDATED] 節點 …0001 已是新密碼',
        '[UPDATED] 節點 …0001 已換成新密碼',
        '[UPDATED] 節點 …0002 已收下新密碼，約半分鐘後換過去', // another node's last four: not this send's result
        '[REQ_FAIL] 請將節點斷電重開。',
        unfinishedLine,
      ]) {
        expect(await run(text, awayS: 170), isEmpty, reason: text);
      }
    });
  });
}
