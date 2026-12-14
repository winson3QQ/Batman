// #255 radio silence (design 255-silence-design-v3 §3.3, §5.4, §5.5): one tap on a node's silence switch.
//
// The flow sends `silence/enter` or `silence/exit` and then reads the status page. Nothing it reports about the node
// comes from the request itself: `known` is true only when a status page was read after the node's answer, and the
// switch on the page shows what that read (and every later one) says — never what was asked for.
import '../../say.dart' show stripMarkers;
import '../../ui/settings_pages.dart' show opLine;
import '../rust/api/owner.dart' show SilenceResult;
import 'op_session.dart';
import 'owner_console.dart';

/// How often the page asks the node again (provd answers one status a second per connection).
Duration silencePollEvery = const Duration(seconds: 2);

/// What one tap ended with.
class SilenceEnd {
  const SilenceEnd(
      {this.known = false,
      this.line = '',
      this.stuck = false,
      this.rebootS = -1,
      this.onAir = false,
      this.fallbackS = -1,
      this.reported = false});

  /// a status page was read after the node's answer: the page's switch can be believed again. False: the outcome is
  /// not known (no answer, the link went, nothing was sent) — the switch stays 「不確定」 until a fresh read.
  final bool known;

  /// the line under the switch ('' = none), without markers
  final String line;

  /// `silence/exit` was accepted and the node did not report a result within its own limit (or said so): power-cycle
  final bool stuck;

  /// `silence/exit` was accepted and the node reboots to apply it: its down window in seconds; else -1
  final int rebootS;

  /// `silence/enter` was accepted and the node still said "on air" when the limit ran out
  final bool onAir;

  /// `silence/exit` was applied in place and the link went meanwhile (#255 design v3 §8, §10b): the node is on its
  /// fallback reboot; the seconds left of the node's own limit (key 8), at least 1; else -1. Not 「結果不明」: the
  /// answer was received (real-device finding 2026-12-14).
  final int fallbackS;

  /// `silence/exit` was applied in place and the node reported its result (whatever the read after it gave)
  final bool reported;
}

/// [limitS]: how long after the answer to `silence/enter` a node that still says "on air" is only closing its radios
/// (Rust `silence::ENTER_LIMIT_S`). [progress]: 'closing' / 'applying', for the row's label.
Future<SilenceEnd> silenceFlow(OpDeps d, String id, bool on,
    {required int limitS,
    required bool Function() gone,
    required void Function(String phase) progress,
    void Function(int applyS)? applying}) async {
  SilenceResult? last;
  var stuck = false;
  var fallbackS = -1;
  var reported = false;
  final r = await OpSession.once(d, id, '無線電靜默', (c, g) async {
    final a = await c.silence(on);
    if (a.kind != ReplyKind.answer) return a;
    final since = Stopwatch()..start();
    while (true) {
      final s = await c.silenceState();
      if (s.kind != ReplyKind.answer) return s;
      final x = s.value as SilenceResult;
      last = x;
      if (on && x.closing && since.elapsed.inSeconds < limitS) {
        progress('closing');
        await Future<void>.delayed(silencePollEvery);
        if (g()) return s;
        continue;
      }
      if (!on && x.applyS >= 0) {
        final applyS = x.applyS.toInt();
        applying?.call(applyS);
        progress('applying');
        ConsoleReply? why;
        final end = await appliedWait(c, g, since, applyS, lost: (w) => why = w);
        if (end == null) {
          if (g()) return const ConsoleReply(ReplyKind.notSent, '');
          if (notTheLink(why)) return why!;
          final left = applyS - since.elapsed.inSeconds;
          fallbackS = left > 0 ? left : 1;
          return s;
        }
        if (end == 'stuck') {
          stuck = true;
          return s;
        }
        reported = true;
        return c.silenceState(); // the read the page's switch follows
      }
      return s;
    }
  }, gone: gone);
  final reply = r.reply;
  if (r.end != OpEnd.done || reply == null || reply.kind != ReplyKind.answer || last == null) {
    final l = opLine(r);
    return SilenceEnd(line: l.isEmpty && r.end != OpEnd.gone ? stripMarkers(silenceUnclearLine) : l, reported: reported);
  }
  final x = last!;
  if (fallbackS > 0) return SilenceEnd(fallbackS: fallbackS);
  return SilenceEnd(
      known: true,
      line: stuck ? '' : stripMarkers(x.line),
      stuck: stuck,
      rebootS: x.rebootS.toInt(),
      onAir: on && x.closing);
}

/// Waits for the node's report of the change it is applying (also #463's re-pick, repick_flow.dart): 'done' (ok / isolated / failed — the status page says
/// which), 'stuck' (the node says so, or nothing within [applyS]), or null when the link went.
Future<String?> appliedWait(OwnerConsole c, bool Function() gone, Stopwatch since, int applyS,
    {Duration? every, void Function(ConsoleReply r)? lost}) async {
  while (true) {
    if (since.elapsed.inSeconds >= applyS) return 'stuck';
    await Future<void>.delayed(every ?? silencePollEvery);
    if (gone()) return null;
    final r = await c.applyState();
    if (r.kind != ReplyKind.answer) {
      lost?.call(r);
      return null;
    }
    switch (r.value) {
      case 'ok' || 'isolated' || 'failed':
        return 'done';
      case 'stuck':
        return 'stuck';
    }
  }
}

/// Why [appliedWait] ended without a result, when it is the phone's own and not the link (security review
/// 2026-12-14 M1; as setAndReadBack): the page's lease went, or Rust refused the read. Not the node's fallback reboot.
bool notTheLink(ConsoleReply? r) => r != null && (r.kind == ReplyKind.leaseLost || r.kind == ReplyKind.refused);
