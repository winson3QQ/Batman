// #329 PR 4 §2.4 / §2.5 (design §5.5, boards 5.6 / 5.8): the phone Wi-Fi of a node and its HaLow country. Each read
// and each send is one OpSession.once (the lease only while it runs). Success only when Rust gives the settings
// (§2.1); anything else is the node's reason, 「結果不明」 or 「沒有送出」 as the reply says. The passphrase is taken
// out of its field only after the login, right before the request, and never logged (§5).
import 'dart:async';

import 'package:flutter/material.dart';

import '../say.dart' show SayLine, logText, stripMarkers;
import '../secure_screen.dart';
import '../src/flows/net_run.dart' show loginLine;
import '../src/flows/op_session.dart';
import '../src/flows/owner_console.dart';
import '../src/nodelink/app_link.dart';
import '../src/nodelink/lease.dart';
import '../src/nodelink/node_link.dart' show NodeLink;
import '../src/rust/api/owner.dart' show SettingsView, silenceWords;
import 'home_logic.dart' show last4, needsPowerCycle;
import 'home_page.dart' show nodeInfo;
import 'net_pages.dart' show keepScreen;
import 'theme.dart';
import 'ui_state.dart';
import 'widgets.dart';

/// The app's OpSession parts (§2.0).
OpDeps opDeps(AppLink a) => OpDeps(
      acquire: opAcquire(a.link),
      busyName: () => opBusyName(a.reg, a.link),
      login: (lease, id) => a.link.loginFor(lease, id),
      console: (lease, h) => OwnerConsole(h, lease, a.writer, a.console,
          after: a.link.after,
          nowMs: a.link.now,
          askCountry: (_) async => false, // no settings request asks (a join's question)
          askRemoved: (_) async => false,
          keyError: (e) => keyErrorToRadio(e, a.link),
          log: (l) => debugPrint('BMAPP ${logText(l)}')),
      keepScreen: keepScreen,
      memo: a.memo,
    );

/// 329-takeover.md §1.2: a settings row's right side: the page's own value ([own]), else the last value read in this
/// app run ([last], from [SettingsMemo]) as a label: 「（確認中…）」 while the page reads, 「上次讀到」 after its read
/// failed. An empty [last] is no label.
String memoLabel({required bool reading, required String? own, required String? last}) {
  final l = last != null && last.isNotEmpty ? last : null;
  if (reading) return l != null ? '$l（確認中…）' : '讀取中…';
  return own ?? (l != null ? '上次讀到：$l' : '讀不到');
}

/// The app's session lease (329-takeover.md §1.1 (b)): the caller's node and gone go on to NodeLink's wait.
Future<Lease?> Function(String name, {String? forNode, bool Function()? gone}) opAcquire(NodeLink link) =>
    (name, {forNode, gone}) => link.acquire(name, LeaseKind.session, forNode: forNode, gone: gone);

/// The operation a refused call names: the lease's holder, else (329-takeover.md §1.1 (b)) the call waiting for the
/// attempt in flight.
String opBusyName(LeaseRegistry reg, NodeLink link) => reg.current?.name ?? link.waitingName ?? '';

/// The line for an operation that did not end with the node's answer, or the answer's own words (no marks).
String opLine(OpReply r) => switch (r.end) {
      OpEnd.busy => '另一個操作還在進行：${r.busyName}',
      OpEnd.login => '${loginLine(r.login!, found: r.found)}沒有送出任何東西。',
      OpEnd.gone => '',
      OpEnd.leaseLost => r.reply == null ? '這個操作被中斷了，沒有送出。請再試一次。' : stripMarkers(r.reply!.text),
      OpEnd.done => stripMarkers(r.reply!.text), // technical parts kept: shown through SayLine
      OpEnd.failed => '操作出錯，結果不明。請重新讀取後再決定要不要再做一次。',
    };

