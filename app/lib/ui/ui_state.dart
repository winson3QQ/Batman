// #329 design §4.6 `ui/state-v1`: what the screens remember between runs — the welcome / home-tip flags and, per node,
// a nickname and the last status kind with its read time. Display only: nothing decides anything from it, so every
// read problem is "absent" (fail-open) and every write problem is logged and retried at the next write. UiState is the
// only writer of `ui/state-v1` and writes nothing else; it needs no lease (it is not a key record).
import 'dart:async';

import 'package:flutter/services.dart';

import '../src/rust/api/claim.dart' show storeRemove, storeSealParams;
import '../src/rust/api/owner.dart' show listNodes, storeReadSealed, storeWriteCas;
import 'cbor_mini.dart';

const uiRel = 'ui/state-v1';
const nickMax = 24;
const lookKinds = {'ok', 'warn', 'bad', 'unk'};
/// Every control, format, line and paragraph separator character, by Unicode category (review r2 D-m1, r3 E-m4).
final _unsafe = RegExp(r'[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]', unicode: true);

/// One node's display memory.
class UiNode {
  const UiNode({this.nick, this.look, this.readAt});
  final String? nick; // ≤ 24 characters
  final String? look; // ok / warn / bad / unk
  final int? readAt; // UTC seconds

  UiNode copy({String? nick, String? look, int? readAt, bool clearNick = false}) =>
      UiNode(nick: clearNick ? null : (nick ?? this.nick), look: look ?? this.look, readAt: readAt ?? this.readAt);
}

/// The record header could not be read (NotARecord / UnknownVersion): a write must remove the file first (F39).
class UiHeaderBad implements Exception {}

/// The record file. The app's is [RecordUiStore]; tests use a map.
abstract class UiStore {
  /// null = no record; (generation, null) = a record that does not open; throws [UiHeaderBad].
  Future<(int, Uint8List?)?> read();

  /// Replace the record when it is at [expectedGen] (0 = none); returns the new generation.
  Future<int> write(int expectedGen, Uint8List plain);
  Future<void> remove();
  Future<List<String>> nodeIds();
}

class UiState {
  UiState(this.store, {this.log});
  final UiStore store;
  final void Function(String line)? log;

  bool welcomed = false;
  bool homeTip = false;
  final Map<String, UiNode> nodes = {};

  /// #255 (owner, 2026-12-06): a verb that reboots the node answers with how long it will be away ({5: reboot_in_s,
  /// 6: expected_down_s}, `node/sl3verbs.go`), and a page that said it succeeded must not hand the user back to
  /// 「正在找節點…」 during that window. id -> what the app waits for from that node.
  ///
  /// #255 radio owner design v3 §10b / §8: two kinds. A REBOOT (the answer's key 5, or the link going during an
  /// apply in place): the pages count down. An APPLY in place: no countdown. While either runs the node's reset and
  /// removal are closed ([busyLeft]); when the time passes and the node was not read again it is [overdue] — the
  /// pages then say so, and never invite a re-claim or a removal of a node the phone still owns.
  ///
  /// NOT in the record on purpose: the record rejects a field it does not know (`node field outside the list`), so a
  /// new key would make an older build drop the whole state. Every wait is bounded here ([maxWaitS], [overdueForS]),
  /// whatever the node said, so losing it when the app is killed only brings back the old wording for some minutes.
  final Map<String, _Wait> _wait = {};

  /// The wall clock (tests move it).
  DateTime Function() now = DateTime.now;
  int get _ms => now().toUtc().millisecondsSinceEpoch;

  /// The longest the app waits for a node, whatever the node's answer said (the seconds come from the node: key 5 and
  /// key 6 are each bounded to 600 s by Rust, key 8 + key 6 to 900 s). A hostile or broken node cannot close its own
  /// reset and removal for longer than this.
  static const maxWaitS = 1200;

