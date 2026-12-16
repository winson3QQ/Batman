// (review pr6 A-9) "nodes.dart" / "nodes.dart:<line>" below = the old console, deleted by #329 PR 6: see
// `git show c4905ed:app/lib/nodes.dart` (main before PR 6).
// #329 PR 4 §2.6 / §2.7 (design §5.5 board 5.7, board 10.3): 「更多」 of a node — nickname, country, leave the network,
// technical data, remove from this phone — and the leave page. The leave is 254-app-leave v4.1 as the old console does
// it (leaveFlow / sendLeave, unchanged); only who answers its four questions changes: one OpSession.once holds the
// lease for the leave and the one read after it, on the same Rust session (after_left), then gives it back (D6).
import 'dart:async';

import 'package:flutter/material.dart';

import '../member_ui.dart' show LeaveResult, StatusFields, leaveFlow, leaveNotAsked, memberEntryOf;
import '../say.dart' show SayLine, stripMarkers, upperLast4;
import '../src/flows/op_session.dart';
import '../src/flows/owner_console.dart';
import '../src/nodelink/app_link.dart';
import '../src/rust/api/member.dart' show mnetSummary;
import '../src/rust/api/owner.dart' show StatusView, leaveConfirmText, silenceWords;
import 'add_pages.dart' show NickPage;
import 'home_logic.dart';
import 'home_page.dart' show nodeInfo;
import 'join_pages.dart' show UpdateImportPage;
import 'repick_page.dart';
import 'reset_page.dart';
import 'send_key.dart';
import 'settings_pages.dart' show CountryPage, opDeps, opLine;
import 'theme.dart';
import 'ui_state.dart';
import 'widgets.dart';

/// Board 5.7. This page holds no lease; each row's page or action takes its own.
class MorePage extends StatefulWidget {
  const MorePage({super.key, required this.app, required this.ui, required this.id, this.deps, this.resetDeps});
  final AppLink app;
  final UiState ui;
  final String id;
  final OpDeps? deps; // tests: the leave page's
  final ResetPageDeps? resetDeps; // tests: the reset page's

  @override
  State<MorePage> createState() => _MorePageState();
}

class _MorePageState extends State<MorePage> {
  /// #255 silence: the node's last read says it keeps radio silence
  bool _silent(AppLink a) => nodeInfo(a, widget.id, widget.ui).view?.silent == true;

  bool _tech = false;
  StreamSubscription<void>? _sub;
  Timer? _wait;

  @override
  void initState() {
    super.initState();
    _sub = widget.app.link.changed.listen((_) => mounted ? setState(() {}) : null);
    // #255 §10b: the two closed rows open again when the node's reboot or apply is over
    _wait = UiState.waitTicker(() => widget.ui.busyLeft(widget.id) > 0, () => mounted ? setState(() {}) : null);
  }

  @override
  void dispose() {
    _sub?.cancel();
    _wait?.cancel();
    super.dispose();
  }

  Future<void> _push(Widget page) async {
    await Navigator.of(context).push(MaterialPageRoute(builder: (_) => page));
    if (mounted) setState(() {});
  }