/// A read that failed: [what] and the reason. The reason in brackets (no two colons), except the 「附近有像是這台節點
/// 的裝置」 line, which has brackets of its own (#329 honest-errors C2).
String readFailLine(String what, OpReply r) => r.end == OpEnd.login && r.found ? '$what。${opLine(r)}' : '$what（${opLine(r)}）';

/// The settings when the operation succeeded (Rust gave them), else null.
/// #255: a node that applies a settings change at a reboot answers with the reboot, not with the settings
/// (SettingsView.rebootS >= 0).
const rebootLine = '節點會自己重新開機來套用';

/// The line after a phone Wi-Fi change that the node accepted. [sent] is the name this page sent: the answer of a
/// node that reboots to apply carries no settings, and one whose settings could not be read back carries no name —
/// the line never shows an empty 「」 (bench, 2026-12-05).
String apSetLine(SettingsView v, String sent) {
  if (v.rebootS >= 0) return '已送出。$rebootLine；開機後手機請用新的名稱「$sent」和密碼連線。';
  if (!v.read) return '已更新；目前的名稱要重新讀取才看得到。';
  return '已更新。手機請用新的名稱「${v.apSsid.isEmpty ? sent : v.apSsid}」和密碼連線。';
}

// ---- #255 radio owner design v3 §10b: a change the node applies in place -------------------------------------------

/// How often the page asks the node where the apply stands (provd answers one status a second per connection).
Duration applyPollEvery = const Duration(seconds: 2);

/// The node did not finish and cannot recover by itself (S5′, or nothing within the limit it gave).
const stuckLine = '$needsPowerCycle。';

/// The fallback reboot's window when the answer did not carry one (Rust flow::RESET_DOWN_DEFAULT_S).
const downDefaultS = 150;

/// §10b 「倒數只在重開時出現」: the one line of a node that reboots for a change this app sent, 「重開中，約 N 秒後
/// 回來」 (the home page's words), for as long as [UiState.downLeft] says; nothing otherwise.
class AwayLine extends StatefulWidget {
  const AwayLine({super.key, required this.ui, required this.id});
  final UiState ui;
  final String id;

  @override
  State<AwayLine> createState() => _AwayLineState();
}

class _AwayLineState extends State<AwayLine> {
  late final Timer _tick = Timer.periodic(const Duration(seconds: 1), (_) => mounted ? setState(() {}) : null);

  @override
  void initState() {
    super.initState();
    _tick; // started with the line
  }

  @override
  void dispose() {
    _tick.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final left = widget.ui.downLeft(widget.id);
    if (left <= 0) return const SizedBox.shrink();
    return Text('重開中，約 $left 秒後回來',
        key: const Key('away-line'), style: TextStyle(fontSize: Fs.body, height: 1.6, color: BatTheme.of(context).ink));
  }
}

/// Rust `error_text`: settings/set refused with E_BUSY
const setBusyMark = '[SET_BUSY]';

/// How long a page waits for another change's apply to end (Rust flow::APPLY_MAX_S: the longest a node applies)
const busyWaitS = 900;
const _stuckMark = '[APPLY_STUCK]';

/// After a set the node answered with `applyS` >= 0: asks where the apply stands until the node says it ended, then
/// reads the settings — the reply is that read (what the page shows is what the node answers AFTER the apply, never
/// what was sent). A reply that is not an answer (the link went) is returned as it is: the caller starts over on a
/// new session with what is left of [left]. [left] runs out, or the node says `stuck`: the [stuckLine] reply.
Future<ConsoleReply> readBackApplied(OwnerConsole c, bool Function() gone, Stopwatch since, int applyS) async {
  while (true) {
    if (since.elapsed.inSeconds >= applyS) return const ConsoleReply(ReplyKind.answer, _stuckMark);
    await Future<void>.delayed(applyPollEvery);
    if (gone()) return const ConsoleReply(ReplyKind.notSent, '');
    final r = await c.applyState();
    if (r.kind != ReplyKind.answer) return r;
    switch (r.value) {
      case 'ok' || 'isolated' || 'failed':
        return c.settings();
      case 'stuck':
        return const ConsoleReply(ReplyKind.answer, _stuckMark);
    }
  }
}

