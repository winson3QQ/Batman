// #463 「換一個位址」 (design docs/design/463-address-plan-design-v3.md §5.5; trace 463-trace.md §9 A2, A3): the owner's
// way out of an address clash. One page: the sentence that names the consequence (the node's phones lose it for a
// moment; a node that runs the TAK server makes the team change their TAK setting), one button, then the result read
// back from the node. Owner 2026-12-13: the row sits on the node's 「更多」 page, first card, under 國家.
import 'package:flutter/material.dart';

import '../say.dart' show SayLine;
import '../src/flows/op_session.dart';
import '../src/flows/repick_flow.dart';
import '../src/nodelink/app_link.dart';
import '../src/rust/api/owner.dart' show repickConfirm;
import 'home_logic.dart' show needsPowerCycle;
import 'home_page.dart' show nodeInfo;
import 'settings_pages.dart' show downDefaultS, opDeps;
import 'theme.dart';
import 'ui_state.dart';
import 'widgets.dart';

class RepickPage extends StatefulWidget {
  const RepickPage({super.key, required this.app, required this.ui, required this.id, this.deps});
  final AppLink app;
  final UiState ui;
  final String id;
  final OpDeps? deps; // tests
  @override
  State<RepickPage> createState() => _RepickPageState();
}

class _RepickPageState extends State<RepickPage> {
  late final OpDeps _d = widget.deps ?? opDeps(widget.app);
  var _running = false;
  var _phase = '';
  RepickEnd? _end;

  Future<void> _go() async {
    setState(() {
      _running = true;
      _phase = '';
    });
    final e = await repickFlow(_d, widget.id,
        gone: () => !mounted,
        progress: (p) => mounted ? setState(() => _phase = p) : null,
        // #255 §10b: applied in place -> the node is closed for the other pages (reset, removal), no countdown
        applying: (s) => widget.ui.markApply(widget.id, s));
    widget.app.link.refresh(); // the read the node page follows from here on
    // #255 §10b: a reboot to apply it counts down and closes the node's reset; a stuck apply says power-cycle; the
    // link going while it applied in place is its fallback reboot: the countdown, at most the down window
    if (e.stuck) {
      widget.ui.markStuck(widget.id);
    } else if (e.rebootS >= 0) {
      widget.ui.markDown(widget.id, e.rebootS > 0 ? e.rebootS : downDefaultS);
    } else if (e.fallbackS > 0) {
      widget.ui.markFallback(widget.id, e.fallbackS < downDefaultS ? e.fallbackS : downDefaultS);
    } else if (e.addr.isNotEmpty) {
      widget.ui.clearDown(widget.id); // applied in place and reported: open again at once (as setAndReadBack)
    }
    if (!mounted) return;
    setState(() {
      _running = false;
      _end = e;
    });
  }

  @override
  Widget build(BuildContext context) {
    final t = BatTheme.of(context);
    final v = nodeInfo(widget.app, widget.id, widget.ui).view;
    final e = _end;
    return PopScope(
      canPop: !_running,
      child: BatPage(title: Btn.repick, body: [
        if (e == null) ...[
          Text(repickConfirm(), key: const Key('repick-confirm'), style: TextStyle(fontSize: Fs.body, height: 1.6, color: t.ink)),
          if (v != null && v.addr.isNotEmpty)
            Text('現在的位址 ${v.addr}', style: TextStyle(fontSize: Fs.body, color: t.sub)),
        ],
        if (_running)
          Text(_phase == 'applying' ? '節點正在換位址…' : '正在送出…', style: TextStyle(fontSize: Fs.body, color: t.sub)),
        if (e != null && e.stuck) SayLine(needsPowerCycle, key: const Key('repick-line')),
        if (e != null && !e.stuck && e.line.isNotEmpty)
          SayLine(e.line, key: const Key('repick-line'), style: TextStyle(fontSize: Fs.body, height: 1.6, color: t.ink)),
      ], foot: [
        if (e == null) ...[
          BatButton(Btn.repick, kind: BtnKind.danger, onPressed: _running ? null : _go),
          BatButton(Btn.cancel, kind: BtnKind.text, onPressed: _running ? null : () => Navigator.of(context).pop()),
        ] else
          BatButton(Btn.done, onPressed: () => Navigator.of(context).pop()),
      ]),
    );
  }
}
