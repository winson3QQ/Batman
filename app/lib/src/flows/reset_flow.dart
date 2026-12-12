// #255 owner reset (docs/design/255-owner-reset.md §3.6): 「恢復出廠設定」 from the request to the phone's record.
// After `reset` is sent there is one path, with or without an OK:
//   - an answer that can only come before the node's commit (not the owner, storage, an old image), or a request
//     that was never written -> the record stays, the line is shown;
//   - anything else (OK, no answer, E_BUSY, E_REJECTED, an unknown code, an error after the write) -> search for the
//     node as unclaimed and make it prove itself ([ResetFlowDeps.search]); only proof removes the record, through the
//     existing removal ([ResetFlowDeps.remove]: lease, keep a copy, remove, forget).
// The page's 「再確認一次」 is [recheckFlow]: the same search, and a question before the removal (the owner did not just
// send a reset).
import 'op_session.dart';
import 'owner_console.dart';

enum ResetEnd {
  /// Proven and the record is gone: [ResetResult.line] is [resetDoneLine].
  removed,

  /// The record is where it was. [ResetResult.line] says why, or [ResetResult.op] does (nothing was sent).
  kept,

  /// Proven, but the existing removal could not remove the record: its own line; the record stays.
  removeFailed,
}

class ResetResult {
  const ResetResult(this.end, {this.line = '', this.op, this.searched = false});
  final ResetEnd end;
  final String line;

  /// Set when the request did not run (busy, no login, the page gone, the lease lost before anything was sent): the
  /// page shows it with its own words for an operation that did not start (opLine).
  final OpReply? op;

  /// A search ran (and found no proof when [end] is kept).
  final bool searched;
}

class ResetFlowDeps {
  const ResetFlowDeps({required this.send, required this.search, required this.remove, this.onSearch});

  /// OpSession.once with OwnerConsole.reset.
  final Future<OpReply> Function() send;

  /// ResetCheck.run under a lease of its own: true = proven; false = not; null = could not start (another operation
  /// holds the radio).
  final Future<bool?> Function(Duration budget) search;

  /// The existing removal (keep a copy, remove, forget): null = removed, else the line to show.
  final Future<String?> Function() remove;

  /// The search starts and may take this long (the page says 「正在確認…」).
  final void Function(Duration budget)? onSearch;
}

/// The note added to a search that could not start: the question stays open, the record stays.
const resetSearchBusy = '另一個操作還在進行，沒有辦法確認。';

/// Shown under a "not sure" end (design §5 R3: the node may now belong to another phone, so neither way of talking
/// to it works): how to get rid of the record by hand.
const resetManualNote = '確定這台已經不是你的，可以用「從這支手機移除這台節點」。';

/// 「再確認一次」 that found no unclaimed node proving itself (#255: nothing was being done, so not 「不確定有沒有完成」)
const recheckNotFoundLine = '沒有找到已恢復出廠的這台節點。手機裡的紀錄沒有改動。';

Future<ResetResult> resetFlow(ResetFlowDeps d) async {
  final op = await d.send();
  int secs;
  String unsure;
  final r = op.reply;
  if (op.end == OpEnd.failed) {
    // an error after the lease was held may come after the write (op_session.dart): never 「沒有送出」
    secs = resetDownDefault.inSeconds;
    unsure = resetUnclearLine;
  } else if (r == null) {
    return ResetResult(ResetEnd.kept, op: op); // busy, no login, gone, the lease lost before a request
  } else {
    // the lease check may have turned the kind into leaseLost: what the answer made is kept, so read that
    final v = r.value;
    if (v is int) {
      secs = v;
      unsure = r.text;
    } else if (r.text == resetUnclearLine) {
      secs = resetDownDefault.inSeconds;
      unsure = r.text;
    } else {
      secs = 0; // refused by Rust, not sent, the session ended before the write
      unsure = r.text;
    }
  }
  if (secs <= 0) return ResetResult(ResetEnd.kept, line: unsure);
  return _searchThenRemove(d, Duration(seconds: secs), unsure, ask: null);
}

/// 「再確認一次」 on the node page: the search, then [ask] (the removal's own question, with the sentence that the node
/// says it was reset), then the removal. [unsure]: the line when nothing was proven.
Future<ResetResult> recheckFlow(ResetFlowDeps d, {required Future<bool> Function() ask, String unsure = resetUnclearLine}) =>
    _searchThenRemove(d, resetRecheck, unsure, ask: ask);

Future<ResetResult> _searchThenRemove(ResetFlowDeps d, Duration budget, String unsure,
    {required Future<bool> Function()? ask}) async {
  d.onSearch?.call(budget);
  final found = await d.search(budget);
  if (found == null) return ResetResult(ResetEnd.kept, line: '$unsure\n$resetSearchBusy');
  if (!found) return ResetResult(ResetEnd.kept, line: unsure, searched: true);
  if (ask != null && !await ask()) {
    return const ResetResult(ResetEnd.kept, line: '這台節點已經恢復出廠。手機裡的紀錄沒有移除。', searched: true);
  }
  final err = await d.remove();
  return err == null
      ? const ResetResult(ResetEnd.removed, line: resetDoneLine, searched: true)
      : ResetResult(ResetEnd.removeFailed, line: err, searched: true);
}
