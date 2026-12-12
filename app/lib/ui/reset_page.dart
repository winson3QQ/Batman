// #255 owner reset (docs/design/255-owner-reset.md §3.6): 「恢復出廠設定」 of a node, and the node page's 「再確認一次」.
// The page asks first; then `reset` goes out on one OpSession.once; then, whatever the answer, the node is looked for
// as unclaimed and has to prove itself before the phone's record is removed (reset_flow.dart, reset_check.dart). The
// removal is the existing one ([removeNodeRecord]: lease, keep a copy, remove, forget), shared with 「從這支手機移除
// 這台節點」. This is not a wipe, and the page says so.
import 'dart:async';

import 'package:flutter/material.dart';

import '../say.dart' show SayLine, stripMarkers;
import '../src/flows/op_session.dart';
import '../src/flows/reset_check.dart';
import '../src/flows/reset_flow.dart';
import '../src/nodelink/app_link.dart';
import '../src/nodelink/lease.dart';
import '../src/rust/api/claim.dart' show frameLimit;
import '../src/rust/api/reset.dart' show ResetProbe;
import '../src/rust/api/simple.dart' show decodeStatus;
import 'home_logic.dart';
import 'home_page.dart' show nodeInfo;
import 'settings_pages.dart' show opDeps, opLine;
import 'theme.dart';
import 'ui_state.dart';
import 'widgets.dart';

/// T17 (moved out of the 「更多」 page, unchanged): keep a copy first; no copy -> nothing is deleted. Null = removed
/// (the record, the UI's memory of the node, an update left of it); else the line to show, and the record is as it was.
Future<String?> removeNodeRecord(AppLink a, UiState ui, String id) async {
  final lease = await a.link.acquire('移除節點', LeaseKind.session);
  if (lease == null) return '另一個操作還在進行：${a.reg.current?.name ?? ''}';
  String? err;
  try {
    final kept = await lease.run(() => a.writer.keepCopy(lease, 'node/$id'));
    if (!kept) {
      err = '沒有辦法先留一份副本，所以沒有移除。紀錄維持原樣。';
    } else {
      await lease.run(() => a.writer.remove(lease, 'node/$id'));
    }
  } catch (e) {
    debugPrint('BMAPP remove node failed: ${e.runtimeType}');
    err = '沒有移除成功，紀錄維持原樣。請再試一次；一直如此請找維修人員。';
  }
  await lease.release();
  if (err == null) {
    await ui.forget(id);
    a.sw.drop(id); // §2.6 (review A m7 / B m6): an update left of it goes too
  }
  return err;
}

/// What the removal's question was answered with. 「先恢復出廠設定」 is only offered while the node is still claimed
/// by this phone: removing it then throws away the only key that can reset it (#255, seen on the bench 2026-12-06).
enum RemoveAnswer { cancel, remove, resetFirst }

/// The removal's question (the 「更多」 page's dialog). [extra]: a sentence before the existing one (the recheck's
/// 「節點回報它已經恢復出廠」) — it also means the node is already in the factory state, so there is no key to lose
/// and no reset to offer.
///
/// With no [extra] the node is still claimed, and the old sentence ("要再新增，只能請維修人員重新燒錄") was wrong in
/// the way that matters: re-flashing does NOT bring back a chip node, whose identity lives in the secure element —
/// on 2026-12-06 a node was removed on the bench right after a claim and could only be recovered by writing the
/// reset state on its card as root, which a shipped node does not allow. So the question names the real consequence
/// and offers the way out.
Future<RemoveAnswer> askRemoveNode2(BuildContext context, String name, {String? extra}) async {
  final t = BatTheme.of(context);
  final claimed = extra == null;
  final a = await showDialog<RemoveAnswer>(
    context: context,
    builder: (c) => AlertDialog(
      backgroundColor: t.surf,
      title: Text(nameIn('要從這支手機移除', name, '嗎？') /* #329 PR 7 T16 (p1p2-check 5.7) */,
          key: const Key('remove-title'), style: TextStyle(fontSize: Fs.title, fontWeight: FontWeight.w700, color: t.ink)),
      // after a reset the node is in the factory state: its QR adds it again (seen on a phone, 2026-12-05: the
      // re-flash sentence was shown for a node that had just been reset)
      content: Text(
          claimed
              ? '這支手機會忘記它，之後不能再管理它。\n\n這台節點還被這支手機認領著：移除之後就沒有金鑰可以重置它了。'
                  '有安全晶片的節點連重燒記憶卡都救不回來，沒有晶片的要重燒卡換成新身分。\n\n建議先「恢復出廠設定」再移除。'
              : '$extra\n這支手機會忘記它，之後不能再管理它。要再新增，用機身上的 QR 碼。',
          key: const Key('remove-body'),
          style: TextStyle(fontSize: Fs.body, height: 1.6, color: t.ink)),
      actions: [
        Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          if (claimed) ...[
            // outlined, not solid: design §3 allows one solid button on a surface and that stays 「移除」, the action
            // this dialog is about (a11y board rule 'solid', test/support/a11y.dart)
            BatButton(Btn.resetFirst,
                key: const Key('remove-reset-first'), kind: BtnKind.secondary, onPressed: () => Navigator.pop(c, RemoveAnswer.resetFirst)),
            const SizedBox(height: 6),
          ],
          BatButton(Btn.remove, kind: BtnKind.danger, onPressed: () => Navigator.pop(c, RemoveAnswer.remove)),
          const SizedBox(height: 6),
          BatButton(Btn.cancel, kind: BtnKind.text, onPressed: () => Navigator.pop(c, RemoveAnswer.cancel)),
        ]),
      ],
    ),
  );
  return a ?? RemoveAnswer.cancel;
}

