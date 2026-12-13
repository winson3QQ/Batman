// #463 address plan (design docs/design/463-address-plan-design-v3.md; trace 463-trace.md §9 A1).
// Written before the code, OUTSIDE test/ so the regular `flutter test` and CI stay green: run with
// `flutter test test463/`. On main 970a2e91 it does not compile (StatusView has no `addr`) — the negative control.
// The implementation PR moves it into test/ui/.
//
// A1: the node page shows the address the node itself reports (status key 17 -> StatusView.addr), as「位址 10.41.x.y」;
// no line when the node did not say (an older node, or its kernel could not be read) — never a guess.
import 'package:batman_app/src/rust/api/owner.dart' show StatusView;
import 'package:batman_app/src/rust/frb_generated.dart';
import 'package:batman_app/ui/node_page.dart';
import 'package:batman_app/ui/ui_state.dart';
import 'package:flutter_test/flutter_test.dart';

import '../test/support/fake_node.dart' as nus show FakeRust;
import '../test/ui/pages_test.dart' show app, host, id;
import '../test/ui/reboot_window_test.dart' show Clock, readNow, uiAt;

StatusView view({String addr = ''}) => StatusView(
    color: 'green',
    row: '3',
    sentence: '已連上隊伍網路',
    lagNote: '',
    warning: '',
    note: '',
    nodeState: 2,
    netId: 'aa11',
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

void main() {
  final rust = nus.FakeRust();
  setUpAll(() => RustLib.initMock(api: rust));

  testWidgets('A1: the node page shows the address the node reports', (t) async {
    final c = Clock();
    final u = uiAt(c);
    final a = app();
    readNow(a, view(addr: '10.41.72.239'), c.t);
    await t.pumpWidget(host(NodePage(app: a, id: id, ui: u)));
    expect(find.textContaining('10.41.72.239'), findsOneWidget);
  });

  testWidgets('A1: no address line when the node did not say', (t) async {
    final c = Clock();
    final u = uiAt(c);
    final a = app();
    readNow(a, view(), c.t);
    await t.pumpWidget(host(NodePage(app: a, id: id, ui: u)));
    expect(find.textContaining('位址'), findsNothing);
  });
}
