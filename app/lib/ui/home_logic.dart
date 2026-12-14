// #329 design §5.1: what the home page's status area says (first row of the table that holds, top to bottom) and
// what each node row says. Pure: inputs in, words out, so the table order is tested directly (T-H1).
import '../src/nodelink/core.dart';
import '../src/rust/api/owner.dart' show StatusView;
import 'ui_state.dart' show UiNode;
import 'widgets.dart';

String last4(String id) => (id.length > 4 ? id.substring(id.length - 4) : id).toUpperCase();

/// What a screen knows about one node right now.
class NodeInfo {
  const NodeInfo({
    required this.id,
    required this.name,
    required this.state,
    required this.fresh,
    required this.shownWhy,
    this.view,
    this.readWall,
    this.prev,
    this.downLeft = 0,
    this.busyLeft = 0,
    this.overdue = false,
    this.settling = false,
  });
  final String id;
  final String name; // the nickname (UiState) or 「節點 XXXX」
  final NodeState state;
  final bool fresh; // §4.3.1 「新鮮」
  final Why? shownWhy; // overlay first (Bluetooth / permission / keys), then the node's own reason
  final StatusView? view; // the last read's status page
  final DateTime? readWall; // the last read, wall clock
  final UiNode? prev; // UiState: the kind and time of a read from an earlier run (§4.6), display only
  /// #255 (owner, 2026-12-06): seconds until the node is expected back from a reboot it told the app about
  /// (`UiState.downLeft`; 0 = nothing expected). A claim reboots the node, and a page that said it succeeded must
  /// not hand the user back to 「正在找節點…」 while that is still running.
  final int downLeft;

  /// #255 §10b: seconds the node is still rebooting or applying a change this app sent (`UiState.busyLeft`): its
  /// reset and removal are closed for that long.
  final int busyLeft;

  /// #255 §8: that time passed and the node was not read again (`UiState.overdue`).
  final bool overdue;

  /// #255 §10b (owner 2026-12-13): the node's network is changing its key — this phone switched one of its nodes
  /// (`UiState.settling`), and this read was taken after that.
  final bool settling;

  /// The node's verdict rows that only say "no other node is linked" (statuspage.rs Row::label: heard none / heard
  /// but not linked / linking / lost / not linked). While the network's key is changing that is what is expected — the
  /// nodes on the old and the new key cannot link — so for that while the row says [settleLine] in yellow, not
  /// 「請找維修人員」 in red.
  /// Every other verdict (the radio is off, no key, a fault, silence…) is said as it is.
  static const _aloneRows = {'6', '7', '8a', '8', '9a', '9c'};
  bool get settled => fresh && settling && view != null && _aloneRows.contains(view!.row) && view!.op != 'stuck';

  /// The verdict's colour and sentence as the pages show them.
  String get color => settled ? 'yellow' : state.view;
  String get sentence => settled ? settleLine : (view?.sentence ?? '');

  /// The countdown and [overdue] stand in for "not read" and "cannot find it" only — never for a reason that is not
  /// about reach (Bluetooth, the keys, an identity mismatch, a refused login).
  bool get _awayApplies => !fresh && (shownWhy == null || shownWhy == Why.notFound);
  bool get rebooting => downLeft > 0 && _awayApplies;
  bool get notBack => overdue && _awayApplies;

  // §5.1 row 6 (F46). #255 silence design v3 §3.4: a node that keeps radio silence is shown as silent, not as a node
  // waiting to be joined (joining it now can only fail: its radios stay off)
  bool get notInNetwork => view != null && view!.nodeState.toInt() == 1 && view!.silent != true;
}

/// 329-takeover.md §1.3: the node's one line on its own pages: the ⚠️ line, else its note ("" = none).
String lineOf(StatusView v) => v.warning.isNotEmpty ? v.warning : v.note;

/// 329-takeover.md §1.3: the home row's small line: a fresh read of a node in a network with a note ("" = none; no
/// view, as after an app restart: none).
String nodeRowHint(NodeInfo n) {
  final v = n.view;
  return n.fresh && v != null && !n.notInNetwork && v.note.isNotEmpty ? '有一則提醒' : '';
}

/// Which network records this phone holds (file names only; §4.3.8): net wins over mnet over mpend.
enum NetRecords { net, mnet, mpend, none, unknown }