  /// T17 (moved from the node page, PR 2): keep a copy first; no copy -> nothing is deleted. On success the app goes
  /// back to the home page (review C m9: the node page has nothing left to show). The question and the removal are
  /// shared with 「恢復出廠設定」 (reset_page.dart, #255 owner reset §3.6).
  Future<void> _remove(String name) async {
    // #255 (2026-12-06, on the bench): removing a node that is still claimed throws away the only key that can reset
    // it — the node is then owned by a key nobody has. The question offers 「先恢復出廠設定」; this takes the user
    // to that page instead of removing.
    final answer = await askRemoveNode2(context, name);
    if (!mounted) return;
    if (answer == RemoveAnswer.resetFirst) {
      _push(ResetPage(app: widget.app, ui: widget.ui, id: widget.id, deps: widget.resetDeps));
      return;
    }
    if (answer != RemoveAnswer.remove) return;
    final err = await removeNodeRecord(widget.app, widget.ui, widget.id);
    if (!mounted) return;
    if (err != null) {
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(err)));
      return;
    }
    Navigator.of(context).popUntil((r) => r.isFirst);
  }

  @override
  Widget build(BuildContext context) {
    final a = widget.app;
    if (!a.link.core.states.containsKey(widget.id)) {
      return const BatPage(title: Btn.more, body: [Text('這台節點已經不在這支手機上。')]);
    }
    final t = BatTheme.of(context);
    final n = nodeInfo(a, widget.id, widget.ui);
    final v = n.view;
    // §2.6 (review A m9 / B m7): 離開網路 only on a fresh read that says the node can leave
    final canLeave = n.fresh && v != null && v.canLeave;
    // #255 §10b: the node is rebooting or applying a change this app sent — resetting or removing it now would act on
    // a state that is about to change
    final away = n.busyLeft > 0;
    return BatPage(title: Btn.more, body: [
      BatCard(children: [
        BatRow(
            icon: Icons.edit_outlined,
            title: '改暱稱',
            sub: n.name,
            onTap: () => _push(NickPage(app: a, ui: widget.ui, id: widget.id, rename: true))),
        BatRow(
            icon: Icons.public,
            title: '國家',
            onTap: () => _push(CountryPage(app: a, ui: widget.ui, id: widget.id, deps: widget.deps))),
        // #463 (owner 2026-12-13: first card, under 國家): the way out of an address clash; closed like the reset
        // while the node applies a change or keeps silence
        BatRow(
            key: const Key('more-repick'),
            icon: Icons.swap_horiz,
            title: Btn.repick,
            sub: away ? awayLocked : (_silent(a) ? silenceWords().locked : (v != null && v.addr.isNotEmpty ? '現在 ${v.addr}' : null)),
            enabled: !_silent(a) && !away,
            onTap: () => _push(RepickPage(app: a, ui: widget.ui, id: widget.id, deps: widget.deps))),
        if (canLeave)
          BatRow(
              key: const Key('more-leave'),
              icon: Icons.logout,
              title: Btn.leaveNetwork,
              onTap: () => _push(LeavePage(app: a, ui: widget.ui, id: widget.id, deps: widget.deps))),
      ]),
      // §2.10: the team rows, dev builds only (T-S5)
      if (a.devTrust)
        BatCard(children: [
          SendKeyButton(app: a, id: widget.id, row: true),
          if (a.nets.now.anyMnet)
            BatRow(
                key: const Key('more-paste-key'),
                icon: Icons.content_paste,
                title: '貼上隊長給的新密碼',
                onTap: () => _push(UpdateImportPage(app: a, ui: widget.ui))),
        ]),
      BatCard(children: [
        BatRow(
            key: const Key('more-tech'),
            icon: Icons.build_outlined,
            title: '技術資訊（給維修人員看）',
            trail: _tech ? Icons.expand_less : Icons.expand_more, // #329 PR 7 (p1p2-check 5.5): a fold, not a page
            onTap: () => setState(() => _tech = !_tech)),
        if (_tech)
          Padding(
            padding: const EdgeInsets.all(14),
            child: SelectableText(
              [
                '後四碼 ${last4(widget.id)}',
                if (v != null) ...['版本 ${v.version}', if (v.netId.isNotEmpty) '網路 ${v.netId}', ...v.tech],
              ].join('\n'),
              style: TextStyle(fontFamily: 'monospace', fontSize: Fs.meta, height: 1.5, color: t.ink),
            ),
          ),
      ]),
      const BatLabel('會影響這支手機的動作'),
      BatCard(children: [
        // #255 owner reset §3.6: the node forgets this phone (not a wipe); the phone's record goes only after the
        // node proved it
        BatRow(
          key: const Key('more-reset'),
          icon: Icons.restart_alt,
          title: '恢復出廠設定',
          // #255 silence design v3 §3.4: the node refuses a reset while it is silent — closed here, with the reason
          sub: away ? awayLocked : (_silent(a) ? silenceWords().locked : '節點會忘記這支手機；不是清除資料'),
          danger: true,
          enabled: !_silent(a) && !away,
          onTap: () => _push(ResetPage(app: a, ui: widget.ui, id: widget.id, deps: widget.resetDeps)),
        ),
        BatRow(
          key: const Key('more-remove'),
          icon: Icons.delete_outline,
          title: '從這支手機移除這台節點',
          // #255 (2026-12-06): the old sub said "只能請維修人員重新燒錄", which is false for a node whose identity
          // is in a secure element — re-flashing its card changes nothing and the node stays claimed for ever.
          sub: away ? awayLocked : '請先「恢復出廠設定」再移除，否則沒有金鑰可以重置它',
          danger: true,
          enabled: !away,
          onTap: () => _remove(n.name),
        ),
      ]),
    ]);
  }
}