/// The old yes/no shape, for the callers that cannot offer a reset (the recheck after a reset: the node is already
/// in the factory state).
Future<bool> askRemoveNode(BuildContext context, String name, {String? extra}) async =>
    await askRemoveNode2(context, name, extra: extra) == RemoveAnswer.remove;

/// What the page needs besides its OpSession parts (the app's in [resetPageDeps]; fakes in tests).
class ResetPageDeps {
  const ResetPageDeps({required this.op, required this.search, required this.remove});
  final OpDeps op;

  /// ResetCheck.run under a lease of its own: true = proven, false = not, null = the radio is taken.
  final Future<bool?> Function(Duration budget, bool Function() gone) search;

  /// [removeNodeRecord].
  final Future<String?> Function() remove;
}

ResetCheck resetCheckOf(AppLink a) => ResetCheck(
      gate: a.gate,
      hint: a.link.hintOf,
      openRecord: a.prober.openRecord,
      status: (raw) {
        final s = decodeStatus(bytes: raw);
        return (s.state, s.idLast4);
      },
      frameLimit: (ctrl, mtu) async => frameLimit(ctrl: ctrl, mtu: mtu),
      start: (rec, fl) => ResetProbe.start(recordPlain: rec, frameLimit: fl),
      now: a.link.now,
      after: a.link.after,
      log: (l) => debugPrint('BMAPP $l'),
    );

ResetPageDeps resetPageDeps(AppLink a, UiState ui, String id) {
  final op = opDeps(a);
  return ResetPageDeps(
    op: op,
    search: (budget, gone) async {
      final lease = await a.link.acquire('確認恢復出廠', LeaseKind.session);
      if (lease == null) return null;
      Cancel? hold;
      unawaited(op.keepScreen(true));
      try {
        hold = lease.hold();
        return await resetCheckOf(a).run(lease, id, budget, gone: gone);
      } on StateError {
        return null; // the lease was gone before the search started
      } finally {
        hold?.call();
        await lease.release();
        unawaited(op.keepScreen(false));
      }
    },
    remove: () => removeNodeRecord(a, ui, id),
  );
}

/// The words of the question (design §3.6): what the node forgets, the networks it was in, the QR, and that this is
/// not a wipe.
const resetAskLines = [
  '這台節點會忘記這支手機，這支手機之後不能再管理它。',
  '它待過的網路，請管理員換密碼：機器上可能還留著舊的密碼。',
  '之後誰拿機身上的 QR 碼，都可以新增它。',
  '這不是清除：你改過的系統設定、裝過的東西、卡上的舊資料都可能還在。要交給不信任的人，請重新燒錄或換新卡。',
];

/// A node that is in a network: nothing is sent (the node would refuse; design §3.6).
const resetLeaveFirst = '這台節點還在網路裡。請先離開網路，再恢復出廠設定。';

class ResetPage extends StatefulWidget {
  const ResetPage({super.key, required this.app, required this.ui, required this.id, this.recheck = false, this.deps});
  final AppLink app;
  final UiState ui;
  final String id;

  /// The node page's 「再確認一次」: no request, only the search, and a question before the removal.
  final bool recheck;
  final ResetPageDeps? deps; // tests

  @override
  State<ResetPage> createState() => _ResetPageState();
}

class _ResetPageState extends State<ResetPage> {
  late final ResetPageDeps _d = widget.deps ?? resetPageDeps(widget.app, widget.ui, widget.id);
  bool _running = false, _done = false, _removed = false, _searched = false;
  String _phase = '';
  String _line = '';
  late final String _name = nodeInfo(widget.app, widget.id, widget.ui).name;