class HomeInputs {
  const HomeInputs({
    required this.nodes,
    required this.blocked,
    this.firstRoundIds = const {},
    required this.todos,
    this.records = NetRecords.none,
  });
  final List<NodeInfo> nodes;
  final Why? blocked; // Bluetooth off / no permission / keys
  /// #329 PR 7 T8: the nodes whose first rounds of this run are not over (NodeLinkCore.firstRounds). Row 5 asks
  /// whether any node is; row 10 asks it of the node it names (code review A-m1).
  final Set<String> firstRoundIds;
  bool get firstRounds => firstRoundIds.isNotEmpty;
  final int todos;
  final NetRecords records; // row 6's button
}

enum HomeAction { none, openBluetooth, allowBluetooth, addNode, seeNode, joinNetwork, makeNetwork, seeRequest, joinTeam, refresh, showList }

class HomeHero {
  const HomeHero(this.row, this.look, this.text,
      {this.next, this.action = HomeAction.none, this.second = HomeAction.none, this.node});
  final int row; // the §5.1 table row that decided it
  final Look look;
  final String text;
  final String? next;
  final HomeAction action;
  final HomeAction second; // a secondary (text) button, row 6 only
  final String? node; // the node the action is about
}

bool _asciiAlnum(int c) => (c >= 0x30 && c <= 0x39) || (c >= 0x41 && c <= 0x5a) || (c >= 0x61 && c <= 0x7a);

/// A CJK character that is a letter (ideographs, kana, hangul): not CJK punctuation or a full-width form.
bool _cjkLetter(int c) =>
    (c >= 0x3400 && c <= 0x4dbf) ||
    (c >= 0x4e00 && c <= 0x9fff) ||
    (c >= 0xf900 && c <= 0xfaff) ||
    (c >= 0x3040 && c <= 0x30ff) ||
    (c >= 0xac00 && c <= 0xd7af) ||
    (c >= 0x20000 && c <= 0x2fa1f);

bool _gap(int? a, int? b) => a != null && b != null && ((_asciiAlnum(a) && _cjkLetter(b)) || (_cjkLetter(a) && _asciiAlnum(b)));

/// #329 PR 7 T16 (#329:222): [name] (a nickname, 「節點 XXXX」, a person's name) between the words [before] and
/// [after] of a Dart sentence: one space where an ASCII letter or digit at the name's edge meets a CJK character, none
/// next to CJK punctuation or between CJK characters. Rust's sentences keep their own format.
String nameIn(String before, String name, String after) {
  if (name.isEmpty) return '$before$after';
  final b = before.isEmpty ? null : before.runes.last, a = after.isEmpty ? null : after.runes.first;
  return '$before${_gap(b, name.runes.first) ? ' ' : ''}$name${_gap(name.runes.last, a) ? ' ' : ''}$after';
}

/// [template] with its one 「X」 replaced by [name] (the spaces by [nameIn]).
String fillX(String template, String name) {
  final i = template.indexOf('X');
  return nameIn(template.substring(0, i), name, template.substring(i + 1));
}

String _many(List<NodeInfo> ns, String one, String many) => ns.length == 1 ? fillX(one, ns.first.name) : many.replaceAll('N', '${ns.length}');

