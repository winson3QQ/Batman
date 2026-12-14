// #463 「換一個位址」 (design docs/design/463-address-plan-design-v3.md §5.5; trace 463-trace.md §9 A3): one tap.
//
// The flow sends `addr/repick` (over BLE: provd refuses it on the HTTP path). The node names the address it took and
// either applies it in this boot — the flow waits for the node's own report, then reads the status page — or reboots
// to apply it, and the page counts down. `known` is true only when a status page read after the answer shows the
// address the node named (key 17): the result is never the reply.
import '../../say.dart' show stripMarkers;
import '../../ui/settings_pages.dart' show opLine;
import '../rust/api/owner.dart' show RepickResult, StatusView;
import 'op_session.dart';
import 'owner_console.dart';
import 'silence_flow.dart' show appliedWait;

/// How often the flow asks the node again while it applies (provd answers one status a second per connection).
Duration repickPollEvery = const Duration(seconds: 2);

/// What one tap ended with.
class RepickEnd {
  const RepickEnd({this.known = false, this.addr = '', this.line = '', this.stuck = false, this.rebootS = -1});

  /// a status page read after the answer shows [addr]
  final bool known;

  /// the address the node named ('' = none: refused, no answer)
  final String addr;

  /// the line to show ('' = none), without markers
  final String line;

  /// applied in this boot and the node reported nothing within its limit (or said so): power-cycle
  final bool stuck;

  /// applied by a reboot: the node's down window in seconds; else -1
  final int rebootS;
}

Future<RepickEnd> repickFlow(OpDeps d, String id,
    {required bool Function() gone, required void Function(String phase) progress}) async {
  RepickResult? x;
  String? seen;
  var stuck = false;
  var line = '';
  final r = await OpSession.once(d, id, '換位址', (c, g) async {
    final a = await c.repick();
    if (a.kind != ReplyKind.answer) return a;
    line = a.text;
    x = a.value as RepickResult?;
    final want = x;
    if (want == null || want.addr.isEmpty || want.rebootS >= 0) return a;
    if (want.applyS >= 0) {
      progress('applying');
      final end = await appliedWait(c, g, Stopwatch()..start(), want.applyS.toInt(), every: repickPollEvery);
      if (end == null) return const ConsoleReply(ReplyKind.notSent, '');
      if (end == 'stuck') {
        stuck = true;
        return a;
      }
    }
    final p = await c.statusPage(hasNet: false, hasMnet: false);
    if (p.kind == ReplyKind.answer && p.value is StatusView) seen = (p.value as StatusView).addr;
    return a;
  }, gone: gone);
  final want = x;
  if (r.end != OpEnd.done || r.reply == null || r.reply!.kind != ReplyKind.answer || want == null) {
    final l = opLine(r);
    return RepickEnd(line: l.isEmpty && r.end != OpEnd.gone ? stripMarkers(repickUnclearLine) : l);
  }
  if (want.addr.isEmpty) return RepickEnd(line: stripMarkers(line));
  if (stuck) return RepickEnd(addr: want.addr, stuck: true);
  if (want.rebootS >= 0) {
    return RepickEnd(addr: want.addr, rebootS: want.rebootS.toInt(), line: '節點重新開機後會換到 ${want.addr}');
  }
  if (seen == want.addr) return RepickEnd(known: true, addr: want.addr, line: '新位址 ${want.addr}');
  return RepickEnd(addr: want.addr, line: '還沒看到新位址 ${want.addr} — 請稍後重新整理');
}
