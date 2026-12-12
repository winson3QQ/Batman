// #174 design v5 D8 (owner decision O2, 2026-12-10): the App gives a node the phone's time by itself — no tap — when a
// fresh status read says so (Rust `StatusView.time_auto`: the node does not know its time, its RTC is not usable, NTP
// is still on, or it differs from the phone by more than 120 s). At most once per node while a page is open: a node
// that keeps differing (a phone set to the wrong time, NTP pulling it back) is not sent to in a loop.
//
// #255 (moved from #174, 174-rtc-trace.md:185): a node that is applying a change answers time/set with E_BUSY. That is
// not shown; the time is owed and sent again at a later fresh read ([timeBusyRetry] apart), by itself or by hand
// alike. Past [timeBusyLimit] (the longest a node applies, flow::APPLY_MAX_S) a send by hand gets the busy line.
import '../rust/api/owner.dart' show StatusView;
import 'op_session.dart';
import 'owner_console.dart' show ReplyKind;

/// Rust `clock::TIME_BUSY`
const timeBusyMark = '[TIME_BUSY]';
Duration timeBusyRetry = const Duration(seconds: 10);
const timeBusyLimit = Duration(seconds: 900);

bool timeBusy(OpReply r) =>
    r.end == OpEnd.done && r.reply != null && r.reply!.kind == ReplyKind.answer && r.reply!.text.startsWith(timeBusyMark);

class TimeAuto {
  final _tried = <String>{};
  final _owed = <String, ({Stopwatch since, Duration next, bool byHand})>{};

  /// the node said busy: the time is sent again later
  bool owed(String id) => _owed.containsKey(id);

  /// Whether [maybe] would send now (the page asks this before it starts anything).
  bool due(String id, StatusView? v) {
    if (v == null || !v.fresh) return false;
    final o = _owed[id];
    if (o != null) return o.since.elapsed >= o.next;
    return v.timeAuto && !_tried.contains(id);
  }

  /// The operation's reply when it was started and has something to show; null when nothing was due (or it was tried
  /// already for [id]) and when the node was busy.
  Future<OpReply?> maybe(OpDeps d, String id, StatusView? v,
      {required bool Function() gone, Duration limit = timeBusyLimit}) async {
    if (!due(id, v)) return null;
    _tried.add(id);
    return _send(d, id, gone, _owed[id]?.byHand ?? false, limit);
  }

  /// 「校正時間」 tapped
  Future<OpReply?> byHand(OpDeps d, String id, {required bool Function() gone}) => _send(d, id, gone, true, timeBusyLimit);

  Future<OpReply?> _send(OpDeps d, String id, bool Function() gone, bool byHand, Duration limit) async {
    final r = await OpSession.once(d, id, '校正時間', (c, gone) => c.timeSet(), gone: gone);
    final o = _owed[id];
    if (!timeBusy(r)) {
      _owed.remove(id);
      return r;
    }
    final since = o?.since ?? (Stopwatch()..start());
    if (since.elapsed >= limit) {
      _owed.remove(id);
      return byHand ? r : null;
    }
    _owed[id] = (since: since, next: since.elapsed + timeBusyRetry, byHand: byHand || (o?.byHand ?? false));
    return null;
  }
}
