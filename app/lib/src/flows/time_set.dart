// #174 design v5 D8 (owner decision O2, 2026-12-10): the App gives a node the phone's time by itself — no tap — when a
// fresh status read says so (Rust `StatusView.time_auto`: the node does not know its time, its RTC is not usable, NTP
// is still on, or it differs from the phone by more than 120 s). At most once per node while a page is open: a node
// that keeps differing (a phone set to the wrong time, NTP pulling it back) is not sent to in a loop.
import '../rust/api/owner.dart' show StatusView;
import 'op_session.dart';

class TimeAuto {
  final _tried = <String>{};

  /// The operation's reply when it was started, null when nothing was due (or it was tried already for [id]).
  Future<OpReply?> maybe(OpDeps d, String id, StatusView? v, {required bool Function() gone}) async {
    if (v == null || !v.fresh || !v.timeAuto || !_tried.add(id)) return null;
    return OpSession.once(d, id, '校正時間', (c, gone) => c.timeSet(), gone: gone);
  }
}
