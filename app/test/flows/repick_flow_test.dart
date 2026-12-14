// #463 「換一個位址」 (design docs/design/463-address-plan-design-v3.md §5.5; trace 463-trace.md §9 A3): one tap sends
// addr/repick; the node either applies it in this boot (the flow waits for its report, then reads the status page) or
// reboots to apply it (the page counts down). The result is the status read-back — `StatusView.addr` equal to the
// address the node named — never the reply. Written before the code (negative control: repickFlow did not exist).
import 'package:batman_app/src/flows/repick_flow.dart';
import 'package:batman_app/src/rust/api/owner.dart';
import 'package:batman_app/src/rust/frb_generated.dart';
import 'package:flutter_test/flutter_test.dart';

import '../support/fake_node.dart';
import 'op_session_test.dart' show Fx;
import 'owner_console_pr4_test.dart' show P4Session, fPage, page, st;
import 'silence_flow_test.dart' show fSil;

const fRe = fSil + 4;

class RSession extends P4Session {
  RSession(super.rust);
  static String answer = 'ok'; // ok / refused / none / ended
  static RepickResult result = const RepickResult(addr: '10.41.72.239', applyS: 200, rebootS: -1);
  static List<String> addrs = ['10.41.72.239']; // StatusView.addr after each status-page read; the last repeats
  int addrReads = 0;

  /// #255 §10b: the link goes after this many status-page reads in the session (-1: never) — the node went away
  static int dropAfterPages = -1;
  int pageFrames = 0;

  /// runs after each applyState read (a test takes the lease back here)
  static void Function()? afterApplyRead;
  @override
  String applyState() {
    final v = super.applyState();
    afterApplyRead?.call();
    return v;
  }

  @override
  OwnerStep requestRepick() {
    asked.add('addr/repick');
    return st(OwnerKind.write, frame: fRe, sent: true);
  }

  @override
  RepickResult repickResult() => answer == 'ok' ? result : const RepickResult(addr: '', applyS: -1, rebootS: -1);

  @override
  StatusView statusView({required bool hasNet, required bool hasMnet}) {
    final i = addrReads++;
    final v = page('');
    final a = addrs[i < addrs.length ? i : addrs.length - 1];
    return StatusView(
        color: v.color,
        row: v.row,
        sentence: v.sentence,
        lagNote: v.lagNote,
        warning: v.warning,
        note: v.note,
        nodeState: v.nodeState,
        netId: v.netId,
        version: v.version,
        tech: v.tech,
        fresh: v.fresh,
        rateNote: v.rateNote,
        unfinished: v.unfinished,
        unfinishedUnderVerdict: v.unfinishedUnderVerdict,
        maintNote: v.maintNote,
        canLeave: v.canLeave,
        timeAuto: v.timeAuto,
        timeLines: v.timeLines,
        silentUnsaved: v.silentUnsaved,
        silentOnAir: v.silentOnAir,
        op: v.op,
        addr: a);
  }

  @override
  OwnerStep? onFrame({required List<int> frame}) => frame[0] == fPage + 1 && dropAfterPages >= 0 && pageFrames++ >= dropAfterPages
      ? st(OwnerKind.ended, detail: '連線出錯\u001ex\u001f')
      : frame[0] == fRe + 1
      ? switch (answer) {
          'none' => null,
          'ended' => st(OwnerKind.ended, detail: '連線出錯\u001ex\u001f'),
          'refused' => st(OwnerKind.answer, detail: '[REQ_FAIL] 換位址沒有成功：節點靜默中\u001e代碼 9\u001f'),
          _ => st(OwnerKind.answer, detail: '[OK] 節點正在換到新位址 ${result.addr}'),
        }
      : super.onFrame(frame: frame);
}

