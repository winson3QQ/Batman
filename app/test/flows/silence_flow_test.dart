// #255 radio silence (design 255-silence-design-v3 §3.3, §5.4, §5.5; rows T-Q2, T-Q3, T-Q6): one tap on the switch.
// The flow sends silence/enter or silence/exit, then reads the status page; what it reports about the node comes
// only from reads that started after the answer. Written before the code.
import 'package:batman_app/src/flows/silence_flow.dart';
import 'package:batman_app/src/rust/api/owner.dart';
import 'package:batman_app/src/rust/frb_generated.dart';
import 'package:flutter_test/flutter_test.dart';

import '../support/fake_node.dart';
import 'op_session_test.dart' show Fx;
import 'owner_console_pr4_test.dart' show P4Session, fPage, st;

const fSil = 94;

SilenceResult res({String line = '', int applyS = -1, int rebootS = -1, bool closing = false}) =>
    SilenceResult(line: line, applyS: applyS, rebootS: rebootS, closing: closing);

/// A node for the silence flow: what silence/* answers, and what each later status-page read says.
class SSession extends P4Session {
  SSession(super.rust);
  static String answer = 'ok'; // ok / none (no answer) / ended
  /// `silence_result` after each status-page read, in order (the last one repeats)
  static List<SilenceResult> results = [res()];
  int reads = 0;

  /// #255 §10b: the link goes after this many status-page reads in the session (-1: never)
  static int dropAfterPages = -1;
  int pageFrames = 0;

  @override
  OwnerStep requestSilence({required bool silent}) {
    asked.add(silent ? 'silence/enter' : 'silence/exit');
    return st(OwnerKind.write, frame: fSil, sent: true);
  }

  @override
  SilenceResult silenceResult() {
    final i = reads++;
    return results[i < results.length ? i : results.length - 1];
  }

  @override
  OwnerStep? onFrame({required List<int> frame}) => frame[0] == fPage + 1 && dropAfterPages >= 0 && pageFrames++ >= dropAfterPages
      ? st(OwnerKind.ended, detail: '連線出錯\u001ex\u001f')
      : frame[0] == fSil + 1
      ? switch (answer) {
          'none' => null,
          'ended' => st(OwnerKind.ended, detail: '連線出錯\u001ex\u001f'),
          _ => st(OwnerKind.answer, detail: ''),
        }
      : super.onFrame(frame: frame);
}

