// #255 owner reset (docs/design/255-owner-reset.md §3.6; trace A2, A3): OwnerConsole.reset through a fake session and
// link (owner_console_test's Rig). The reply carries how long to search for the node, and what was written before a
// lost link decides between 「沒有送出」 (the record stays, no search) and 「不確定」 (search). The console never touches
// a record. Negative controls: see reset_flow_test.dart (the flow reads these replies).
import 'package:batman_app/member_ui.dart' show notSentLine;
import 'package:batman_app/src/flows/owner_console.dart';
import 'package:batman_app/src/rust/api/owner.dart';
import 'package:batman_app/src/rust/frb_generated.dart';
import 'package:flutter_test/flutter_test.dart';

import '../support/fake_node.dart' show FakeRust, step;
import 'owner_console_test.dart' show Rig, Session;

// frames: the request's write is n, the node's answer n + 1 (EchoRadio)
const fNonce = 90, fReset = 92;

class ResetSession extends Session {
  ResetSession(super.rust);
  int searchS = 150;
  String detail = '[RESET_UNSURE] 節點回報已恢復出廠，但還沒確認到，請靠近節點再確認一次';
  bool nonceRefused = false;
  bool ended = false; // Rust ends the session on the reset's answer (a transport error)
  final asked = <String>[];

  @override
  OwnerStep requestReset() {
    asked.add('op/nonce');
    return step(OwnerKind.write, frame: fNonce);
  }

  @override
  OwnerStep? signed({required List<int> der}) {
    if (der.isEmpty) return step(OwnerKind.answer, detail: '[REQ_FAIL] 沒有送出（手機簽章失敗）— 請再按一次');
    asked.add('reset');
    return step(OwnerKind.write, frame: fReset, sent: true);
  }

  @override
  OwnerStep? onFrame({required List<int> frame}) => switch (frame[0]) {
        const (fNonce + 1) => nonceRefused
            ? step(OwnerKind.answer, detail: '[REQ_FAIL] 節點正在處理別的請求 — 沒有送出，稍後再試')
            : step(OwnerKind.sign),
        const (fReset + 1) => ended
            ? step(OwnerKind.ended, detail: '[RESET_UNSURE] 不確定有沒有完成，請靠近節點再確認一次')
            : step(OwnerKind.answer, detail: detail, resetSearchS: searchS),
        _ => super.onFrame(frame: frame),
      };
}

void main() {
  final rust = FakeRust();
  setUpAll(() => RustLib.initMock(api: rust));

  Rig rig() => Rig(rust, make: ResetSession.new);
  ResetSession ses(Rig r) => r.session as ResetSession;

  test('A3: an OK is an answer whose value is the seconds to search; nothing is written to the phone', () async {
    final r = rig();
    ses(r).searchS = 90;
    final a = await r.run(r.c.reset);
    expect((a.kind, a.value), (ReplyKind.answer, 90));
    expect(a.text, startsWith('[RESET_UNSURE]'));
    expect(ses(r).asked, ['op/nonce', 'reset']);
    expect(r.cas, isEmpty, reason: 'the console writes no record for a reset');
    await r.c.close();
  });

  test('A2: a refusal that leaves the record alone is an answer with 0 seconds', () async {
    final r = rig();
    ses(r)
      ..searchS = 0
      ..detail = '[REQ_FAIL] 恢復出廠沒有成功：節點的儲存有問題';
    final a = await r.run(r.c.reset);
    expect((a.kind, a.value), (ReplyKind.answer, 0));
    expect(a.text, contains('節點的儲存有問題'));
    await r.c.close();
  });

  test('not sent: op/nonce refused, or the phone could not sign -> 0 seconds, the words say nothing went out', () async {
    var r = rig();
    ses(r).nonceRefused = true;
    var a = await r.run(r.c.reset);
    expect((a.kind, a.value), (ReplyKind.answer, 0));
    expect(a.text, contains('沒有送出'));
    expect(ses(r).asked, ['op/nonce']);
    await r.c.close();
    r = rig()..signOwnerFail = Exception('keystore');
    // a platform error that is not a PlatformException ends the request as a link failure before any `sent` write
    a = await r.run(r.c.reset);
    expect(a.kind, ReplyKind.notSent);
    expect(a.text, notSentLine);
    expect(ses(r).asked, ['op/nonce']);
    await r.c.close();
  });

  test('the link is lost before the reset is written: not sent (no search)', () async {
    final r = rig();
    r.radio.silent = true; // op/nonce is never answered
    final f = r.run(r.c.reset, ms: 60000);
    await r.clock.run(1000);
    r.radio.drop();
    final a = await f;
    expect((a.kind, a.text), (ReplyKind.notSent, notSentLine));
    expect(a.value, isNull);
    await r.c.close();
  });

  test('the link is lost after the reset was written: unclear with the reset line (the caller searches)', () async {
    final r2 = rig();
    r2.radio.silent = true;
    final f2 = r2.run(r2.c.reset, ms: 60000);
    await r2.clock.run(100);
    r2.radio.silent = false;
    // hand the console its op/nonce answer by hand, then keep the node silent for the reset
    r2.radio.silent = true;
    r2.radio.tx.add([fNonce + 1]);
    await r2.clock.run(100);
    expect(r2.radio.written, [fNonce, fReset]);
    r2.radio.drop();
    final a2 = await f2;
    expect((a2.kind, a2.text), (ReplyKind.unclear, resetUnclearLine));
    expect(a2.sessionAlive, isFalse);
    await r2.c.close();
  });

  test('no answer to a written reset within the wait: unclear with the reset line', () async {
    final r = rig();
    r.radio.silent = true;
    final f = r.run(r.c.reset, ms: 120000);
    await r.clock.run(100);
    r.radio.tx.add([fNonce + 1]);
    final a = await f;
    expect(r.radio.written, [fNonce, fReset]);
    expect((a.kind, a.text), (ReplyKind.unclear, resetUnclearLine));
    await r.c.close();
  });

  test('Rust ends the session on the reset\'s answer (a transport error): unclear, never 「沒有送出」', () async {
    final r = rig();
    ses(r).ended = true;
    final a = await r.run(r.c.reset);
    expect((a.kind, a.text), (ReplyKind.unclear, resetUnclearLine));
    await r.c.close();
  });
}