/// #255 §10b: why 恢復出廠設定 and 移除 are closed while the node reboots or applies a change
const awayLocked = '等節點套用完變更';

/// The parts of a status view the leave page shows (the verdict, the ⚠️ line, the unfinished-change line).
StatusFields leaveFieldsOf(StatusView v) => StatusFields(
    color: v.color,
    sentence: v.sentence,
    warning: lineOf(v), // 329-takeover.md §1.3: the warning, else the node's note (the ⚠️ line as before)
    fresh: v.fresh,
    unfinished: v.unfinished,
    unfinishedUnderVerdict: v.unfinishedUnderVerdict);

/// Board 10.3: the confirm (Rust's words, leave v4.1 §2), then the leave and its result.
class LeavePage extends StatefulWidget {
  const LeavePage({super.key, required this.app, required this.ui, required this.id, this.deps});
  final AppLink app;
  final UiState ui;
  final String id;
  final OpDeps? deps;

  @override
  State<LeavePage> createState() => _LeavePageState();
}

class _LeavePageState extends State<LeavePage> {
  // the old status page's ⚠️ line (member_ui.dart StatusPageView; code review B m4)
  static String _warn(StatusFields f) => f.warning.isEmpty ? '' : '⚠️ ${f.warning}';

  late final OpDeps _d = widget.deps ?? opDeps(widget.app);
  List<String>? _dialog; // [title, body]
  bool _running = false, _done = false;
  String _line = '';
  StatusFields? _after;
  bool _stale = false; // left, but the read after it read nothing (LeaveResult.stale)

  AppLink get a => widget.app;

  // the device id's own last four, as Rust's session.last4() gives them to the old console (no case change)
  String get _raw4 => widget.id.length > 4 ? widget.id.substring(widget.id.length - 4) : widget.id;

  @override
  void initState() {
    super.initState();
    _facts();
  }

  /// The dialog's facts (nodes.dart `_netNames`): the network in NodeLink's fresh read (info key 10), whether this
  /// phone has its net/ record APPLIED (NetIndex) and an mnet/ whose own-node entry is this node.
  Future<void> _facts() async {
    final v = nodeInfo(a, widget.id, widget.ui).view;
    final netId = v?.netId ?? '';
    final admin = netId.isNotEmpty && a.nets.now.nets.any((e) => e.id == netId && e.applied);
    var member = false;
    if (netId.isNotEmpty) {
      try {
        final p = await a.nets.src.open('mnet/$netId');
        if (p != null) member = memberEntryOf(mnetSummary(mnetPlain: p), _raw4);
      } catch (_) {
        member = false; // a record that does not open: the neutral sentence (the dialog only picks words)
      }
    }
    if (!mounted) return;
    setState(() =>
        _dialog = leaveConfirmText(last4: _raw4, netId: netId, adminApplied: admin, memberEntry: member));
  }