  /// How long a node that did not come back is shown as such ([overdue]). After it the ordinary words return —
  /// with their 「再確認一次」 and re-claim hint, which are the way out when the node was reset or re-flashed meanwhile.
  static const overdueForS = 600;

  /// A node answers a verb that reboots it and goes down `reboot_in_s` later (5, 20 for a network switch,
  /// sl3verbs.go), and needs about 30 s to boot. A read taken within `reboot_in_s` + this many seconds of the answer
  /// is from before the reboot and does not end the wait.
  static const rebootGraceS = 25;

  int _bounded(int s) => s > maxWaitS ? maxWaitS : s;

  /// The node reboots [inS] seconds from now and will be back within [s] seconds from now (0 or less: nothing is
  /// expected).
  void markDown(String id, int s, {int inS = 5}) {
    if (s <= 0) return;
    final until = _ms + _bounded(s) * 1000;
    final grace = ((inS < 0 ? 0 : _bounded(inS)) + rebootGraceS) * 1000;
    _wait[id] = _Wait(_ms, until, until, grace);
  }

  /// The node applies a change in place; its result takes at most [s] seconds (0 or less: nothing is expected).
  void markApply(String id, int s) {
    if (s <= 0) return;
    _wait[id] = _Wait(_ms, _ms + _bounded(s) * 1000, 0, 0);
  }

  /// The link went while the node applied in place: it is on its fallback reboot, back within [s] seconds. The
  /// countdown starts; how long the node stays closed is still the apply's own limit (nothing is opened earlier).
  /// Without an apply being waited for this is [markDown].
  void markFallback(String id, int s) {
    final w = _wait[id];
    if (w == null || w.graceMs != 0 || _ms >= w.until) return markDown(id, s);
    if (s <= 0 || w.downUntil != 0) return; // said once: the countdown does not start over
    final d = _ms + _bounded(s) * 1000;
    // from now: a read taken while the node applied (before the link went) is not a read of the rebooting node
    // (security review 2026-12-14 L4); `until` stays the apply's own limit
    _wait[id] = _Wait(_ms, w.until, d < w.until ? d : w.until, 0);
  }

  /// The node did not finish and cannot recover by itself: [overdue] from now, until it is read again.
  void markStuck(String id) => _wait[id] = _Wait(_ms, _ms, 0, 0);

  /// A read of the node taken at [at] is from before the reboot this app counts down for (a reboot the answer
  /// announced: within its grace; a fallback reboot: before the apply began). It says how the node was, not how it is
  /// while it reboots: the pages do not show it as fresh (#255 §10b; real-device finding 2026-12-14). Ending the wait
  /// is [seen]'s, unchanged.
  bool readBeforeDown(String id, DateTime at) {
    final w = _wait[id];
    if (w == null || w.downUntil == 0 || _ms >= w.downUntil) return false;
    return at.toUtc().millisecondsSinceEpoch < w.since + w.graceMs;
  }

  /// Seconds until the node is expected back from a reboot, 0 when none is expected or the window has passed.
  int downLeft(String id) => _left(_wait[id]?.downUntil ?? 0);

  /// Seconds the node is still expected to be busy (rebooting or applying), 0 when nothing is expected.
  int busyLeft(String id) => _left(_wait[id]?.until ?? 0);

  int _left(int until) {
    final left = ((until - _ms) / 1000).ceil();
    return left > 0 ? left : 0;
  }

  /// The time passed and the node was not read again — said for [overdueForS], then the wait is forgotten.
  bool overdue(String id) {
    final w = _wait[id];
    if (w == null || _ms < w.until) return false;
    if (_ms >= w.until + overdueForS * 1000) {
      _wait.remove(id);
      return false;
    }
    return true;
  }

