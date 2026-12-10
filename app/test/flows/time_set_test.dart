// #174 design v5 D8 (O2; trace 174-rtc-trace.md I6): the App sends the phone's time by itself on a fresh status read
// whose `timeAuto` is set — once per node while the page is open — and never on a read that is not fresh or says
// nothing to do. Written before the code: on main 85981b4d TimeAuto / OwnerConsole.timeSet do not exist.
import 'package:batman_app/src/flows/op_session.dart';
import 'package:batman_app/src/flows/time_set.dart';
import 'package:batman_app/src/rust/api/owner.dart';
import 'package:batman_app/src/rust/frb_generated.dart';
import 'package:flutter_test/flutter_test.dart';

import '../support/fake_node.dart';
import 'op_session_test.dart' show Fx;
import 'owner_console_pr4_test.dart' show P4Session, st;

const fTime = 90;

class TSession extends P4Session {
  TSession(super.rust);
  @override
  OwnerStep requestTimeSet() {
    asked.add('time/set');
    return st(OwnerKind.write, frame: fTime, sent: true);
  }

  @override
  OwnerStep? onFrame({required List<int> frame}) => frame[0] == fTime + 1
      ? st(OwnerKind.answer, detail: '[TIME] 已用手機時間校正（調整 5 秒）')
      : super.onFrame(frame: frame);
}

StatusView v({bool fresh = true, bool auto = true}) => StatusView(
    color: 'green', row: 'r', sentence: 's', lagNote: '', warning: '', note: '', nodeState: 2, netId: '',
    version: '', tech: const [], fresh: fresh, rateNote: '', unfinished: '', unfinishedUnderVerdict: false,
    maintNote: '', canLeave: false, timeAuto: auto, timeLines: const []);

void main() {
  final rust = FakeRust();
  setUpAll(() => RustLib.initMock(api: rust));

  test('a fresh read that says so: one time/set, then not again for that node', () async {
    final f = Fx(rust, logins: 2, make: TSession.new);
    final ta = TimeAuto();
    final r = await f.run(() async => (await ta.maybe(f.d, 'Y1', v(), gone: () => false))!);
    expect(r.end, OpEnd.done);
    expect(r.reply?.text, contains('已用手機時間校正'));
    expect((f.rigs.first.session as TSession).asked, ['time/set']);
    expect(await ta.maybe(f.d, 'Y1', v(), gone: () => false), isNull, reason: 'once per node while the page is open');
    expect(f.logins, 1);
  });

  test('nothing to do, an old read, or no read: nothing is sent', () async {
    final f = Fx(rust, logins: 1, make: TSession.new);
    final ta = TimeAuto();
    expect(await ta.maybe(f.d, 'Y1', v(auto: false), gone: () => false), isNull);
    expect(await ta.maybe(f.d, 'Y1', v(fresh: false), gone: () => false), isNull);
    expect(await ta.maybe(f.d, 'Y1', null, gone: () => false), isNull);
    expect(f.logins, 0);
    expect(f.acq, isEmpty, reason: 'no lease taken');
  });
}