void main() {
  final rust = FakeRust();
  setUpAll(() => RustLib.initMock(api: rust));
  setUp(() {
    RSession.answer = 'ok';
    RSession.result = const RepickResult(addr: '10.41.72.239', applyS: 200, rebootS: -1);
    RSession.addrs = ['10.41.72.239'];
    RSession.dropAfterPages = -1;
    RSession.afterApplyRead = null;
    repickPollEvery = const Duration(milliseconds: 5);
  });
  tearDown(() => repickPollEvery = const Duration(seconds: 2));

  Future<RepickEnd> run(Fx f, {List<String>? seen, List<int>? applying}) => f.run(() => repickFlow(f.d, 'Y1',
      gone: () => false, progress: (p) => seen?.add(p), applying: (s) => applying?.add(s)));
  RSession s(Fx f) => f.rigs.first.session as RSession;

  test('applied in place: waits for the node\'s report, then the read-back shows the new address -> known', () async {
    final f = Fx(rust, logins: 2, make: RSession.new);
    s(f).applyStates = ['pending', 'ok'];
    final seen = <String>[];
    final e = await run(f, seen: seen);
    expect(s(f).asked.first, 'addr/repick');
    expect(s(f).applyReads, 2);
    expect(seen, contains('applying'));
    expect((e.known, e.addr, e.stuck, e.rebootS), (true, '10.41.72.239', false, -1));
  });

  test('the read-back still shows another address -> not known, and the line says so', () async {
    RSession.addrs = ['10.41.167.68'];
    final f = Fx(rust, logins: 2, make: RSession.new);
    final e = await run(f);
    expect(e.known, isFalse);
    expect(e.line, contains('還沒'));
  });

  test('applied by a reboot: no waiting here, the window is passed on', () async {
    RSession.result = const RepickResult(addr: '10.41.72.239', applyS: -1, rebootS: 170);
    final f = Fx(rust, logins: 2, make: RSession.new);
    final e = await run(f);
    expect((e.known, e.rebootS, e.addr), (false, 170, '10.41.72.239'));
    expect(s(f).asked.where((a) => a == 'status page'), isEmpty);
  });

  test('the node says stuck -> stuck', () async {
    final f = Fx(rust, logins: 2, make: RSession.new);
    s(f).applyStates = ['pending', 'stuck'];
    final e = await run(f);
    expect(e.stuck, isTrue);
  });

  test('refused: the node\'s line, nothing known', () async {
    RSession.answer = 'refused';
    final f = Fx(rust, logins: 2, make: RSession.new);
    final e = await run(f);
    expect((e.known, e.addr), (false, ''));
    expect(e.line, contains('靜默中'));
  });

  test('no answer: unknown, never known', () async {
    RSession.answer = 'none';
    final f = Fx(rust, logins: 2, make: RSession.new);
    final e = await run(f);
    expect(e.known, isFalse);
    expect(e.line, contains('結果不明'));
  });

  // #255 §10b / design v3 §8 (real-device finding 2026-12-14, 47ee F0/F1/F2/helper TERM): the node answered and
  // applies in place, then the link goes — it is on its fallback reboot. The answer WAS received: never 「結果不明
  // （沒有收到節點的回覆）」. The flow passes on the address the node named and the seconds left of the node's limit;
  // the page counts down (repick_page_test). Negative control: on main e7410705 this FAILS (notSent -> the unclear
  // line, no fallbackS).
  test('the link goes while the node applies: its fallback reboot — the address named and the seconds left', () async {
    RSession.dropAfterPages = 1; // one 'pending' read, then the link goes
    final f = Fx(rust, logins: 2, make: RSession.new);
    s(f).applyStates = ['pending'];
    final applying = <int>[];
    final e = await run(f, applying: applying);
    expect(applying, [200], reason: 'the page is told once how long the node may apply (it closes the node meanwhile)');
    expect((e.known, e.addr, e.stuck, e.rebootS), (false, '10.41.72.239', false, -1));
    expect(e.fallbackS, inInclusiveRange(1, 200));
    expect(e.line, '節點重新開機後會換到 10.41.72.239', reason: 'the reboot line this page already has');
    expect(e.line, isNot(contains('結果不明')));
  });

  test('applied in place without the link going: no fallback', () async {
    final f = Fx(rust, logins: 2, make: RSession.new);
    s(f).applyStates = ['pending', 'ok'];
    final e = await run(f);
    expect((e.known, e.fallbackS), (true, -1));
  });

  test('no answer at all: still 結果不明, no fallback (nothing says the node took it)', () async {
    RSession.answer = 'none';
    final f = Fx(rust, logins: 2, make: RSession.new);
    final applying = <int>[];
    final e = await run(f, applying: applying);
    expect(e.fallbackS, -1);
    expect(applying, isEmpty);
    expect(e.line, contains('結果不明'));
  });

  // security review (2026-12-14) MEDIUM 1: the page's own lease going is not the node's fallback reboot — the link did
  // not go and the node said nothing (setAndReadBack leaves it out the same way). Negative control: the leaseLost
  // exclusion removed -> FAILS (fallbackS set, the reboot line).
  test('the lease goes while the node applies: not a fallback reboot', () async {
    final f = Fx(rust, logins: 2, make: RSession.new);
    s(f).applyStates = ['pending'];
    RSession.afterApplyRead = () => f.rigs.first.lease.release();
    final e = await run(f);
    expect(e.fallbackS, -1);
    expect(e.line, isNot(rebootLineFor('10.41.72.239')));
  });
}