  /// A fresh read of the node taken at [at], with where its last change stands ([StatusView.op]). It ends the wait
  /// when it is from after the change — after a reboot: from after the node came back — and the node does not say it
  /// is still applying or stuck. A node that answers 「still applying」 is not rebooting: the countdown of a fallback
  /// reboot ends, the wait goes on.
  void seen(String id, DateTime at, {required String op}) {
    final w = _wait[id];
    if (w == null) return;
    final ms = at.toUtc().millisecondsSinceEpoch;
    if (op == 'pending' || op == 'stuck') {
      if (w.graceMs == 0 && w.downUntil != 0 && ms >= w.since) _wait[id] = _Wait(w.since, w.until, 0, 0);
      return;
    }
    if (ms >= w.since + w.graceMs) _wait.remove(id);
  }

  // ---- a key change this phone takes part in (#255 radio owner design v3 §10b; 255-app-switch-design-v3.md §19) --

  /// After a node took a key switch it is on the new key some 20 s later; it links again only when the other nodes
  /// have changed too, and the nodes not changed yet lose it. Owner 2026-12-13 (after the device run): while that is
  /// going on, EVERY node of the network says its 「no other node heard / linked」 verdict as what it is then
  /// ([settling]). It is going on from this phone's first switch of one of the network's nodes until this long after
  /// its last: each switch starts the time again, so it lasts as long as the leader takes from node to node, not a
  /// fixed while. After it every node's own sentence returns.
  /// ⚠️ A conservative value: the node does not report its key version, so the end cannot be read from the nodes.
  static const rekeySettleS = 1800;
  final Map<String, (int, int)> _rekey = {}; // network id -> (UTC ms of its first switch, UTC ms of its last)

  /// `SendDeps.switched`: the node [id] of the network [netId] took the switch. [awayS] > 0: it said it reboots to
  /// change over (the countdown, its reset closed — [markDown]; `network/switch` reboots 20 s after its answer,
  /// sl3verbs.go).
  void keySwitched(String id, int awayS, String netId) {
    final net = netId.toLowerCase();
    if (net.isNotEmpty) {
      final r = _rekey[net];
      _rekey[net] = (r != null && _ms < r.$2 + rekeySettleS * 1000 ? r.$1 : _ms, _ms);
    }
    log?.call('ui: key switch taken by …${id.length > 4 ? id.substring(id.length - 4) : id}, reboot ${awayS > 0 ? '$awayS s' : 'none'}');
    if (awayS > 0) markDown(id, awayS, inS: 20);
  }

  /// The network [netId] is changing its key ([keySwitched]) — and, given [readAt], the read was taken after its
  /// first switch (a verdict read before it has nothing to do with it; code review before the PR, finding 1).
  bool settling(String netId, {DateTime? readAt}) {
    final net = netId.toLowerCase();
    final r = _rekey[net];
    if (r == null) return false;
    if (_ms >= r.$2 + rekeySettleS * 1000) {
      _rekey.remove(net);
      return false;
    }
    return readAt == null || readAt.toUtc().millisecondsSinceEpoch >= r.$1;
  }

  /// Some node is rebooting or applying (a page that shows several nodes ticks while this holds).
  bool get anyBusy => _wait.keys.any((id) => busyLeft(id) > 0);

  /// Calls [tick] every second while [busy] holds, and once more after it stopped (the page then shows what
  /// follows: the lock is gone, or the node is overdue). The caller cancels it with the page.
  static Timer waitTicker(bool Function() busy, void Function() tick) {
    var was = false;
    return Timer.periodic(const Duration(seconds: 1), (_) {
      final b = busy();
      if (b || was) tick();
      was = b;
    });
  }

  /// Whatever the app waited for is over (the page that waited got its result).
  void clearDown(String id) => _wait.remove(id);

  int _gen = 0;
  bool _headerBad = false;
  bool _reread = false;
  final Map<String, int> _savedReadAt = {};