/// The §5.1 table, top to bottom. Row 9 was removed in v10 (預期離線).
HomeHero decideHome(HomeInputs i) {
  final ns = i.nodes;
  if (i.blocked == Why.bluetoothOff) return const HomeHero(1, Look.bad, '藍牙沒有打開', action: HomeAction.openBluetooth);
  if (i.blocked == Why.noPermission) {
    return const HomeHero(2, Look.bad, 'app 還沒有藍牙權限', action: HomeAction.allowBluetooth);
  }
  if (i.blocked == Why.keys) return const HomeHero(2, Look.bad, '這支手機的金鑰現在不能用', next: '請重新開啟 app；一直如此請找維修人員');
  if (ns.isEmpty) {
    // §5.2 board 2.1's words
    return const HomeHero(3, Look.unk, '還沒有節點',
        next: '掃描節點機身上的 QR code，把它加入這支手機。之後就能建立網路、看連線狀態。', action: HomeAction.addNode);
  }
  final identity = ns.where((n) => n.shownWhy == Why.identity).toList();
  if (identity.isNotEmpty) {
    return HomeHero(4, Look.bad, nameIn('', identity.first.name, '的身分和這支手機記錄的不同'),
        action: HomeAction.seeNode, node: identity.first.id);
  }
  final concluded = ns.any((n) => n.state.last != null && n.state.last != Concl.notYet && n.state.last != Concl.queued);
  if (i.firstRounds && !concluded) return const HomeHero(5, Look.busy, '正在找你的節點…', next: 'app 會自己找回節點，你不用按任何東西。通常幾秒鐘。');
  final fresh = ns.where((n) => n.fresh && n.view != null).toList();
  final notIn = fresh.where((n) => n.notInNetwork).toList();
  if (notIn.isNotEmpty) {
    // §5.1 row 6: the button follows the phone's network records (PR 2 review B-M1)
    final (act, second) = switch (i.records) {
      NetRecords.net || NetRecords.mnet || NetRecords.unknown => (HomeAction.joinNetwork, HomeAction.none),
      NetRecords.mpend => (HomeAction.seeRequest, HomeAction.none),
      NetRecords.none => (HomeAction.makeNetwork, HomeAction.joinTeam),
    };
    return HomeHero(6, Look.warn, _many(notIn, 'X還沒加入隊伍網路', '有 N 台節點還沒加入隊伍網路'),
        action: act, second: second, node: notIn.first.id);
  }
  final red = fresh.where((n) => n.color == 'red').toList();
  if (red.isNotEmpty) {
    return HomeHero(7, Look.bad,
        red.length == 1 ? '${red.first.name}：${red.first.sentence}' : '有 ${red.length} 台節點有問題',
        action: red.length == 1 ? HomeAction.seeNode : HomeAction.showList, node: red.first.id);
  }
  // #255 §8 (S5′): the node says its change failed and so did the reboot — the one thing to do is a power cycle
  final stuck = fresh.where((n) => n.view?.op == 'stuck').toList();
  if (stuck.isNotEmpty) {
    return HomeHero(7, Look.bad, stuck.length == 1 ? '${stuck.first.name}：$needsPowerCycle' : '有 ${stuck.length} 台節點要斷電重開',
        action: stuck.length == 1 ? HomeAction.seeNode : HomeAction.showList, node: stuck.first.id);
  }
  // a node the app knows is rebooting is not 「手機連不到」 for that window (it falls to the 重開中 rule below)
  final unreach = ns.where((n) => n.shownWhy != null && n.shownWhy != Why.identity && !n.rebooting).toList();
  if (unreach.isNotEmpty) {
    return HomeHero(8, Look.warn, _many(unreach, '手機連不到X', '手機連不到 N 台節點'),
        next: '可能沒開機、還在開機、離太遠，或另一支手機正在連它。',
        action: unreach.length == 1 ? HomeAction.seeNode : HomeAction.showList, node: unreach.first.id);
  }
  final stale = ns.where((n) => !n.fresh).toList();
  if (stale.isNotEmpty) {
    // §5.1 row 10 (review A-m5): the first rounds -> 正在找; devices not recognised yet -> say so; else not read yet
    final unknownNear = stale.where((n) => n.state.last == Concl.notYet).toList();
    // #255 (owner, 2026-12-06): when every node we have not read is one the app knows is rebooting (a claim does
    // that, and the node says for how long), this is not 「還沒讀到…」 — the page before this one said the change
    // succeeded. Verified on the phone the same day: the row below already said 重開中 while this line still said
    // 還沒讀到, which is the very sentence the owner complained about.
    final rebooting = stale.where((n) => n.rebooting).toList();
    if (rebooting.length == stale.length) {
      return HomeHero(
          10,
          Look.busy,
          rebooting.length == 1
              ? nameIn('', rebooting.first.name, '重開中，約 ${rebooting.first.downLeft} 秒後回來')
              : '${rebooting.length} 台節點重開中',
          action: HomeAction.refresh);
    }
    final text = i.firstRoundIds.contains(stale.first.id)
        ? nameIn('正在找', stale.first.name, '…')
        : unknownNear.isNotEmpty
            ? nameIn('附近有還沒認出來的裝置，還在找', unknownNear.first.name, '')
            : _many(stale, '還沒讀到X的狀態', '還沒讀到 N 台節點的狀態');
    return HomeHero(10, Look.unk, text, action: HomeAction.refresh);
  }
  if (i.todos > 0) return HomeHero(11, Look.warn, '有 ${i.todos} 件事要你處理');
  final yellow = fresh.where((n) => n.color == 'yellow' || (n.view?.warning.isNotEmpty ?? false)).toList();
  if (yellow.isNotEmpty) {
    final s = yellow.first.view!;
    return HomeHero(12, Look.warn, '${yellow.first.name}：${s.warning.isNotEmpty ? s.warning : yellow.first.sentence}',
        action: HomeAction.seeNode, node: yellow.first.id);
  }
  final gray = fresh.where((n) => n.color != 'green').toList();
  if (gray.isNotEmpty) {
    return HomeHero(13, Look.unk, '${gray.first.name}：${gray.first.sentence}',
        action: HomeAction.seeNode, node: gray.first.id);
  }
  // a fresh read without screen data never reads as 「一切正常」 (PR 2 review A-M2)
  final blank = ns.where((n) => n.fresh && n.view == null).toList();
  if (blank.isNotEmpty) {
    return HomeHero(13, Look.unk, '${blank.first.name}：有回應，還沒拿到狀態', action: HomeAction.seeNode, node: blank.first.id);
  }
  // 329-takeover.md §1.3: a node's note keeps home normal: the reminder in the hero's next line and the row, no button
  final noted = ns.where((n) => nodeRowHint(n).isNotEmpty).toList();
  if (noted.isNotEmpty) {
    return HomeHero(14, Look.ok, '可以使用',
        next: noted.length == 1 ? fillX('X有一則提醒，點節點看。', noted.first.name) : '${noted.length} 台節點有提醒，點節點看。');
  }
  return HomeHero(14, Look.ok, '一切正常，可以使用',
      next: ns.length == 1 ? '你的節點連上了隊伍網路。現在沒有需要你處理的事。' : '你的 ${ns.length} 台節點都連上了隊伍網路。現在沒有需要你處理的事。');
}

