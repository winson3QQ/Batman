// #255 owner reset (docs/design/255-owner-reset.md §3.6; trace A2, A3, A5, A8): from the request's reply to the phone's
// record. The record is removed only after the search proved the node; an OK alone removes nothing; the refusals
// that can only come before the node's commit and a request that never went out do not even search.
//
// Negative controls (mutants, never committed; run 2026-12-05, results in the PR):
//   MD1 resetFlow removes on an OK without the search            -> 'A3: an OK alone removes nothing' fails
//   MD2 E_BUSY's reply (30 s) taken as "nothing happened"         -> 'A2: E_BUSY after a commit ...' fails
//   MD3 recheckFlow removes without asking                        -> 'A5: ... asks before removing' fails
//   MD4 a failed search still removes                             -> 'A3: the time runs out ...' fails
import 'package:batman_app/src/flows/op_session.dart';
import 'package:batman_app/src/flows/owner_console.dart';
import 'package:batman_app/src/flows/reset_flow.dart';
import 'package:batman_app/src/nodelink/node_link.dart' show LoginForEnd;
import 'package:flutter_test/flutter_test.dart';

const okText = '[RESET_UNSURE] 節點回報已恢復出廠，但還沒確認到，請靠近節點再確認一次';
const busyText = '[REQ_FAIL] 恢復出廠沒有成功：節點正在更新或有變更等重開，稍後再試';

class Rig {
  Rig(this.op, {this.found = false, this.removeErr});
  OpReply op;
  bool? found;
  String? removeErr;
  final log = <String>[];

  ResetFlowDeps get deps => ResetFlowDeps(
        send: () async {
          log.add('send');
          return op;
        },
        search: (b) async {
          log.add('search ${b.inSeconds}');
          return found;
        },
        remove: () async {
          log.add('remove');
          return removeErr;
        },
        onSearch: (b) => log.add('phase ${b.inSeconds}'),
      );
}

OpReply answer(String text, int secs) => OpReply(OpEnd.done, reply: ConsoleReply(ReplyKind.answer, text, value: secs));