  Future<void> _leave() async {
    setState(() {
      _running = true;
      _line = '';
    });
    LeaveResult? res;
    final hasNet = a.nets.now.netFiles > 0, hasMnet = a.nets.now.anyMnet;
    final op = await OpSession.once(_d, widget.id, Btn.leaveNetwork, (c, gone) async {
      ConsoleReply? last;
      res = await leaveFlow(
        ask: ({required wait, required retry, required unclear}) async {
          // retry is false (sendLeave): the console never re-sends
          final r = last = await c.leave(wait: wait, unclear: unclear);
          return r.kind == ReplyKind.answer ? r.text : null;
        },
        askEnd: () => last?.text,
        left: () => last?.left ?? false,
        reread: () async {
          // the same console, never a new login: only that session cuts this one read (after_left)
          if (gone() || !c.alive) return null;
          final p = await c.statusPage(hasNet: hasNet, hasMnet: hasMnet);
          final v = p.value;
          // #329 UX plan §4.9: on a kept session this read may be rate-limited; Rust then returns the page from
          // before the leave, marked not fresh: that is no value (the page says the status was not read)
          return v is StatusView && v.fresh ? leaveFieldsOf(v) : null;
        },
      );
      return last ?? const ConsoleReply(ReplyKind.notSent, leaveNotAsked);
    }, gone: () => !mounted);
    a.link.refresh(); // §2.7 (review D m3): the next round reads this node, the lease being back
    if (!mounted) return;
    final r = res;
    setState(() {
      _running = false;
      _done = true;
      if (op.end == OpEnd.done && r != null) {
        _line = stripMarkers(r.line ?? leaveNotAsked);
        _after = r.fields;
        _stale = r.stale;
      } else {
        _line = opLine(op);
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final t = BatTheme.of(context);
    final d = _dialog;
    final f = _after;
    return PopScope(
      canPop: !_running,
      child: BatPage(title: Btn.leaveNetwork, body: [
        if (d != null && !_done) ...[
          Text(upperLast4(d[0]), style: TextStyle(fontSize: Fs.title, fontWeight: FontWeight.w700, color: t.ink)),
          Text(upperLast4(d[1]), style: TextStyle(fontSize: Fs.body, height: 1.6, color: t.ink)),
        ],
        if (_running) Text('正在離開網路…（最多約 6 分鐘，請不要關掉這個畫面）', style: TextStyle(fontSize: Fs.body, color: t.sub)),
        if (_line.isNotEmpty) SayLine(_line, key: const Key('leave-line'), style: TextStyle(fontSize: Fs.body, height: 1.6, color: t.ink)),
        if (f != null) ...[
          // leave v4.1 §2: the unfinished-change line right under the verdict when key 10 is absent, else after the ⚠️ line
          Text(f.sentence, key: const Key('leave-after'), style: TextStyle(fontSize: Fs.body, height: 1.6, color: t.ink)),
          for (final l in f.unfinishedUnderVerdict ? [f.unfinished, _warn(f)] : [_warn(f), f.unfinished])
            if (l.isNotEmpty) Text(l, style: TextStyle(fontSize: Fs.body, height: 1.6, color: t.sub)),
        ],
        // leave v4.1 §2 (code review A m10): the old console marks the page stale here
        if (_stale)
          Text('離開後沒有讀到節點的狀態，稍後回節點頁看。', key: const Key('leave-stale'),
              style: TextStyle(fontSize: Fs.body, height: 1.6, color: t.sub)),
      ], foot: [
        if (!_done) ...[
          BatButton(_running ? '正在離開…' : Btn.leaveNetwork,
              kind: BtnKind.danger, onPressed: _running || d == null ? null : _leave),
          BatButton(Btn.cancel, kind: BtnKind.text, onPressed: _running ? null : () => Navigator.of(context).pop()),
        ] else
          BatButton(Btn.done, onPressed: () => Navigator.of(context).pop()),
      ]),
    );
  }
}