  /// Defaults on any problem; nodes without a record are dropped.
  Future<void> load() async {
    try {
      final r = await store.read();
      if (r != null) {
        _gen = r.$1;
        final plain = r.$2;
        if (plain != null) _parse(plain);
      }
    } on UiHeaderBad {
      _headerBad = true;
      log?.call('ui/state-v1: not a record or unknown version, taken as absent');
    } catch (e) {
      log?.call('ui/state-v1: unreadable ($e), taken as absent');
      _reread = true;
    }
    try {
      final ids = (await store.nodeIds()).toSet();
      nodes.removeWhere((id, _) => !ids.contains(id));
    } catch (_) {}
    for (final e in nodes.entries) {
      final t = e.value.readAt;
      if (t != null) _savedReadAt[e.key] = t;
    }
  }

  void _parse(Uint8List plain) {
    final Object v;
    try {
      v = cborDecode(plain);
      if (v is! Map<Object, Object> || v.keys.any((k) => k is! int || k < 1 || k > 4) || v[1] != 1) {
        throw const FormatException('not version 1 or a field outside the list');
      }
      final w = v[2] ?? false, h = v[3] ?? false, t = v[4] ?? const <Object, Object>{};
      if (w is! bool || h is! bool || t is! Map<Object, Object>) throw const FormatException('field type');
      final parsed = <String, UiNode>{};
      t.forEach((id, n) {
        if (id is! String || n is! Map<Object, Object>) throw const FormatException('node table');
        if (n.keys.any((k) => k != 1 && k != 2 && k != 4)) throw const FormatException('node field outside the list');
        final nick = n[1], look = n[2], at = n[4];
        if (nick != null && (nick is! String || nick.runes.length > nickMax || nick.trim().isEmpty || _unsafe.hasMatch(nick))) {
          throw const FormatException('nickname'); // control or direction characters never reach the screen (B-m1)
        }
        if (look != null && (look is! String || !lookKinds.contains(look))) throw const FormatException('kind');
        // a time the screen can show (1970 .. 2100) — a value out of range would throw where it is drawn (review B-m1)
        if (at != null && (at is! int || at < 0 || at > 4102444800)) throw const FormatException('time');
        parsed[id] = UiNode(nick: nick as String?, look: look as String?, readAt: at as int?);
      });
      welcomed = w;
      homeTip = h;
      nodes
        ..clear()
        ..addAll(parsed);
    } on FormatException catch (e) {
      log?.call('ui/state-v1: body not usable ($e), taken as absent; the next write overwrites it');
    }
  }

  Uint8List encode() => cborEncode(<Object, Object>{
        1: 1,
        if (welcomed) 2: true,
        if (homeTip) 3: true,
        4: <Object, Object>{
          for (final e in nodes.entries)
            e.key: <Object, Object>{
              if (e.value.nick != null) 1: e.value.nick!,
              if (e.value.look != null) 2: e.value.look!,
              if (e.value.readAt != null) 4: e.value.readAt!,
            },
        },
      });

  Future<void>? _saving;

  /// One write at a time (review B-m9): a write asked while one runs waits for it, then writes the latest state.
  Future<void> _save() {
    final prev = _saving;
    final next = (prev ?? Future<void>.value()).then((_) => _saveNow());
    _saving = next;
    return next.whenComplete(() {
      if (identical(_saving, next)) _saving = null;
    });
  }

  Future<void> _saveNow() async {
    try {
      if (_headerBad) {
        await store.remove();
        _headerBad = false;
        _gen = 0;
      }
      if (_reread) {
        final r = await store.read();
        _gen = r?.$1 ?? 0;
        _reread = false;
      }
      _gen = await store.write(_gen, encode());
      _savedReadAt
        ..clear()
        ..addAll({for (final e in nodes.entries) if (e.value.readAt != null) e.key: e.value.readAt!});
    } on UiHeaderBad {
      _headerBad = true;
      log?.call('ui/state-v1: write refused (header), removed next time');
    } catch (e) {
      _reread = true; // a CAS that did not match, Keystore, the disk: not shown, tried again at the next write
      log?.call('ui/state-v1: not written ($e)');
    }
  }

  Future<void> setWelcomed() async {
    if (welcomed) return;
    welcomed = true;
    await _save();
  }