/// One set on a page: [set] is sent in a session named [name]; a node that applies it in place ([SettingsView.applyS]
/// >= 0) makes [applying] run once and the same session waits for the node's report ([readBackApplied]), on new
/// sessions if the link goes, until the result is known or the node's limit runs out. The reply's `inPlace` says
/// which way it went: in place, a reply that is not a read settings answer means [stuckLine].
///
/// [ui] is told what the app now waits for from the node (#255 §10b / §8), so that every page agrees: a reboot the
/// answer announced (key 5) -> the countdown; an apply in place -> closed, no countdown; the link going during that
/// apply -> the node is on its fallback reboot: the countdown ([away] runs once); a result -> over; none within the
/// limit, or the node says it is stuck -> [UiState.markStuck].
Future<({OpReply r, bool inPlace})> setAndReadBack(OpDeps d, String id, String name,
    Future<ConsoleReply> Function(OwnerConsole c) set,
    {required bool Function() gone, required void Function() applying, UiState? ui, void Function()? away}) async {
  var applyS = -1;
  var downS = downDefaultS;
  final since = Stopwatch();
  var r = await OpSession.once(d, id, name, (c, g) {
    return set(c).then((a) async {
      final v = a.kind == ReplyKind.answer ? a.settings : null;
      if (v != null && v.applyS >= 0) {
        applyS = v.applyS.toInt();
        if (v.downS >= 0) downS = v.downS.toInt();
      } else if (a.kind == ReplyKind.answer && a.text.startsWith(setBusyMark)) {
        // E_BUSY: is the node applying another change? Then wait for it like for our own, with no sentence, and show
        // what the node has afterwards (this set was not taken and is not sent again). Busy for another reason
        // (an update): the node's line, as before.
        final st = await c.applyState();
        if (st.kind != ReplyKind.answer || st.value != 'pending') return a;
        applyS = busyWaitS;
      } else {
        return a;
      }
      since.start();
      ui?.markApply(id, applyS);
      if (!gone()) applying();
      return readBackApplied(c, gone, since, applyS);
    });
  }, gone: gone);
  if (applyS < 0) {
    final v = okSettings(r);
    if (v != null && v.rebootS >= 0) ui?.markDown(id, v.downS > 0 ? v.downS.toInt() : downDefaultS, inS: v.rebootS.toInt());
    return (r: r, inPlace: false);
  }
  var told = false;
  while (!gone() && okSettings(r)?.read != true && !isStuck(r) && since.elapsed.inSeconds < applyS) {
    // the link went while the node applied (the node is not reached, or the session ended without an answer): it is
    // on its fallback reboot (design §8, S3 row of the App). Not for a session this phone could not start for its
    // own reasons (another operation holds the lease).
    final linkWent = r.end == OpEnd.login || (r.end == OpEnd.done && r.reply!.kind != ReplyKind.answer);
    if (!told && linkWent) {
      told = true;
      final left = applyS - since.elapsed.inSeconds;
      ui?.markFallback(id, left < downS ? left : downS);
      away?.call();
    }
    await Future<void>.delayed(applyPollEvery);
    if (gone()) break;
    r = await OpSession.once(d, id, name, (c, g) => readBackApplied(c, gone, since, applyS), gone: gone);
  }
  if (!gone()) okSettings(r)?.read == true ? ui?.clearDown(id) : ui?.markStuck(id);
  return (r: r, inPlace: true);
}

bool isStuck(OpReply r) => r.end == OpEnd.done && r.reply!.kind == ReplyKind.answer && r.reply!.text == _stuckMark;

SettingsView? okSettings(OpReply r) => r.end == OpEnd.done && r.reply!.kind == ReplyKind.answer ? r.reply!.settings : null;

// ---- the node's rules for the phone AP (plan P7 / D1: settingsset.go:60-78, 254-p3-impl §3.3) ----------------------