void main() {
  test('A3: an OK alone removes nothing — the node is searched for, and only proof removes the record', () async {
    final r = Rig(answer(okText, 90), found: true);
    final res = await resetFlow(r.deps);
    expect(r.log, ['send', 'phase 90', 'search 90', 'remove']);
    expect((res.end, res.line), (ResetEnd.removed, resetDoneLine));
  });

  test('A3: the time runs out without proof -> the record stays, with the OK\'s own line', () async {
    final r = Rig(answer(okText, 150), found: false);
    final res = await resetFlow(r.deps);
    expect(r.log, ['send', 'phase 150', 'search 150']);
    expect((res.end, res.line, res.searched), (ResetEnd.kept, okText, true));
  });

  test('A3: no reply to a written request -> 150 s search; found -> removed, not found -> 「不確定」', () async {
    final unclear = OpReply(OpEnd.done, reply: const ConsoleReply(ReplyKind.unclear, resetUnclearLine, sessionAlive: false));
    var r = Rig(unclear, found: true);
    expect((await resetFlow(r.deps)).end, ResetEnd.removed);
    expect(r.log, ['send', 'phase 150', 'search 150', 'remove']);
    r = Rig(unclear, found: false);
    final res = await resetFlow(r.deps);
    expect((res.end, res.line), (ResetEnd.kept, resetUnclearLine));
    expect(r.log, isNot(contains('remove')));
  });

  test('A2: E_BUSY after a commit (provd answers it by itself) — the 30 s search finds the node reset', () async {
    final r = Rig(answer(busyText, 30), found: true);
    final res = await resetFlow(r.deps);
    expect(r.log, ['send', 'phase 30', 'search 30', 'remove']);
    expect(res.end, ResetEnd.removed);
  });

  test('A2: E_BUSY and nothing found -> its own line, the record stays', () async {
    final r = Rig(answer(busyText, 30), found: false);
    final res = await resetFlow(r.deps);
    expect((res.end, res.line), (ResetEnd.kept, busyText));
    expect(r.log, ['send', 'phase 30', 'search 30']);
  });

  test('A2: the refusals before the commit (0 s) and a request not sent never search and never remove', () async {
    for (final reply in [
      answer('[REQ_FAIL] 恢復出廠沒有成功：這支手機不是這台的擁有者，或節點還在網路裡', 0),
      answer('[REQ_FAIL] 恢復出廠沒有成功：節點的儲存有問題', 0),
      answer('[REQ_FAIL] 這台節點的版本還沒有恢復出廠，請先更新', 0),
      OpReply(OpEnd.done, reply: const ConsoleReply(ReplyKind.notSent, '[REQ_FAIL] 沒有送出 — 請再按一次', sessionAlive: false)),
      OpReply(OpEnd.done, reply: const ConsoleReply(ReplyKind.refused, '另一個操作還在進行')),
      OpReply(OpEnd.done, reply: const ConsoleReply(ReplyKind.ended, '連線出錯', sessionAlive: false)),
    ]) {
      final r = Rig(reply, found: true);
      final res = await resetFlow(r.deps);
      expect(r.log, ['send'], reason: reply.reply!.text);
      expect((res.end, res.line), (ResetEnd.kept, reply.reply!.text));
    }
  });

  test('the request did not run (busy, no login, gone, lease lost before it): nothing searched, the page words it', () async {
    for (final op in [
      const OpReply(OpEnd.busy, busyName: '軟體更新'),
      const OpReply(OpEnd.login, login: LoginForEnd.notFound),
      const OpReply(OpEnd.gone),
      const OpReply(OpEnd.leaseLost),
    ]) {
      final r = Rig(op, found: true);
      final res = await resetFlow(r.deps);
      expect(r.log, ['send'], reason: '$op');
      expect((res.end, res.op), (ResetEnd.kept, op));
    }
  });

  test('an error after the lease was held may be after the write: search 150 s, never 「沒有送出」', () async {
    final r = Rig(const OpReply(OpEnd.failed), found: false);
    final res = await resetFlow(r.deps);
    expect(r.log, ['send', 'phase 150', 'search 150']);
    expect((res.end, res.line), (ResetEnd.kept, resetUnclearLine));
  });

  test('the lease went while the answer was read: what the answer made still decides', () async {
    final r = Rig(OpReply(OpEnd.leaseLost, reply: const ConsoleReply(ReplyKind.leaseLost, okText, value: 120)), found: true);
    final res = await resetFlow(r.deps);
    expect(r.log, ['send', 'phase 120', 'search 120', 'remove']);
    expect(res.end, ResetEnd.removed);
  });

  test('proven, but the removal fails (no lease, no copy): its line, the record stays', () async {
    final r = Rig(answer(okText, 90), found: true, removeErr: '沒有辦法先留一份副本，所以沒有移除。紀錄維持原樣。');
    final res = await resetFlow(r.deps);
    expect((res.end, res.line), (ResetEnd.removeFailed, '沒有辦法先留一份副本，所以沒有移除。紀錄維持原樣。'));
  });

  test('the search could not start (the radio is taken): the record stays and the line says so', () async {
    final r = Rig(answer(okText, 90), found: null);
    final res = await resetFlow(r.deps);
    expect(res.end, ResetEnd.kept);
    expect(res.line, contains(resetSearchBusy));
    expect(r.log, isNot(contains('remove')));
  });

  test('A5: 「再確認一次」 searches 30 s and asks before removing; 「取消」 keeps the record', () async {
    var asked = 0;
    var r = Rig(const OpReply(OpEnd.gone), found: true);
    var res = await recheckFlow(r.deps, ask: () async {
      asked++;
      return false;
    });
    expect(r.log, ['phase 30', 'search 30'], reason: 'no request is sent, and no removal without a yes');
    expect((asked, res.end), (1, ResetEnd.kept));
    r = Rig(const OpReply(OpEnd.gone), found: true);
    res = await recheckFlow(r.deps, ask: () async => true);
    expect(r.log, ['phase 30', 'search 30', 'remove']);
    expect(res.end, ResetEnd.removed);
  });

  test('A5 / A8: 「再確認一次」 without proof asks nothing and removes nothing (the node may be another phone\'s now)', () async {
    var asked = 0;
    final r = Rig(const OpReply(OpEnd.gone), found: false);
    final res = await recheckFlow(r.deps, ask: () async {
      asked++;
      return true;
    });
    expect(r.log, ['phase 30', 'search 30']);
    expect((asked, res.end, res.line, res.searched), (0, ResetEnd.kept, resetUnclearLine, true));
  });

  test('A5: proven and yes, but the removal fails -> the removal\'s own line', () async {
    final r = Rig(const OpReply(OpEnd.gone), found: true, removeErr: '另一個操作還在進行：軟體更新');
    final res = await recheckFlow(r.deps, ask: () async => true);
    expect((res.end, res.line), (ResetEnd.removeFailed, '另一個操作還在進行：軟體更新'));
  });
}