  Future<void> setHomeTip() async {
    if (homeTip) return;
    homeTip = true;
    await _save();
  }

  /// A round's reads: the time is kept in memory; the record is written only when a node's kind changed.
  Future<void> noteReads(Map<String, (String, DateTime)> reads) async {
    var changed = false;
    reads.forEach((id, r) {
      final (look, at) = r;
      if (!lookKinds.contains(look)) return;
      final old = nodes[id];
      if (old?.look != look) changed = true;
      nodes[id] = (old ?? const UiNode()).copy(look: look, readAt: at.toUtc().millisecondsSinceEpoch ~/ 1000);
    });
    if (changed) await _save();
  }

  /// Entering the background: write once when a read time is newer than the record's.
  Future<void> background() async {
    final newer = nodes.entries.any((e) => e.value.readAt != null && e.value.readAt! > (_savedReadAt[e.key] ?? -1));
    if (newer) await _save();
  }

  /// 3.2 (design §5.3, plan §2.7): this phone's name for a node — trimmed, 1–24 characters, and refused (not
  /// stripped) when it holds a control, format, line or paragraph separator character. Null once saved, else why not.
  Future<String?> setNick(String id, String raw) async {
    final s = raw.trim();
    if (_unsafe.hasMatch(s)) return '名字裡有不能用的字元';
    final n = s.runes.length;
    if (n < 1 || n > nickMax) return '名字要 1 到 $nickMax 個字';
    nodes[id] = (nodes[id] ?? const UiNode()).copy(nick: s);
    await _save();
    return null;
  }

  /// 「從這支手機移除這台節點」: its nickname and status go too.
  Future<void> forget(String id) async {
    _wait.remove(id); // #255 §10b: what the app waited for belonged to that record (a network's key change is not)
    if (nodes.remove(id) != null) await _save();
  }
}

/// The app's store: `ui/state-v1` in the record store, sealed with the record key (Keystore).
class RecordUiStore implements UiStore {
  RecordUiStore(this.dir, this.platform);
  final String dir;
  final MethodChannel platform;

  static bool _header(Object e) => '$e'.contains('NotARecord') || '$e'.contains('UnknownVersion');

  @override
  Future<(int, Uint8List?)?> read() async {
    final r = await storeReadSealed(dir: dir, rel: uiRel).catchError((Object e) => throw (_header(e) ? UiHeaderBad() : e));
    if (r == null) return null;
    Uint8List? plain;
    try {
      plain = await platform.invokeMethod<Uint8List>('open', {'sealed': r.sealed, 'aad': r.aad});
    } catch (_) {
      plain = null; // does not open (a new install's key): absent, overwritten by CAS at this generation
    }
    return (r.generation.toInt(), plain);
  }

  @override
  Future<int> write(int expectedGen, Uint8List plain) async {
    final p = await storeSealParams(dir: dir, rel: uiRel).catchError((Object e) => throw (_header(e) ? UiHeaderBad() : e));
    if (p.generation.toInt() != expectedGen + 1) throw StateError('ui/state-v1 changed on disk');
    final sealed = (await platform.invokeMethod<Uint8List>('seal', {'plain': plain, 'aad': p.aad}))!;
    return (await storeWriteCas(dir: dir, rel: uiRel, expectedGen: BigInt.from(expectedGen), sealed: sealed)).toInt();
  }

  @override
  Future<void> remove() => storeRemove(dir: dir, rel: uiRel);

  @override
  Future<List<String>> nodeIds() => listNodes(dir: dir);
}

class _Wait {
  const _Wait(this.since, this.until, this.downUntil, this.graceMs);

  /// UTC ms: when the wait began; when the node must have a result by (it is closed until then, overdue after);
  /// when a reboot's countdown ends (0: no countdown).
  final int since, until, downUntil;

  /// A read within this many ms of [since] is from before the node's reboot (0: not a reboot the node announced).
  final int graceMs;
}