String hhmm(DateTime t) => '${t.hour.toString().padLeft(2, '0')}:${t.minute.toString().padLeft(2, '0')}';
String hhmmss(DateTime t) => '${hhmm(t)}:${t.second.toString().padLeft(2, '0')}';

/// One node row: (look, sentence, meta).
(Look, String, String) nodeRowWords(NodeInfo n, {required bool firstRounds}) {
  // #329 PR 6 P1-3: a node without a nickname is already named 「節點 XXXX」: its meta does not repeat the last four
  final tail = n.name == '節點 ${last4(n.id)}' ? '' : '後四碼 ${last4(n.id)}';
  String withTail(String s) => tail.isEmpty ? s : '$s　$tail';
  final when = n.readWall;
  // §4.6: without a read in this run, an earlier run's read (UiState), unk style only; a future time is 「之前讀過」
  String? before;
  final p = n.prev;
  if (when == null && p != null && p.readAt != null) {
    final at = DateTime.fromMillisecondsSinceEpoch(p.readAt! * 1000);
    final was = switch (p.look) { 'ok' => '，當時正常', 'warn' => '，當時要注意', 'bad' => '，當時有問題', _ => '' };
    before = at.isAfter(DateTime.now()) ? '之前讀過' : '上次讀取 ${hhmm(at)}$was';
  }
  // 「讀取於」 only for a fresh read; an older one is 「上次讀取」 (review r3 F-m6)
  final meta = when != null
      ? withTail('${n.fresh ? '讀取於' : '上次讀取'} ${hhmm(when)}') : (before != null ? withTail(before) : tail);
  // #255 §10b / §8: a reboot the node told the app about is not "we cannot find it", and not 「上次讀取…」 either
  // (a settings change reboots a node the phone has read). Only for that window; after it, say that it is not back.
  if (n.rebooting) return (Look.busy, '重開中，約 ${n.downLeft} 秒後回來', meta);
  if (n.notBack) return (Look.warn, overdueRow, meta);
  final why = n.shownWhy;
  if (why != null) {
    return switch (why) {
      Why.bluetoothOff => (Look.bad, '藍牙沒有打開', meta),
      Why.noPermission => (Look.bad, 'app 還沒有藍牙權限', meta),
      Why.keys => (Look.bad, '手機的金鑰現在不能用', meta),
      Why.identity => (Look.bad, '身分和這支手機記錄的不同', meta),
      Why.refused => (Look.warn, '這台節點不接受這支手機的登入', meta),
      Why.notFound => (Look.warn, '手機連不到這台節點', meta),
    };
  }
  final v = n.view;
  if (n.fresh && v != null) {
    if (v.op == 'stuck') return (Look.bad, needsPowerCycle, meta); // S5′
    if (n.notInNetwork) return (Look.warn, '還沒加入隊伍網路', meta);
    final look = switch (n.color) { 'green' => Look.ok, 'yellow' => Look.warn, 'red' => Look.bad, _ => Look.unk };
    return (look, n.sentence, meta);
  }
  if (n.state.kind == Kind.read && when != null) return (Look.unk, '上次讀取 ${hhmm(when)}${wasTail(n)}', tail);
  if (n.state.responded) return (Look.unk, '有回應，還沒拿到狀態', meta);
  if (n.state.last == Concl.notYet && !firstRounds) return (Look.unk, '附近有還沒認出來的裝置，還在找', meta);
  if (before != null && !firstRounds) return (Look.unk, before, tail);
  return (Look.busy, '正在找節點…', meta);
}

