// #329 design §5.5 (boards 5.1-5.7): one node. Its status (read on entry, then every 60 s by NodeLink), its
// network group (PR 3), 手機 Wi-Fi and 更多 (PR 4 §2.3; technical data and 「從這支手機移除這台節點」 are in 更多).
import 'dart:async';

import 'package:flutter/material.dart';

import '../src/nodelink/app_link.dart';
import '../say.dart' show screenText, stripMarkers;
import '../src/nodelink/core.dart' as nl show Page;
import '../src/nodelink/core.dart' show Why;
import '../src/rust/api/owner.dart' show silenceWords, statusMembershipLine, StatusView;
import '../src/flows/silence_flow.dart';
import 'home_logic.dart';
import 'home_page.dart' show askBlePermission, nodeInfo, openSystemSettings;
import '../src/flows/net_index.dart' show NetEntry;
import 'more_pages.dart' show MorePage;
import 'reset_page.dart' show ResetPage;
import 'join_choice.dart' show NetMode;
import 'send_key.dart';
import 'team_hub.dart' show PickNetPage;
import 'team_pages.dart' show MembersPage;

import '../src/flows/rekey_send.dart' show rustLast4, sameLast4;
import 'net_pages.dart' show CheckNetPage, NetFormPage, goMake;
import 'settings_pages.dart' show WifiPage, downDefaultS, opDeps, opLine, rebootLine, stuckLine;
import '../src/flows/op_session.dart' show OpDeps, OpEnd;
import '../src/flows/owner_console.dart' show ReplyKind;
import '../src/flows/time_set.dart' show TimeAuto, timeBusyRetry;
import 'theme.dart';
import 'update_route.dart' show openSwUpdate;
import 'ui_state.dart';
import 'widgets.dart';

class NodePage extends StatefulWidget {
  const NodePage({super.key, required this.app, required this.id, required this.ui, this.openUpdate = false, this.deps});
  final AppLink app;
  /// tests: the operation deps (time/set); null = the app's
  final OpDeps? deps;
  final UiState ui;
  final String id;

  /// #329 PR 4 §2.8: opened from the home todo 「軟體更新還沒做完」: the update page opens on top
  final bool openUpdate;

  @override
  State<NodePage> createState() => _NodePageState();
}

class _NodePageState extends State<NodePage> {
  StreamSubscription<void>? _sub;
  // #174 D8 (O2): the phone's time, sent by itself on a fresh read that says so (once while this page is open), or
  // by the 「校正時間」 button; the answer's line
  late final OpDeps _d = widget.deps ?? opDeps(widget.app);
  final _timeAuto = TimeAuto();
  String _timeLine = '';
  bool _timeSending = false;
  Timer? _busyTimer, _wait;
  // #255 radio silence (design 255-silence-design-v3 §3.4): a tap on the switch runs one flow; the switch itself
  // shows the node's last read. The moment a request is written, the read the app holds is marked stale in the link
  // core (design §3.3; code review MAJOR-2): it was taken before the request and is not the node's state any more —
  // on this page, on a page opened later, and on the home page — until the link reads the node again.
  bool _silBusy = false;
  String _silPhase = '', _silLine = '';