const _apChars = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._~+=,:@%^*-';
const apPlaceholder = 'CHANGE-ME-NOW';

bool _apCharsOnly(String s, {required bool blank}) => s.runes.every((c) => (blank && c == 0x20) || _apChars.contains(String.fromCharCode(c)));

/// Why the name is not accepted by the node, or null.
String? apSsidProblem(String s) {
  if (s.isEmpty || s.length > 32) return '名稱要 1–32 個字元';
  if (!_apCharsOnly(s, blank: true)) return '名稱只能用英文字母、數字、空白與 . _ ~ + = , : @ % ^ * -';
  if (s.startsWith(' ') || s.endsWith(' ')) return '名稱的開頭和結尾不能是空白';
  return null;
}

/// Why the passphrase is not accepted by the node, or null (never the passphrase itself).
String? apPassProblem(String s) {
  if (s.length < 12 || s.length > 63) return '密碼要 12–63 個字元';
  if (!_apCharsOnly(s, blank: false)) return '密碼只能用英文字母、數字與 . _ ~ + = , : @ % ^ * -（不能有空白）';
  if (s == apPlaceholder) return '這是預設的密碼，請換一個';
  return null;
}

/// Board 5.6.
class WifiPage extends StatefulWidget {
  const WifiPage({super.key, required this.app, required this.ui, required this.id, this.deps});
  final AppLink app;
  final UiState ui;
  final String id;
  final OpDeps? deps; // tests

  @override
  State<WifiPage> createState() => _WifiPageState();
}

class _WifiPageState extends State<WifiPage> {
  late final OpDeps _d = widget.deps ?? opDeps(widget.app);
  final _ssid = TextEditingController();
  final _pass = TextEditingController();
  SettingsView? _now;
  bool _reading = false, _sending = false, _show = false;
  bool _applying = false; // #255 §10b: the node is applying the change in place (the row spins, the old name stays)
  String _line = '';
  bool _again = false; // 「重新讀取」 is offered
  bool _ssidEdited = false; // #329 PR 7 (p1p2-check phone_wifi): the name's rule is said once the user has typed in it

  @override
  void initState() {
    super.initState();
    _ssid.addListener(_changed);
    _pass.addListener(_changed);
    _read();
  }

  void _changed() {
    if (mounted) setState(() {});
  }

  @override
  void dispose() {
    _ssid.dispose();
    _pass.dispose();
    super.dispose();
  }

  Future<void> _read() async {
    setState(() {
      _reading = true;
      _line = '';
      _again = false;
    });
    final r = await OpSession.once(_d, widget.id, '手機 Wi-Fi', (c, gone) => c.settings(), gone: () => !mounted);
    if (!mounted) return;
    final v = okSettings(r);
    setState(() {
      _reading = false;
      if (v != null && v.read) {
        _now = v;
        _d.memo.put(widget.id, v);
        if (_ssid.text.isEmpty) _ssid.text = v.apSsid;
      } else {
        _line = v != null ? '讀不到目前的名稱。' : readFailLine('讀不到目前的名稱', r); // #329 PR 7: no two colons (as the country page)
        _again = true;
      }
    });
  }