/// #255 (255-app-switch-design-v3.md §19, known shortcoming 1; owner 2026-12-13): the row of a node with no link while
/// its network's key is changing (`UiState.settling`) — expected until every node has changed, whether this one has
/// changed already or not yet.
const settleLine = '正在換新密碼 — 全部節點都換好之後才會連上';

/// #255 radio owner design v3 §8 (S5′) / §10b: the node cannot recover by itself.
const needsPowerCycle = '請將節點斷電重開';

/// The row of a node that was expected back (a reboot, or a change it was applying) and was not read again, and the
/// line under it. The phone cannot tell a node that is stuck from one that is out of reach, so it says what it knows.
const overdueRow = '重開後還沒回來';
const overdueNext = '節點就在旁邊仍然如此：$needsPowerCycle。';

/// Under [whyNext] of [Why.notFound] when [NodeState.strangers]: a device nearby answered and does not know this
/// phone's record. It may be this node after a reset or a new card, or somebody else's.
///
/// #255 (owner, 2026-11-29 on real nodes, corrected 2026-12-06): a new card does NOT keep the claim code for every
/// node. A node with a secure element carries its identity in the chip, so the code on the case still works (#484);
/// a file node reflashed to a new card is a NEW identity and the case's old QR is void. The old wording 「用它的認領碼」
/// sent the owner of a file node to a code that cannot work.
const strangersNext = '附近有節點有回應，但不認得這支手機。如果這台節點被重設過或換過記憶卡，請回首頁按「新增節點」重新認領：有安全晶片的節點認領碼不變，沒有晶片的換卡後是新身分，要用新卡的認領碼（機身上舊的 QR 已作廢）。';

/// The next step for each reason a node is not read (node page; PR 2 review A-M3): an identity mismatch is a
/// security warning, never "it will retry".
String whyNext(Why w) => switch (w) {
      Why.notFound => '節點可能沒開機、還在開機，或離手機太遠。app 會持續自動重試，連上後這裡會自己更新。',
      // #255 (owner, 2026-11-29 on real nodes): 「可能是被重燒過」 named the cause and never said what it means or what
      // to do. A file node on a new card is a new identity (its old record and the case's old QR are both void); a
      // chip node keeps its identity through a reflash, so for that one a mismatch really is somebody else.
      Why.identity =>
        '這台的身分證明和手機記錄的不同。如果你剛換過它的記憶卡：沒有安全晶片的節點會換成新身分，舊紀錄和機身上舊的 QR 都作廢，請把它從這支手機移除，再用新卡的認領碼重新認領（有晶片的節點換卡不會換身分）。沒換過卡的話，可能是別的裝置冒充，不要在它上面做任何設定。',
      Why.refused => '這台節點不接受這支手機的登入（可能已被重設或交給別人）。請找維修人員。',
      // #329 PR 7 T6: the node page shows the button these two name, right below
      Why.bluetoothOff => '請按下面的「開啟藍牙設定」打開手機的藍牙。打開後 app 會自動重新讀取。',
      Why.noPermission => '請按下面的「允許藍牙權限」。',
      Why.keys => '這支手機的金鑰現在不能用。請重新開啟 app；一直如此請找維修人員。',
    };