void main() {
  final rust = FakeRust();
  setUpAll(() => RustLib.initMock(api: rust));
  setUp(() {
    SSession.answer = 'ok';
    SSession.results = [res()];
    SSession.dropAfterPages = -1;
    silencePollEvery = const Duration(milliseconds: 5);
  });
  tearDown(() => silencePollEvery = const Duration(seconds: 2));

  Future<SilenceEnd> run(Fx f, bool on, {int limitS = 15, List<String>? seen, List<int>? applying}) => f.run(() => silenceFlow(
      f.d, 'Y1', on,
      limitS: limitS, gone: () => false, progress: (p) => seen?.add(p), applying: (s) => applying?.add(s)));
  SSession s(Fx f) => f.rigs.first.session as SSession;

  test('enter, accepted: one request, then the page is read; no line', () async {
    final f = Fx(rust, logins: 2, make: SSession.new);
    final e = await run(f, true);
    expect(s(f).asked, ['silence/enter', 'status page']);
    expect((e.known, e.line, e.stuck, e.rebootS), (true, '', false, -1));
  });

  test('enter: while the node still says on air the page keeps reading, and says it is closing', () async {
    SSession.results = [res(closing: true), res(closing: true), res()];
    final f = Fx(rust, logins: 2, make: SSession.new);
    final seen = <String>[];
    final e = await run(f, true, seen: seen);
    expect(s(f).asked, ['silence/enter', 'status page', 'status page', 'status page']);
    expect(seen, contains('closing'));
    expect((e.known, e.onAir), (true, false));
  });

  test('enter: still on air after the limit -> known, on air (the page turns red), no more reads', () async {
    SSession.results = [res(closing: true)];
    final f = Fx(rust, logins: 2, make: SSession.new);
    final e = await run(f, true, limitS: 0);
    expect((e.known, e.onAir), (true, true));
    expect(s(f).asked.where((a) => a == 'status page').length, 1);
  });

  test('enter, not saved: the node\'s line is shown', () async {
    SSession.results = [res(line: '[REQ_FAIL] 已進入靜默，但這台現在存不下來 — 重新開機後會恢復發射')];
    final f = Fx(rust, logins: 2, make: SSession.new);
    final e = await run(f, true);
    expect(e.line, '已進入靜默，但這台現在存不下來 — 重新開機後會恢復發射');
    expect(e.known, isTrue);
  });

  test('no answer: the outcome is unknown — never "known", and the line says so', () async {
    SSession.answer = 'none';
    final f = Fx(rust, logins: 2, make: SSession.new);
    final e = await run(f, true);
    expect(e.known, isFalse);
    expect(e.line, contains('結果不明'));
    expect(s(f).asked, ['silence/enter'], reason: 'no status read on a link that did not answer');
  });

  test('exit, applied in place: waits for the node\'s report, then reads the page again', () async {
    SSession.results = [res(applyS: 200), res()];
    final f = Fx(rust, logins: 2, make: SSession.new);
    s(f).applyStates = ['pending', 'pending', 'ok'];
    final seen = <String>[];
    final e = await run(f, false, seen: seen);
    expect(s(f).asked.first, 'silence/exit');
    expect(s(f).applyReads, 3);
    expect(seen, contains('applying'));
    expect((e.known, e.stuck, e.line), (true, false, ''));
  });

  test('exit: the node says stuck -> stuck', () async {
    SSession.results = [res(applyS: 200)];
    final f = Fx(rust, logins: 2, make: SSession.new);
    s(f).applyStates = ['pending', 'stuck'];
    final e = await run(f, false);
    expect(e.stuck, isTrue);
  });

  test('exit: nothing within the node\'s limit -> stuck', () async {
    SSession.results = [res(applyS: 0)];
    final f = Fx(rust, logins: 2, make: SSession.new);
    s(f).applyStates = ['pending'];
    final e = await run(f, false);
    expect(e.stuck, isTrue);
  });

  test('exit by a reboot: the window is passed on, no waiting here', () async {
    SSession.results = [res(rebootS: 150)];
    final f = Fx(rust, logins: 2, make: SSession.new);
    final e = await run(f, false);
    expect((e.rebootS, e.stuck, s(f).applyReads), (150, false, 0));
  });

  test('exit refused: the line the bridge decided with the read after the answer', () async {
    SSession.results = [res(line: '[REQ_FAIL] 這台現在不能改無線電靜默，請看上面的狀態')];
    final f = Fx(rust, logins: 2, make: SSession.new);
    final e = await run(f, false);
    expect((e.known, e.line), (true, '這台現在不能改無線電靜默，請看上面的狀態'));
  });

  test('another operation holds the link: nothing is sent', () async {
    final f = Fx(rust, logins: 2, make: SSession.new)..busy = true;
    final e = await run(f, true);
    expect(e.known, isFalse);
    expect(e.line, contains('另一個操作還在進行'));
    expect(f.logins, 0);
  });

  // #255 §10b / design v3 §8 (the same real-device finding as the re-pick, 2026-12-15): silence/exit answered and
  // applied in place, then the link goes — the node is on its fallback reboot. Not 「結果不明」: the seconds left of the
  // node's limit are passed on and the page counts down. Negative control: on main e7410705 this FAILS.
  test('exit: the link goes while the node applies -> its fallback reboot, the seconds left', () async {
    SSession.results = [res(applyS: 200)];
    SSession.dropAfterPages = 2; // the read after the answer, one 'pending', then the link goes
    final f = Fx(rust, logins: 2, make: SSession.new);
    s(f).applyStates = ['pending'];
    final applying = <int>[];
    final e = await run(f, false, applying: applying);
    expect(applying, [200]);
    expect((e.known, e.stuck, e.rebootS), (false, false, -1));
    expect(e.fallbackS, inInclusiveRange(1, 200));
    expect(e.line, isNot(contains('結果不明')));
  });

  test('exit applied in place, the link stays: no fallback', () async {
    SSession.results = [res(applyS: 200), res()];
    final f = Fx(rust, logins: 2, make: SSession.new);
    s(f).applyStates = ['pending', 'ok'];
    final e = await run(f, false);
    expect((e.known, e.fallbackS), (true, -1));
  });
}