  Future<void> _send() async {
    final ssid = _ssid.text;
    setState(() {
      _sending = true;
      _line = '';
      _again = false;
    });
    final (:r, :inPlace) = await setAndReadBack(_d, widget.id, '手機 Wi-Fi', (c) {
      // §2.4 (review D m6): out of the field only now, after the login, right before the request; checked once more
      // (code review B m7: what is sent is what was checked)
      final pass = _pass.text;
      _pass.clear();
      if (apPassProblem(pass) != null || apSsidProblem(ssid) != null) {
        return Future.value(const ConsoleReply(ReplyKind.notSent, '[REQ_FAIL] 名稱或密碼不符合節點的規定，沒有送出'));
      }
      _d.memo.drop(widget.id); // 329-takeover.md §1.2: a set whose answer is lost leaves no entry
      return c.setAp(ssid, pass);
    },
        gone: () => !mounted,
        ui: widget.ui,
        away: () => mounted ? setState(() {}) : null,
        // §10b: in place. The row spins and keeps the old name until the node's own report.
        applying: () => setState(() {
              _sending = false;
              _applying = true;
            }));
    if (!mounted) return;
    if (inPlace) {
      final v = okSettings(r);
      setState(() {
        _applying = false;
        if (v != null && v.read) {
          _now = v;
          _d.memo.put(widget.id, v);
        } else {
          _line = stuckLine;
        }
      });
      return;
    }
    final v = okSettings(r);
    setState(() {
      _sending = false;
      if (v != null) {
        if (v.read) {
          _now = v;
          _d.memo.put(widget.id, v);
        }
        _line = apSetLine(v, ssid);
        _again = !v.read && v.rebootS < 0;
      } else {
        _line = opLine(r);
        _again = r.end == OpEnd.failed || (r.end == OpEnd.done && r.reply!.kind == ReplyKind.unclear);
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final t = BatTheme.of(context);
    final ssidBad = apSsidProblem(_ssid.text);
    final passBad = _pass.text.isEmpty ? null : apPassProblem(_pass.text);
    final can = !_reading && !_sending && !_applying && ssidBad == null && _pass.text.isNotEmpty && passBad == null;
    final cur = _now;
    return PopScope(
      canPop: !_sending,
      child: SecureScreen(
        child: BatPage(
          title: '手機 Wi-Fi',
          body: [
            BatCard(children: [
              BatRow(
                  icon: Icons.wifi,
                  title: '目前的名稱',
                  busy: _applying,
                  right: memoLabel(reading: _reading, own: cur?.apSsid, last: _d.memo[widget.id]?.apSsid)),
            ]),
            TextField(
              key: const Key('wifi-ssid'),
              controller: _ssid,
              onChanged: (_) => _ssidEdited ? null : setState(() => _ssidEdited = true), // the user's own edits only
              enabled: !_sending, // code review B m7: the values sent are the ones on screen
              autocorrect: false,
              enableSuggestions: false,
              decoration: InputDecoration(border: const OutlineInputBorder(), labelText: '名稱', errorText: _ssidEdited ? ssidBad : null),
            ),
            TextField(
              key: const Key('wifi-pass'),
              controller: _pass,
              enabled: !_sending,
              obscureText: !_show,
              autocorrect: false,
              enableSuggestions: false,
              enableIMEPersonalizedLearning: false,
              enableInteractiveSelection: false,
              autofillHints: null, // null disables Android autofill (the default, an empty list, does not)
              keyboardType: _show ? TextInputType.visiblePassword : TextInputType.text,
              decoration: InputDecoration(
                border: const OutlineInputBorder(),
                labelText: '密碼',
                errorText: passBad,
                suffixIcon: IconButton(
                  key: const Key('wifi-show'),
                  tooltip: _show ? '隱藏密碼' : '顯示密碼',
                  icon: Icon(_show ? Icons.visibility_off : Icons.visibility),
                  onPressed: () => setState(() => _show = !_show),
                ),
              ),
            ),
            Text('改完之後，正連著這台 Wi-Fi 的手機（例如跑 TAK 的）會斷線，要用新的名稱和密碼重新連。',
                style: TextStyle(fontSize: Fs.note, height: 1.55, color: t.ink)),
            // #255 silence design v3 §4b: the node takes the new name, but its Wi-Fi is off until the silence ends
            if (nodeInfo(widget.app, widget.id, widget.ui).view?.silent == true)
              Text(silenceWords().wifiNote, key: const Key('wifi-silent'), style: TextStyle(fontSize: Fs.meta, height: 1.5, color: t.sub)),
            if (_line.isNotEmpty) SayLine(_line, key: const Key('wifi-line'), style: TextStyle(fontSize: Fs.body, height: 1.6, color: t.ink)),
            AwayLine(ui: widget.ui, id: widget.id),
          ],
          foot: [
            BatButton(_sending ? '正在送出…' : '送出', onPressed: can ? _send : null),
            if (_again) BatButton('重新讀取', kind: BtnKind.text, onPressed: _reading || _sending ? null : _read),
          ],
        ),
      ),
    );
  }
}

/// Board 5.8: the menu of design §5.5. #329 PR 6 D11: only the countries of [allowedCountries] (US: Taiwan uses that
/// band); a node set to another one shows it and can be changed to US.
final countries = {for (final c in allowedCountries) c: _countryLabels[c] ?? c};
const _countryLabels = {'US': '美國 US（台灣使用這個頻段）'};

bool _hidden(int r) =>
    r < 0x20 ||
    (r >= 0x7f && r < 0xa0) ||
    (r >= 0x200b && r <= 0x200f) ||
    (r >= 0x2028 && r <= 0x202e) ||
    (r >= 0x2060 && r <= 0x206f) ||
    r == 0xfeff;

/// #329 PR 6 D11 (plan §11 MINOR): a node's country string for the screen — control and format characters dropped,
/// at most 8 characters (a node string; the value is never sent back).
String countryShown(String cc) => String.fromCharCodes(cc.runes.where((r) => !_hidden(r)).take(8));

String _countryName(String cc) => countries[cc] ?? '${countryShown(cc)}（不在可選清單）';

class CountryPage extends StatefulWidget {
  const CountryPage({super.key, required this.app, required this.ui, required this.id, this.deps});
  final AppLink app;
  final UiState ui;
  final String id;
  final OpDeps? deps;

  @override
  State<CountryPage> createState() => _CountryPageState();
}

class _CountryPageState extends State<CountryPage> {
  late final OpDeps _d = widget.deps ?? opDeps(widget.app);
  String? _cc; // read in this page's settings read
  bool _reading = false, _sending = false, _again = false;
  bool _applying = false; // #255 §10b: the node is applying the change in place
  String _line = '';
  StreamSubscription<void>? _sub;

  @override
  void initState() {
    super.initState();
    // code review A m2: the menu follows NodeLink's reads while the page is open (after a leave, its refresh)
    _sub = widget.app.link.changed.listen((_) => mounted ? setState(() {}) : null);
    _read();
  }

  @override
  void dispose() {
    _sub?.cancel();
    super.dispose();
  }

  Future<void> _read() async {
    setState(() {
      _reading = true;
      _line = '';
      _again = false;
    });
    final r = await OpSession.once(_d, widget.id, '國家', (c, gone) => c.settings(), gone: () => !mounted);
    if (!mounted) return;
    final v = okSettings(r);
    setState(() {
      _reading = false;
      _cc = v != null && v.read && v.country.isNotEmpty ? v.country : null;
      if (_cc != null) _d.memo.put(widget.id, v!);
      if (_cc == null) _line = v != null ? '讀不到目前的國家。' : readFailLine('讀不到目前的國家', r); // #329 PR 6: no two colons
    });
  }

  /// §2.5 (review A m4 / B m7): only after this page read the settings, and only while NodeLink's fresh read says
  /// the node is not in a network; the line saying why otherwise.
  String? _blocked() {
    if (_cc == null) return '先讀到目前的國家。';
    final n = nodeInfo(widget.app, widget.id, widget.ui);
    final v = n.view;
    if (!n.fresh || v == null) return '先讓手機讀到這台的狀態（回節點頁按「重新整理」）。';
    if (v.nodeState.toInt() != 1 || v.netId.isNotEmpty) return '要先離開網路才能改國家。';
    return null;
  }

  Future<void> _pick(String cc) async {
    final from = _cc;
    if (from == null || cc == from) return;
    final t = BatTheme.of(context);
    final yes = await showDialog<bool>(
        context: context,
        builder: (c) => AlertDialog(
              backgroundColor: t.surf,
              title: Text('把這台的國家從 ${_countryName(from)} 改成 ${countries[cc]}？',
                  style: TextStyle(fontSize: Fs.title, fontWeight: FontWeight.w700, color: t.ink)),
              content: Text('之後加入網路時，國家會改成那個網路的國家。', style: TextStyle(fontSize: Fs.body, height: 1.6, color: t.ink)),
              actions: [
                Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                  BatButton('改', onPressed: () => Navigator.pop(c, true)),
                  const SizedBox(height: 6),
                  BatButton(Btn.cancel, kind: BtnKind.text, onPressed: () => Navigator.pop(c, false)),
                ]),
              ],
            ));
    if (yes != true || !mounted) return;
    setState(() {
      _sending = true;
      _line = '';
    });
    final (:r, :inPlace) = await setAndReadBack(_d, widget.id, '國家', (c) {
      _d.memo.drop(widget.id); // 329-takeover.md §1.2: a set whose answer is lost leaves no entry
      return c.setCountry(cc);
    },
        gone: () => !mounted,
        ui: widget.ui,
        away: () => mounted ? setState(() {}) : null,
        applying: () => setState(() {
              _sending = false;
              _applying = true;
            }));
    if (!mounted) return;
    if (inPlace) {
      // #255 §10b: what the row shows is what the node answers after the apply
      final v = okSettings(r);
      setState(() {
        _applying = false;
        if (v != null && v.read && v.country.isNotEmpty) {
          _cc = v.country;
          _d.memo.put(widget.id, v);
        } else {
          _line = stuckLine;
        }
      });
      return;
    }
    final v = okSettings(r);
    setState(() {
      _sending = false;
      if (v != null) {
        if (v.read && v.country.isNotEmpty) {
          _cc = v.country;
          _d.memo.put(widget.id, v);
        }
        _line = v.rebootS >= 0 ? '已送出。$rebootLine，新的國家在重新開機後生效。' : '已更新。';
      } else {
        _line = opLine(r);
        // code review A m2 / B m8: an outcome not known (as 5.6) -> 重新讀取
        _again = r.end == OpEnd.failed || (r.end == OpEnd.done && r.reply!.kind == ReplyKind.unclear);
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final t = BatTheme.of(context);
    final no = _reading || _sending || _applying ? '' : _blocked();
    final cur = _cc;
    // the memo's country is a label only, never a menu value (`_cc` is set only by this page's read)
    final last = _d.memo[widget.id]?.country;
    return PopScope(
      canPop: !_sending,
      child: BatPage(title: '國家', body: [
        Text('節點的 HaLow 無線電照這個國家的規定使用頻率。台灣使用美國 US 的頻段。', style: TextStyle(fontSize: Fs.note, height: 1.55, color: t.sub)),
        BatCard(children: [
          BatRow(
              key: const Key('country-now'),
              icon: Icons.public,
              title: '目前',
              busy: _applying,
              right: memoLabel(
                  reading: _reading,
                  own: cur == null ? null : _countryName(cur),
                  last: last == null || last.isEmpty ? null : _countryName(last))),
        ]),
        BatCard(children: [
          for (final e in countries.entries)
            BatRow(
              key: Key('country-${e.key}'),
              icon: e.key == cur ? Icons.radio_button_checked : Icons.radio_button_unchecked,
              title: e.value,
              enabled: no == null,
              onTap: () => _pick(e.key),
            ),
        ]),
        if (no != null && no.isNotEmpty) Text(no, key: const Key('country-why'), style: TextStyle(fontSize: Fs.body, height: 1.6, color: t.sub)),
        if (_line.isNotEmpty) SayLine(_line, key: const Key('country-line'), style: TextStyle(fontSize: Fs.body, height: 1.6, color: t.ink)),
        AwayLine(ui: widget.ui, id: widget.id),
      ], foot: [
        if ((cur == null || _again) && !_reading) BatButton('重新讀取', kind: BtnKind.secondary, onPressed: _sending ? null : _read),
        Text('後四碼 ${last4(widget.id)}', textAlign: TextAlign.center, style: TextStyle(fontSize: Fs.meta, color: t.sub)),
      ]),
    );
  }
}