/// What an older read of [n] said (a read of this run that is no longer fresh): one of the four tails, '' for any other.
String wasTail(NodeInfo n) {
  if (n.state.kind != Kind.read) return '';
  return n.notInNetwork
      ? '，當時還沒加入隊伍網路' // the same words as the fresh row, not 「有問題」 (review r2 D-m6)
      : switch (n.state.view) { 'green' => '，當時正常', 'yellow' => '，當時要注意', 'red' => '，當時有問題', _ => '' };
}

/// A node's last read for the status area: this run's (`readWall`, with [wasTail]) or, without one, an earlier run's
/// (UiState `prev`, with its own kind's tail; §4.6); `prev` = from an earlier run (only those can be 「之前讀過」).
(DateTime, String, bool)? _lastRead(NodeInfo n) {
  final w = n.readWall;
  if (w != null) return (w, wasTail(n), false);
  final p = n.prev;
  if (p == null || p.readAt == null) return null;
  final was = switch (p.look) { 'ok' => '，當時正常', 'warn' => '，當時要注意', 'bad' => '，當時有問題', _ => '' };
  return (DateTime.fromMillisecondsSinceEpoch(p.readAt! * 1000), was, true);
}

/// #329 PR 6 D9: the status area's time. A row about one node ([about]): fresh -> 「讀取於 HH:MM:SS」, older ->
/// 「上次讀取 HH:MM」 + what it said then (the four tails; none for an identity mismatch or a refused login: that row is
/// not about what the node said). Any other row: the newest fresh read -> 「讀取於」, none fresh -> the newest read ->
/// 「上次讀取 HH:MM」 (no tail: it is not about one node). An earlier run's time after [now] -> 「之前讀過」 (as the node
/// row, home_logic.dart nodeRowWords; plan §11: only for those). Never read -> null (nothing shown).
String? heroTime(List<NodeInfo> ns, {String? about, required DateTime now}) {
  String older((DateTime, String, bool) l, {required bool tail}) =>
      l.$3 && l.$1.isAfter(now) ? '之前讀過' : '上次讀取 ${hhmm(l.$1)}${tail ? l.$2 : ''}';
  if (about != null) {
    final n = ns.where((x) => x.id == about).firstOrNull;
    if (n == null) return null;
    final w = n.readWall;
    if (n.fresh && w != null) return '讀取於 ${hhmmss(w)}';
    final l = _lastRead(n);
    if (l == null) return null;
    return older(l, tail: n.shownWhy != Why.identity && n.shownWhy != Why.refused);
  }
  DateTime? f;
  for (final n in ns) {
    final w = n.readWall;
    if (n.fresh && w != null && (f == null || w.isAfter(f))) f = w;
  }
  if (f != null) return '讀取於 ${hhmmss(f)}';
  (DateTime, String, bool)? o;
  for (final n in ns) {
    final l = _lastRead(n);
    if (l != null && (o == null || l.$1.isAfter(o.$1))) o = l;
  }
  return o == null ? null : older(o, tail: false);
}

/// #255 ⑦ (#463 design v3 §5.5, the way out of an address clash is 「換一個位址」): the other nodes of THIS phone that,
/// in a fresh read, report the same address (status key 17) as [n], by name. Only this phone's own reads count: it
/// cannot see another phone's nodes; an old read may be from before a re-pick. Nothing is probed (#463's limit).
List<String> addrClash(NodeInfo n, Iterable<NodeInfo> all) {
  final a = n.view?.addr ?? '', net = n.view?.netId ?? '';
  // an address clashes only inside one network: this phone may own nodes of two meshes (security review 2026-12-14 M1)
  if (!n.fresh || a.isEmpty || net.isEmpty) return const [];
  return [for (final o in all) if (o.id != n.id && o.fresh && o.view?.addr == a && o.view?.netId == net) o.name];
}

/// The line for [addrClash]'s names.
String addrClashLine(List<String> others) => '這台的位址和${others.map((n) => '『$n』').join('、')}重複 — 到「更多」按「換一個位址」'; // both in Btn (T-C4b)

