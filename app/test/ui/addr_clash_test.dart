// #255 ⑦ (checklist 「在節點頁與全隊狀態頁顯示『這台的位址和另一台重複』」; #463 design v3 §5.5: the owner's way out of an
// address clash is 「換一個位址」). The phone compares the address each of ITS OWN nodes reports (status key 17), fresh
// reads only: two nodes with the same address are each told which other node and where the way out is. It cannot see
// another phone's nodes (their reads are not on this phone) — that limit is written in the PR. Nothing is probed or
// sent: the comparison is of reads the phone already has (#463's permanent limit: no probing).
// Written before the code (negative control on main 290a333f: it did not compile — no addrClash).
import 'package:batman_app/src/nodelink/app_link.dart';
import 'package:batman_app/src/nodelink/core.dart';
import 'package:batman_app/src/nodelink/node_link.dart' show TeamRead;
import 'package:batman_app/src/rust/frb_generated.dart';
import 'package:batman_app/ui/home_logic.dart';
import 'package:batman_app/ui/node_page.dart';
import 'package:batman_app/ui/team_status_page.dart';
import 'package:batman_app/ui/ui_state.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import '../support/fake_node.dart' as nus show FakeRust;
import 'addr_page_test.dart' show view;
import 'pages_test.dart' show app, host, id;
import 'team_status_page_test.dart' show id2, team;
import 'ui_state_test.dart' show MemStore;

NodeInfo ni(String i, String addr, {bool fresh = true, String? name, String net = 'aa11'}) => NodeInfo(
    id: i,
    name: name ?? '節點 ${i.substring(i.length - 4).toUpperCase()}',
    state: NodeState(),
    fresh: fresh,
    shownWhy: null,
    view: view(addr: addr, netId: net));

AppLink two() {
  final a = app();
  a.link.core.setRecords(const [Rec(id, 1), Rec(id2, 1)]);
  return a;
}

void readAt(AppLink a, String i, String addr, {bool old = false}) {
  a.link.core.states[i]!
    ..kind = Kind.read
    ..view = 'green'
    ..readAt = old ? a.link.now() - 400000 : a.link.now() // older than NodeLink's 300 s
    ..extra = view(addr: addr)
    ..last = Concl.read;
  a.link.readWall[i] = DateTime(2026, 12, 14, 9);
}

void main() {
  setUpAll(() => RustLib.initMock(api: nus.FakeRust()));

  group('addrClash', () {
    test('two of this phone\'s nodes report the same address: each names the other', () {
      final x = ni('aaaa0000000000001111', '10.41.32.73'), y = ni('bbbb0000000000002222', '10.41.32.73');
      expect(addrClash(x, [x, y]), ['節點 2222']);
      expect(addrClash(y, [x, y]), ['節點 1111']);
    });

    test('different addresses, an old read, or a node that did not say: no clash', () {
      final x = ni('aaaa0000000000001111', '10.41.32.73');
      expect(addrClash(x, [x, ni('bbbb0000000000002222', '10.41.32.74')]), isEmpty);
      expect(addrClash(x, [x, ni('bbbb0000000000002222', '10.41.32.73', fresh: false)]), isEmpty,
          reason: 'an old read may be from before a re-pick');
      expect(addrClash(ni('aaaa0000000000001111', '10.41.32.73', fresh: false), [x, ni('bbbb0000000000002222', '10.41.32.73')]),
          isEmpty, reason: 'this node\'s own read is old');
      final e = ni('aaaa0000000000001111', '');
      expect(addrClash(e, [e, ni('bbbb0000000000002222', '')]), isEmpty, reason: 'no address is not the same address');
    });

    // security review 2026-12-14 M1: an address is only a clash inside one network — this phone may own nodes of two
    // meshes. Negative control: the netId condition removed -> FAILS.
    test('the same address in another network, or no network: no clash', () {
      final x = ni('aaaa0000000000001111', '10.41.32.73');
      expect(addrClash(x, [x, ni('bbbb0000000000002222', '10.41.32.73', net: 'bb22')]), isEmpty);
      final y = ni('aaaa0000000000001111', '10.41.32.73', net: '');
      expect(addrClash(y, [y, ni('bbbb0000000000002222', '10.41.32.73', net: '')]), isEmpty, reason: 'not in a network');
    });

    test('three nodes on one address: both others, by name', () {
      final x = ni('aaaa0000000000001111', '10.41.9.9');
      final all = [x, ni('bbbb0000000000002222', '10.41.9.9', name: '客廳'), ni('cccc0000000000003333', '10.41.9.9')];
      expect(addrClash(x, all), ['客廳', '節點 3333']);
      expect(addrClashLine(addrClash(x, all)), '這台的位址和『客廳』、『節點 3333』重複 — 到「更多」按「換一個位址」');
    });
  });

  group('the pages', () {
    testWidgets('node page: the line under the address; none when they differ', (t) async {
      final a = two();
      readAt(a, id, '10.41.32.73');
      readAt(a, id2, '10.41.32.73');
      await t.pumpWidget(host(NodePage(app: a, id: id, ui: UiState(MemStore()..ids = [id, id2]))));
      expect(find.textContaining('這台的位址和『節點 BEEF』重複'), findsOneWidget);
      readAt(a, id2, '10.41.60.115');
      await t.pumpWidget(const SizedBox());
      await t.pumpWidget(host(NodePage(app: a, id: id, ui: UiState(MemStore()..ids = [id, id2]))));
      expect(find.textContaining('重複'), findsNothing);
    });

    testWidgets('node page: the other node\'s read is old -> no line', (t) async {
      final a = two();
      readAt(a, id, '10.41.32.73');
      readAt(a, id2, '10.41.32.73', old: true);
      await t.pumpWidget(host(NodePage(app: a, id: id, ui: UiState(MemStore()..ids = [id, id2]))));
      expect(find.textContaining('重複'), findsNothing);
    });

    testWidgets('team status page: the line in each clashing node\'s section', (t) async {
      t.view.physicalSize = const Size(1080, 5000);
      t.view.devicePixelRatio = 1;
      addTearDown(t.view.reset);
      final a = two();
      for (final i in [id, id2]) {
        readAt(a, i, '10.41.32.73');
        a.link.teams[i] = TeamRead('aa', team(), a.link.core.states[i]!.readAt!, DateTime(2026, 12, 14, 9));
      }
      await t.pumpWidget(host(TeamPage(app: a, ui: UiState(MemStore()..ids = [id, id2]))));
      await t.pump();
      expect(find.descendant(of: find.byKey(Key('teamSection-$id')), matching: find.textContaining('和『節點 BEEF』重複')),
          findsOneWidget);
      expect(find.descendant(of: find.byKey(Key('teamSection-$id2')), matching: find.textContaining('和『節點 7D2C』重複')),
          findsOneWidget);
    });
  });
}