  Future<void> _silenceTap(bool on, StatusView v) async {
    if (_silBusy) return;
    final w = silenceWords();
    if (on) {
      final t = BatTheme.of(context);
      final go = await showDialog<bool>(
          context: context,
          builder: (c) => AlertDialog(
                backgroundColor: t.surf,
                title: Text(w.confirmTitle,
                    key: const Key('silence-title'),
                    style: TextStyle(fontSize: Fs.title, fontWeight: FontWeight.w700, color: t.ink)),
                content: Text([w.confirmBody, if (v.maintNote.isNotEmpty) w.confirmMaint].join('\n\n'),
                    key: const Key('silence-body'), style: TextStyle(fontSize: Fs.body, height: 1.6, color: t.ink)),
                actions: [
                  Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                    BatButton(Btn.enterSilence, key: const Key('silence-go'), onPressed: () => Navigator.pop(c, true)),
                    const SizedBox(height: 6),
                    BatButton(Btn.cancel, kind: BtnKind.text, onPressed: () => Navigator.pop(c, false)),
                  ]),
                ],
              ));
      if (go != true || !mounted || _silBusy) return;
    }
    final link = widget.app.link;
    link.core.states[widget.id]?.stale = true;
    setState(() {
      _silBusy = true;
      _silPhase = '';
      _silLine = '';
    });
    final e = await silenceFlow(_d, widget.id, on,
        limitS: w.limitS,
        gone: () => !mounted,
        progress: (p) => mounted ? setState(() => _silPhase = p) : null,
        // #255 §10b: ending it in place -> the node is closed for the other pages, no countdown
        applying: (s) => widget.ui.markApply(widget.id, s));
    link.refresh(); // the read the switch follows from here on — asked for even when this page is gone
    // #255 §10b: the node fell back to a reboot to end the silence — the pages count down, its reset is closed; the
    // link going while it applied in place is the same fallback reboot (at most the down window)
    final fellBack = e.fallbackS > 0;
    if (e.stuck) {
      widget.ui.markStuck(widget.id);
    } else if (e.rebootS >= 0) {
      widget.ui.markDown(widget.id, e.rebootS > 0 ? e.rebootS : downDefaultS);
    } else if (fellBack) {
      widget.ui.markFallback(widget.id, e.fallbackS < downDefaultS ? e.fallbackS : downDefaultS);
    } else if (!on && (e.known || e.reported)) {
      widget.ui.clearDown(widget.id); // ended in place and reported: open again at once (as setAndReadBack)
    }
    if (!mounted) return;
    setState(() {
      _silBusy = false;
      _silPhase = '';
      _silLine = e.stuck ? stuckLine : (e.rebootS >= 0 || fellBack ? '$rebootLine。' : e.line);
    });
  }

  /// The switch row; null when the node did not say whether it is silent (an older node, no read yet).
  Widget? _silence(NodeInfo n) {
    final v = n.view;
    if (v == null || v.silent == null) return null;
    final known = n.fresh; // a stale read (old, or older than a request) is not shown as the node's state
    final w = silenceWords();
    return BatCard(children: [
      BatSwitchRow(
          key: const Key('node-silence'),
          icon: Icons.sensors_off_outlined,
          title: '無線電靜默',
          sub: _silPhase == 'closing' ? w.closing : '停止 HaLow 與手機 Wi-Fi 的發射；藍牙仍開著',
          value: known ? v.silent : null,
          busy: _silBusy,
          onChanged: _silBusy || !known ? null : (on) => _silenceTap(on, v)),
    ]);
  }

  Future<void> _sendTime({required bool auto, StatusView? v}) async {
    if (_timeSending) return;
    setState(() => _timeSending = true);
    final r = auto
        ? await _timeAuto.maybe(_d, widget.id, v, gone: () => !mounted)
        : await _timeAuto.byHand(_d, widget.id, gone: () => !mounted);
    if (!mounted) return;
    if (_timeAuto.owed(widget.id)) {
      // #255: the node is applying a change. No sentence; a read after the wait sends the time again.
      setState(() => _timeSending = false);
      _busyTimer?.cancel();
      _busyTimer = Timer(timeBusyRetry + const Duration(milliseconds: 200), () => mounted ? widget.app.link.refresh() : null);
      return;
    }
    setState(() {
      _timeSending = false;
      if (r == null) return;
      _timeLine = r.end == OpEnd.done && r.reply != null && r.reply!.kind != ReplyKind.notSent
          ? stripMarkers(r.reply!.text)
          : opLine(r);
    });
    widget.app.link.refresh(); // the next read shows the node's new time source
  }

  @override
  void initState() {
    super.initState();
    _sub = widget.app.link.changed.listen((_) => mounted ? setState(() {}) : null);
    // #255 §10b: the countdown of a reboot counts, and the page changes when it ends
    _wait = UiState.waitTicker(() => widget.ui.busyLeft(widget.id) > 0, () => mounted ? setState(() {}) : null);
    widget.app.nets.addListener(_netsChanged); // #329 PR 3 §2.4: the network group follows the records
    widget.app.sw.addListener(_netsChanged); // #329 PR 4 §2.8: 「還沒做完」
    if (widget.openUpdate) WidgetsBinding.instance.addPostFrameCallback((_) => mounted ? _update() : null);
  }

  Future<void> _update() async {
    await openSwUpdate(context, widget.app, widget.ui, widget.id);
    if (mounted) setState(() {});
  }

  void _netsChanged() {
    if (mounted) setState(() {});
  }

  @override
  void dispose() {
    widget.app.nets.removeListener(_netsChanged);
    widget.app.sw.removeListener(_netsChanged);
    _sub?.cancel();
    _busyTimer?.cancel(); // the retry's refresh is this page's: it goes with the page
    _wait?.cancel();
    super.dispose();
  }

  Future<void> _open(Widget page) async {
    await Navigator.of(context).push(MaterialPageRoute(builder: (_) => page));
    if (mounted) setState(() {});
  }

  /// §2.8 (code review A M-1 / B M2): 建立網路 on the check page -> 4.1 in make mode for this node; the check page's
  /// own lease goes at its dispose (the 開始 of 4.1 waits for it, D9).
  Future<void> _check(AppLink a, List<NetEntry> pending) async {
    final r = await Navigator.of(context).push<String>(
        MaterialPageRoute(builder: (_) => CheckNetPage(app: a, ui: widget.ui, preselect: widget.id, nets: pending)));
    if (r != goMake || !mounted) return;
    await Navigator.of(context).push(MaterialPageRoute(
        builder: (_) => NetFormPage(app: a, ui: widget.ui, makes: true, ticked: {widget.id}, back: nl.Page.node, backNode: widget.id)));
  }

  /// #329 PR 3 §2.4 (design §5.5 :755): 加入網路 when this node is not in a network and the phone has one; 檢查網路
  /// when a pending network was made by a node of this name; never 建立網路 (D8: the home page and 3.5 / 3.6 are where
  /// a network is made). Null = nothing to show.
  List<Widget>? _network(AppLink a, NodeInfo n) {
    final nets = a.nets.now;
    final silent = n.view?.silent == true; // #255 silence: joining now can only fail — the row is closed and says why
    final join = n.view != null && n.view!.nodeState.toInt() == 1 && nets.netFiles > 0;
    // R16: the member's join where this node is the entry of a team network on the phone, whatever its nodeState
    final entries = [
      for (final m in nets.mnets)
        if (a.devTrust && m.opens && m.entryLast4.isNotEmpty && sameLast4(rustLast4(widget.id), m.entryLast4)) m.id
    ];
    final member = entries.isNotEmpty;
    final me = 'node-${last4(widget.id).toLowerCase()}';
    final pending = [
      for (final e in nets.nets)
        if (!e.applied && e.view.members.any((m) => m.creator && m.name.toLowerCase() == me)) e
    ];
    if (!join && !member && pending.isEmpty) return null;
    return [
      const BatLabel('網路'),
      BatCard(children: [
        if (join || member)
          BatRow(
              key: const Key('node-join'),
              icon: Icons.hub_outlined,
              title: Btn.joinNetwork,
              sub: silent ? silenceWords().locked : null,
              enabled: !silent,
              // both -> asked in 4.1 (joinChoice); one -> that mode
              onTap: () => Navigator.of(context).push(MaterialPageRoute(
                  builder: (_) => NetFormPage(
                      app: a,
                      ui: widget.ui,
                      mode: join && member ? null : (member ? NetMode.member : NetMode.leader),
                      memberNet: entries.length == 1 ? entries.first : null,
                      ticked: {widget.id},
                      back: nl.Page.node,
                      backNode: widget.id)))),
        if (pending.isNotEmpty)
          BatRow(
              icon: Icons.fact_check_outlined,
              title: Btn.checkNetwork,
              sub: '這台建立的網路還沒確認建立完成',
              onTap: () => _check(a, pending)),
      ]),
    ];
  }

  /// §2.10 (E-M1): the new-key hint of this node's read, right under the verdict and before every group, whatever
  /// the node's state; its button sends through R17. Dev builds only (T-S5: the Rust entry has no dev gate, P9).
  Widget? _hint(AppLink a) {
    final h = a.link.hints[widget.id];
    if (!a.devTrust || h == null) return null;
    return StatusHero(
        key: const Key('node-hint'),
        look: Look.warn,
        text: h.line, // StatusHero shows the main part (#329 PR 6 D7)
        extra: [if (h.button) SendKeyButton(app: a, id: widget.id, off: a.link.core.blocked != null)]);
  }

  /// §2.10: 「隊員」 when the phone holds a network it made: the node's own network when it is in an applied one, else
  /// picked.
  List<Widget>? _team(AppLink a, NodeInfo n) {
    final nets = a.nets.now;
    if (!a.devTrust || nets.netFiles == 0) return null;
    final mine = nets.nets.where((e) => e.applied && n.view != null && e.view.netId == n.view!.netId).firstOrNull;
    return [
      const BatLabel('隊員'),
      BatCard(children: [
        BatRow(
            key: const Key('node-team'),
            icon: Icons.groups_outlined,
            title: '隊員名單',
            sub: '邀請、收申請、移除隊員與換密碼',
            onTap: () => _open(mine != null
                ? MembersPage(app: a, netId: mine.id)
                : PickNetPage(app: a, title: '隊員名單', next: (id) => MembersPage(app: a, netId: id)))),
      ]),
    ];
  }

  /// #329 PR 7 T6 (review A-M4 / B-M5 / F m-7): the status area's one button when Bluetooth is off or the app has no
  /// Bluetooth permission (the same as the home page's rows 1 / 2); 加入網路 stays the 「網路」 row, 建立網路 is never here
  /// (PR 3 D8). Null = no button.
  List<Widget>? _radioButton(AppLink a) => switch (a.link.core.blocked) {
        Why.bluetoothOff => [
            BatButton(Btn.openBluetooth,
                key: const Key('node-open-bt'),
                onPressed: () => openSystemSettings(context, 'bluetoothSettings', '請到手機的設定打開藍牙'))
          ],
        Why.noPermission => [
            BatButton(Btn.allowBluetooth, key: const Key('node-allow-bt'), onPressed: () async {
              await askBlePermission(context, a);
              if (mounted) setState(() {});
            })
          ],
        _ => null,
      };

  /// #255 owner reset §3.6: a node whose record is here but that is not found (it may have been reset, with the
  /// answer lost on the way): 「再確認一次」 looks for it as unclaimed, makes it prove itself, and asks before the
  /// record is removed. Null = no button.
  List<Widget>? _recheck(AppLink a, NodeInfo n) => n.shownWhy == Why.notFound && !n.rebooting && !n.notBack
      ? [
          BatButton('再確認一次',
              key: const Key('node-recheck'),
              kind: BtnKind.text,
              onPressed: () => _open(ResetPage(app: a, ui: widget.ui, id: widget.id, recheck: true)))
        ]
      : null;

  /// #329 PR 7 T9 (PR 2 review B-m12): 「網路：…」 under the status area, only for a fresh read of a node that is not
  /// 「已認領，還沒加入網路」 (k1 = 1: the verdict already says it). The name is this phone's record of that network.
  String? _membership(AppLink a, NodeInfo n) {
    final v = n.view;
    if (!n.fresh || v == null || v.nodeState.toInt() == 1) return null;
    final nets = a.nets.now;
    final name = v.netId.isEmpty
        ? null
        : nets.nets.where((e) => e.id == v.netId).firstOrNull?.view.netName ??
            nets.mnets.where((m) => m.opens && m.id == v.netId).firstOrNull?.name;
    try {
      final l = statusMembershipLine(nodeState: v.nodeState, netId: v.netId, name: name);
      return l.isEmpty ? null : l;
    } catch (_) {
      return null; // display only: no line rather than a broken page
    }
  }

  @override
  Widget build(BuildContext context) {
    final a = widget.app;
    if (!a.link.core.states.containsKey(widget.id)) {
      return const BatPage(title: '節點', body: [Text('這台節點已經不在這支手機上。')]);
    }
    final n = nodeInfo(a, widget.id, widget.ui);
    final clash = addrClash(n, [for (final o in a.link.core.states.keys) o == widget.id ? n : nodeInfo(a, o, widget.ui)]);
    final (look, line, meta) = nodeRowWords(n, firstRounds: a.link.core.firstRounds(widget.id));
    final v = n.view;
    if (n.fresh && !_timeSending && _timeAuto.due(widget.id, v)) {
      WidgetsBinding.instance.addPostFrameCallback((_) => mounted ? _sendTime(auto: true, v: v) : null);
    }
    final next = [
      // #329 PR 4 §2.3 (leave v4.1 §2): the unfinished-change line, right under the verdict when info key 10 is absent
      if (n.fresh && v != null && v.unfinished.isNotEmpty && v.unfinishedUnderVerdict) v.unfinished,
      if (n.fresh && v != null && lineOf(v).isNotEmpty) lineOf(v), // 329-takeover.md §1.3: the warning, else the note
      if (n.fresh && v != null && v.unfinished.isNotEmpty && !v.unfinishedUnderVerdict) v.unfinished,
      if (n.fresh && v != null && v.lagNote.isNotEmpty) v.lagNote,
      // #255: the node says it is in maintenance mode (status key 12) — the owner sees a mode they opened is still on
      if (n.fresh && v != null && v.maintNote.isNotEmpty) v.maintNote,
      // #174: what the node's clock is doing (status key 14), and the last time/set's answer
      if (n.fresh && v != null) ...v.timeLines,
      // #463 (design v3 §4): the address the node itself reports (status key 17); nothing when it did not say
      if (n.fresh && v != null && v.addr.isNotEmpty) '位址 ${v.addr}',
      // #255 ⑦: another node of this phone reports the same address
      if (clash.isNotEmpty) addrClashLine(clash),
      if (_timeLine.isNotEmpty) _timeLine,
      if (_silLine.isNotEmpty) _silLine,
      // #255 §10b / §8: while the node reboots for a change this app sent, and when it did not come back, the page
      // does not say "may be off or too far", and never invites a re-claim of a node the phone still owns
      if (n.notBack) overdueNext,
      if (n.shownWhy != null && !n.rebooting && !n.notBack) whyNext(n.shownWhy!),
      if (n.shownWhy == Why.notFound && n.state.strangers && !n.rebooting && !n.notBack) strangersNext,
    ];
    return BatPage(
      title: n.name,
      body: [
        StatusHero(
          look: look,
          text: line,
          next: next.isEmpty ? null : next.join('\n'),
          time: n.readWall == null ? null : (n.fresh ? '讀取於 ${hhmmss(n.readWall!)}' : meta),
          onRefresh: a.link.refresh,
          extra: _radioButton(a) ?? _recheck(a, n),
        ),
        if (_membership(a, n) case final m?)
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 4),
            child: Text(screenText(m),
                key: const Key('node-membership'),
                style: TextStyle(fontSize: Fs.body, height: 1.5, color: BatTheme.of(context).ink)),
          ),
        ?_hint(a),
        ...?_network(a, n),
        ...?_team(a, n),
        // #255 radio silence: the switch, above the phone Wi-Fi it also turns off
        ?_silence(n),
        // #329 PR 4 §2.3 (design §5.5): 手機 Wi-Fi, 軟體更新, 更多 (隊員: PR 5)
        const BatLabel('手機 Wi-Fi'),
        BatCard(children: [
          BatRow(
              key: const Key('node-wifi'),
              icon: Icons.wifi,
              title: '手機 Wi-Fi',
              sub: '給手機連的 Wi-Fi 名稱和密碼',
              onTap: () => _open(WifiPage(app: a, ui: widget.ui, id: widget.id))),
        ]),
        // #174 D8: 手動「校正時間」 is always there (the App also sends by itself when the node needs it)
        BatCard(children: [
          BatRow(
              key: const Key('node-time'),
              icon: Icons.schedule,
              title: _timeSending || _timeAuto.owed(widget.id) ? '正在校正時間…' : '校正時間',
              sub: '用這支手機的時間校正節點的時鐘',
              onTap: _timeSending || _timeAuto.owed(widget.id) ? null : () => _sendTime(auto: false)),
        ]),
        const BatLabel('軟體更新'),
        BatCard(children: [
          BatRow(
              key: const Key('node-update'),
              icon: Icons.system_update_alt,
              title: '軟體更新',
              // #255 silence: the node refuses maintenance mode while silent (reason 28) — closed here, with the reason
              sub: v?.silent == true
                  ? silenceWords().locked
                  : (a.sw.unfinished(widget.id) ? '還沒做完：已準備好，還沒套用' : '選更新檔、傳送、套用'),
              enabled: v?.silent != true,
              onTap: _update),
        ]),
        BatCard(children: [
          BatRow(
              key: const Key('node-more'),
              icon: Icons.more_horiz,
              title: Btn.more,
              sub: '改暱稱、國家、離開網路、技術資訊、移除',
              onTap: () => _open(MorePage(app: a, ui: widget.ui, id: widget.id))),
        ]),
      ],
    );
  }
}
