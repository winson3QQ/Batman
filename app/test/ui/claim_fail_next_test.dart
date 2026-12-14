// #255 (reason 29, the device run of 2026-12-14 on 6c89): after 「認領沒有完成：這台節點的 HaLow 無線電沒有啟動，再試也不會好
// — 請找維修人員」 the page must not add 「可以再按「認領」試一次；仍然如此，把節點重新開機後再試。」 — the two would contradict.
// The other hints are as before (#329 PR 7, p1p2-check 3.4_refused). Negative control: the NoHalow rule removed -> the
// first test FAILS (the retry hint comes back).
import 'package:batman_app/claim.dart' show claimFailNext;
import 'package:flutter_test/flutter_test.dart';

const noHalow = '[CLAIM_FAIL] 認領沒有完成：這台節點的 HaLow 無線電沒有啟動，再試也不會好 — 請找維修人員\u001eNoHalow\u001f';
const notReady = '[CLAIM_FAIL] 認領沒有完成：節點還沒準備好，約一分鐘後再試；一直不行請拔電再上電\u001eNotReady\u001f';

void main() {
  test('no HaLow: no retry hint, whatever the page offers', () {
    for (final (qr, fromPending, pending) in [(true, false, false), (true, true, true), (false, false, true), (false, false, false)]) {
      expect(claimFailNext(noHalow, qr: qr, fromPending: fromPending, pending: pending), isNull, reason: '$qr $fromPending $pending');
    }
  });

  test('the other hints are unchanged', () {
    expect(claimFailNext(notReady, qr: true, fromPending: false, pending: false), '可以再按「認領」試一次；仍然如此，把節點重新開機後再試。');
    expect(claimFailNext('[CLAIM_FAIL] x [NOT_FOUND] y', qr: true, fromPending: false, pending: false), '確認之後再按「認領」。');
    expect(claimFailNext('[KEY_LEVEL] x', qr: true, fromPending: false, pending: false), '這支手機的金鑰現在不能用來新增節點，請找維修人員。');
    expect(claimFailNext(notReady, qr: false, fromPending: false, pending: true), '可以再按「從認領暫存恢復」試一次，或按「掃描 QR」重新認領。');
    expect(claimFailNext(notReady, qr: false, fromPending: false, pending: false), '請按「掃描 QR」，重新掃這台節點的 QR 碼。');
  });
}
