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
      ? st(OwnerKind.answer, detail: answers.isEmpty ? '[TIME] 已用手機時間校正（調整 5 秒）' : answers.removeAt(0))
      : super.onFrame(frame: frame);
}

/// what the sessions answer to time/set, in order, across sessions (empty: the set line)
final answers = <String>[];
const busy = '[TIME_BUSY] 校正時間沒有成功：節點忙碌中（正在更新或處理別的變更），請稍後再試';

StatusView v({bool fresh = true, bool auto = true}) => StatusView(
    color: 'green', row: 'r', sentence: 's', lagNote: '', warning: '', note: '', nodeState: 2, netId: '',
    version: '', tech: const [], fresh: fresh, rateNote: '', unfinished: '', unfinishedUnderVerdict: false,
    maintNote: '', canLeave: false, timeAuto: auto, timeLines: const [], silentUnsaved: false, silentOnAir: false, op: '', addr: '');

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

  // #255 (moved from #174, 174-rtc-trace.md:185): while the node applies a change time/set answers E_BUSY. No
  // sentence; the App sends it again at a later fresh read. Negative control: timeBusy() always false -> both FAIL.
  group('#255: the node is busy', () {
    setUp(() => timeBusyRetry = const Duration(milliseconds: 30));
    tearDown(() {
      timeBusyRetry = const Duration(seconds: 10);
      answers.clear();
    });

    test('by itself: no reply to show, not sent again at once, sent again after the wait', () async {
      answers.add(busy);
      final f = Fx(rust, logins: 3, make: TSession.new);
      final ta = TimeAuto();
      expect(await f.run(() => ta.maybe(f.d, 'Y1', v(), gone: () => false)), isNull, reason: 'busy is not shown');
      expect(ta.owed('Y1'), isTrue);
      expect(ta.due('Y1', v()), isFalse, reason: 'not on the very next read');
      expect(ta.due('Y1', v(fresh: false)), isFalse);
      await Future<void>.delayed(const Duration(milliseconds: 60));
      expect(ta.due('Y1', v(auto: false)), isTrue, reason: 'owed, whatever the new read says about the time');
      final r = await f.run(() => ta.maybe(f.d, 'Y1', v(auto: false), gone: () => false));
      expect(r?.reply?.text, contains('已用手機時間校正'));
      expect(ta.owed('Y1'), isFalse);
      expect(f.logins, 2);
      expect(ta.due('Y1', v()), isFalse, reason: 'once it is set: as before, not again');
    });

    test('by hand: the same, and past the limit the busy line is the reply', () async {
      answers.addAll([busy, busy]);
      final f = Fx(rust, logins: 3, make: TSession.new);
      final ta = TimeAuto();
      expect(await f.run(() => ta.byHand(f.d, 'Y1', gone: () => false)), isNull);
      expect(ta.owed('Y1'), isTrue);
      await Future<void>.delayed(const Duration(milliseconds: 60));
      final r = await f.run(() => ta.maybe(f.d, 'Y1', v(auto: false), gone: () => false, limit: Duration.zero));
      expect(r?.reply?.text, startsWith(timeBusyMark), reason: 'the owner asked: past the limit they are told');
      expect(ta.owed('Y1'), isFalse);
    });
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