  /// The last read says the node is in a network (design §3.6: 已讀到的狀態).
  bool get _member => nodeInfo(widget.app, widget.id, widget.ui).view?.canLeave ?? false;

  @override
  void initState() {
    super.initState();
    if (widget.recheck) WidgetsBinding.instance.addPostFrameCallback((_) => _run());
  }

  ResetFlowDeps get _flow => ResetFlowDeps(
        send: () async {
          final op = await OpSession.once(_d.op, widget.id, '恢復出廠設定', (c, gone) => c.reset(), gone: () => !mounted);
          // which end the request had (an answer with its search seconds, no reply, not sent): no node data
          debugPrint('BMAPP reset sent: ${op.end.name} ${op.reply?.kind.name ?? '-'} ${op.reply?.value ?? '-'}');
          return op;
        },
        search: (budget) => _d.search(budget, () => !mounted),
        remove: _d.remove,
        onSearch: (budget) {
          if (mounted) setState(() => _phase = '正在確認節點已經恢復出廠…（最多約 ${budget.inSeconds} 秒，請留在節點旁邊，不要關掉這個畫面）');
        },
      );

  Future<void> _run() async {
    if (_running || _done) return;
    setState(() {
      _running = true;
      _line = '';
      _phase = widget.recheck ? '' : '正在送出…';
    });
    ResetResult r;
    try {
      r = widget.recheck
          ? await recheckFlow(_flow,
              unsure: recheckNotFoundLine,
              ask: () async => mounted && await askRemoveNode(context, _name, extra: '節點回報它已經恢復出廠。'))
          : await resetFlow(_flow);
    } catch (e) {
      debugPrint('BMAPP reset failed: ${e.runtimeType}');
      r = const ResetResult(ResetEnd.kept, line: '操作出錯，結果不明。手機裡的紀錄沒有改動，請回節點頁再確認一次。');
    }
    widget.app.link.refresh();
    if (!mounted) return;
    final op = r.op;
    setState(() {
      _running = false;
      _done = true;
      _phase = '';
      _removed = r.end == ResetEnd.removed;
      _searched = r.searched && r.end == ResetEnd.kept;
      _line = op != null ? opLine(op) : stripMarkers(r.line);
    });
  }

  void _close() {
    if (_removed) {
      Navigator.of(context).popUntil((r) => r.isFirst); // the node page has nothing left to show
    } else {
      Navigator.of(context).pop();
    }
  }

  @override
  Widget build(BuildContext context) {
    final t = BatTheme.of(context);
    final body = TextStyle(fontSize: Fs.body, height: 1.6, color: t.ink);
    final member = !widget.recheck && !_running && !_done && _member;
    return PopScope(
      canPop: !_running,
      child: BatPage(title: widget.recheck ? '再確認一次' : '恢復出廠設定', body: [
        if (!widget.recheck && !_done && !_running) ...[
          Text(nameIn('要把', _name, '恢復出廠設定嗎？'),
              key: const Key('reset-title'), style: TextStyle(fontSize: Fs.title, fontWeight: FontWeight.w700, color: t.ink)),
          if (member)
            Text(resetLeaveFirst, key: const Key('reset-leave-first'), style: body)
          else
            for (final l in resetAskLines) Text(l, style: body),
        ],
        if (widget.recheck && !_done)
          Text(nameIn('正在找', _name, '，確認它是不是已經恢復出廠…'), key: const Key('reset-recheck'), style: body),
        if (_phase.isNotEmpty) Text(_phase, key: const Key('reset-phase'), style: TextStyle(fontSize: Fs.body, height: 1.6, color: t.sub)),
        if (_line.isNotEmpty) SayLine(_line, key: const Key('reset-line'), style: body),
        // design §5 R3: the node may belong to another phone now — neither way of talking to it works any more
        // not after 「再確認一次」: the owner reset nothing there, and a node that is only not serving is still theirs
        if (_searched && !widget.recheck) Text(resetManualNote, key: const Key('reset-manual'), style: TextStyle(fontSize: Fs.body, height: 1.6, color: t.sub)),
      ], foot: [
        if (_done)
          BatButton(Btn.done, key: const Key('reset-done'), onPressed: _close)
        else if (widget.recheck)
          BatButton(Btn.cancel, kind: BtnKind.text, onPressed: _running ? null : () => Navigator.of(context).pop())
        else ...[
          if (!member)
            BatButton(_running ? '正在恢復出廠…' : '恢復出廠設定',
                key: const Key('reset-go'), kind: BtnKind.danger, onPressed: _running ? null : _run),
          BatButton(Btn.cancel, kind: BtnKind.text, onPressed: _running ? null : () => Navigator.of(context).pop()),
        ],
      ]),
    );
  }
}
