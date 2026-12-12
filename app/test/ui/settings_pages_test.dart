// #329 PR 4 §2.4 / §2.5: boards 5.6 (phone Wi-Fi) and 5.8 (country) on OpSession with a fake console (op_session_test's
// Fx: owner_console_test's Rig per login). T-W1 the node's rules, T-W2 the field emptied only after the login, T-W3
// 「結果不明」 + 重新讀取, T-W5 the passphrase in no log / reply and the field's flags, T-W6 the country menu's limits,
// T-W7 the confirm dialog, T-W8 the lease released after each read.
import 'dart:async';

import 'package:batman_app/secure_screen.dart';
import 'package:batman_app/src/nodelink/app_link.dart';
import 'package:batman_app/src/nodelink/core.dart';
import 'package:batman_app/src/nodelink/node_link.dart' show LoginForEnd;
import 'package:batman_app/src/rust/api/owner.dart' show SettingsView;
import 'package:batman_app/src/rust/frb_generated.dart';
import 'package:batman_app/ui/settings_pages.dart';
import 'package:batman_app/ui/ui_state.dart';
import 'package:batman_app/ui/widgets.dart' show BatRow;
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import '../flows/op_session_test.dart' show Fx;
import '../flows/owner_console_pr4_test.dart' show P4Session;
import '../support/fake_node.dart' as nus show FakeRust;
import 'pages_test.dart' show app, host, id, sv;
import 'ui_state_test.dart' show MemStore;

const secret = 'correct-horse-1';

void main() {
  final rust = nus.FakeRust();
  setUpAll(() => RustLib.initMock(api: rust));

  Future<void> allowSecure(WidgetTester t) async =>
      t.binding.defaultBinaryMessenger.setMockMethodCallHandler(secureChannel, (c) async => true);

  // the fake links run on their own clocks, outside the widget test's fake time (their close waits on them)
  Future<void> settle(WidgetTester t, Fx f) async {
    for (var i = 0; i < 6; i++) {
      await t.runAsync(() async {
        for (final r in f.rigs) {
          await r.clock.run(500);
        }
      });
      await t.pump(const Duration(milliseconds: 100));
    }
  }

  // #255 §10b: the UiState of the page opened last (what the app waits for from the node is recorded there)
  late UiState pageUi;

  Future<Fx> openWifi(WidgetTester t, {int logins = 2}) async {
    await allowSecure(t);
    final f = Fx(rust, logins: logins);
    final a = app();
    await t.pumpWidget(host(WifiPage(app: a, ui: pageUi = UiState(MemStore()), id: id, deps: f.d)));
    await settle(t, f);
    return f;
  }

  /// [page] pushed over a base route (back on a root route never pops: a PopScope test needs a route under it)
  Future<void> pushed(WidgetTester t, Widget page) async {
    await t.pumpWidget(host(Builder(
        builder: (c) => TextButton(
            onPressed: () => Navigator.of(c).push(MaterialPageRoute(builder: (_) => page)), child: const Text('base')))));
    await t.tap(find.text('base'));
    await t.pump();
    await t.pump(const Duration(seconds: 1));
  }

  TextField field(WidgetTester t, String key) => t.widget<TextField>(find.byKey(Key(key)));
  bool sendEnabled(WidgetTester t) => t.widget<FilledButton>(find.widgetWithText(FilledButton, '送出')).onPressed != null;

  group('5.6 phone Wi-Fi', () {
    testWidgets('the current name is read (one operation, lease released) and fills the name field', (t) async {
      final f = await openWifi(t);
      expect(find.text('node-ap'), findsWidgets);
      expect(field(t, 'wifi-ssid').controller!.text, 'node-ap');
      expect(f.reg.current, isNull, reason: 'T-W8: the read gave the lease back');
      expect((f.rigs.first.session as P4Session).asked, ['settings/get']);
    });

    for (final (ssid, pass, ok) in [
      ('node-ap', 'abcdefghijk', false), // 11
      ('node-ap', 'abcdefghijkl', true), // 12
      ('node-ap', 'a' * 63, true),
      ('node-ap', 'a' * 64, false),
      ('node-ap', 'abc def ghijkl', false), // a blank
      ('node-ap', 'abcdefghijk#', false), // outside the set
      ('node-ap', 'CHANGE-ME-NOW', false), // the placeholder (review A m2)
      (' node-ap', 'abcdefghijkl', false),
      ('node-ap ', 'abcdefghijkl', false),
      ('node ap', 'abcdefghijkl', true), // a blank inside the name is fine
      ('a' * 33, 'abcdefghijkl', false),
      ('', 'abcdefghijkl', false),
      ('節點', 'abcdefghijkl', false),
    ]) {
      testWidgets('T-W1: "$ssid" / ${pass.length} chars -> ${ok ? 'can send' : 'cannot'}', (t) async {
        await openWifi(t);
        await t.enterText(find.byKey(const Key('wifi-ssid')), ssid);
        await t.enterText(find.byKey(const Key('wifi-pass')), pass);
        await t.pump();
        expect(sendEnabled(t), ok);
      });
    }

    // #329 PR 7 (p1p2-check phone_wifi): the name's rule is said once the user has typed in the field, not before (the
    // board phone_wifi: an empty field from an unread name showed it in red at once). Negative control: errorText always
    // ssidBad -> the board check FAILs; never -> this test FAILs.
    testWidgets('the name rule shows after the user edits the name', (t) async {
      await openWifi(t);
      expect(find.text('名稱要 1–32 個字元'), findsNothing);
      await t.enterText(find.byKey(const Key('wifi-ssid')), '');
      await t.pump();
      expect(find.text('名稱要 1–32 個字元'), findsOneWidget);
    });

    testWidgets('T-W2 / T-W5: sent -> 已更新; the field is empty; the passphrase is in no log line', (t) async {
      final logs = <String>[];
      final saved = debugPrint;
      debugPrint = (String? m, {int? wrapWidth}) => logs.add(m ?? '');
      try {
      final f = await openWifi(t);
      await t.enterText(find.byKey(const Key('wifi-pass')), secret);
      await t.pump();
      await t.tap(find.widgetWithText(FilledButton, '送出'));
      await settle(t, f);
      expect(find.textContaining('已更新'), findsOneWidget);
      expect(field(t, 'wifi-pass').controller!.text, isEmpty);
      expect((f.rigs[1].session as P4Session).asked, ['settings/set ap node-ap']);
      expect(logs.join('\n'), isNot(contains(secret)));
      expect(f.reg.current, isNull);
      } finally {
        debugPrint = saved; // restored inside the test (the binding checks it)
      }
    });

    // #255 (bench, 2026-12-05): a node that applies the change at a reboot answers settings/set with the reboot and
    // no setting. The page said 「手機請用新的名稱「」和密碼連線」 and took the empty answer for the current values.
    const rebooting = SettingsView(read: false, name: '', country: '', channel: -1, bwMhz: -1, rebootS: 5, applyS: -1, downS: 155, apSsid: '');
    testWidgets('a node that reboots to apply: the countdown, here and for the other pages', (t) async {
      final f = await openWifi(t);
      (f.rigs[1].session as P4Session).setView = rebooting;
      await t.enterText(find.byKey(const Key('wifi-ssid')), 'team-7');
      await t.enterText(find.byKey(const Key('wifi-pass')), secret);
      await t.pump();
      await t.tap(find.widgetWithText(FilledButton, '送出'));
      await settle(t, f);
      expect(pageUi.downLeft(id), inInclusiveRange(140, 155), reason: 'key 5 + key 6');
      expect(find.byKey(const Key('away-line')), findsOneWidget);
      // negative control: an ordinary answer starts nothing
      final g = await openWifi(t);
      await t.enterText(find.byKey(const Key('wifi-ssid')), 'team-7');
      await t.enterText(find.byKey(const Key('wifi-pass')), secret);
      await t.pump();
      await t.tap(find.widgetWithText(FilledButton, '送出'));
      await settle(t, g);
      expect((pageUi.downLeft(id), pageUi.busyLeft(id), pageUi.overdue(id)), (0, 0, false));
      expect(find.byKey(const Key('away-line')), findsNothing);
    });

    testWidgets('a node that reboots to apply: the line says so, with the name that was sent; no memo, no 重新讀取',
        (t) async {
      final f = await openWifi(t);
      (f.rigs[1].session as P4Session).setView = rebooting;
      await t.enterText(find.byKey(const Key('wifi-ssid')), 'team-7');
      await t.enterText(find.byKey(const Key('wifi-pass')), secret);
      await t.pump();
      await t.tap(find.widgetWithText(FilledButton, '送出'));
      await settle(t, f);
      expect(find.text('已送出。節點會自己重新開機來套用；開機後手機請用新的名稱「team-7」和密碼連線。'), findsOneWidget);
      expect(find.textContaining('「」'), findsNothing);
      expect(find.text('重新讀取'), findsNothing);
      expect(f.d.memo[id], isNull, reason: 'an answer without settings is not what the node has now');
    });

    test('apSetLine: never an empty name', () {
      const read = SettingsView(read: true, name: 'n', country: 'US', channel: 42, bwMhz: 2, rebootS: -1, applyS: -1, downS: -1, apSsid: 'node-ap');
      const noName = SettingsView(read: true, name: 'n', country: 'US', channel: 42, bwMhz: 2, rebootS: -1, applyS: -1, downS: -1, apSsid: '');
      const unread = SettingsView(read: false, name: '', country: '', channel: -1, bwMhz: -1, rebootS: -1, applyS: -1, downS: -1, apSsid: '');
      expect(apSetLine(read, 'sent'), '已更新。手機請用新的名稱「node-ap」和密碼連線。');
      expect(apSetLine(noName, 'sent'), '已更新。手機請用新的名稱「sent」和密碼連線。');
      expect(apSetLine(unread, 'sent'), '已更新；目前的名稱要重新讀取才看得到。');
      expect(apSetLine(rebooting, 'sent'), contains('「sent」'));
    });

    testWidgets('T-W2 (review D m6): a login that fails leaves the passphrase in the field (nothing sent)', (t) async {
      final f = await openWifi(t);
      f.loginEnd = LoginForEnd.notFound;
      await t.enterText(find.byKey(const Key('wifi-pass')), secret);
      await t.pump();
      await t.tap(find.widgetWithText(FilledButton, '送出'));
      await settle(t, f);
      expect(field(t, 'wifi-pass').controller!.text, secret);
      expect(find.textContaining('沒有找到這台節點'), findsOneWidget);
    });

    // #329 honest-errors C2. Negative control: opLine not passing `found` -> the old line, FAIL.
    testWidgets('a login that ends with the node near: the page says so, not 「沒有找到」', (t) async {
      final f = await openWifi(t);
      f
        ..loginEnd = LoginForEnd.notFound
        ..loginFound = true;
      await t.enterText(find.byKey(const Key('wifi-pass')), secret);
      await t.pump();
      await t.tap(find.widgetWithText(FilledButton, '送出'));
      await settle(t, f);
      expect(find.textContaining('附近有像是這台節點的裝置，但沒有連上'), findsOneWidget);
      expect(find.textContaining('沒有找到這台節點'), findsNothing);
      expect(field(t, 'wifi-pass').controller!.text, secret);
    });

    testWidgets('T-W3: lost after the sent write -> 結果不明 and 重新讀取', (t) async {
      final f = await openWifi(t);
      f.rigs[1].radio.silent = true;
      await t.enterText(find.byKey(const Key('wifi-pass')), secret);
      await t.pump();
      await t.tap(find.widgetWithText(FilledButton, '送出'));
      await settle(t, f);
      f.rigs[1].radio.drop();
      await settle(t, f);
      expect(find.textContaining('結果不明 — 請重新讀取設定'), findsOneWidget);
      expect(find.widgetWithText(TextButton, '重新讀取'), findsOneWidget);
    });

    testWidgets('the node refuses -> its reason, never 已更新', (t) async {
      final f = await openWifi(t);
      (f.rigs[1].session as P4Session).setAnswer = 'error';
      await t.enterText(find.byKey(const Key('wifi-pass')), secret);
      await t.pump();
      await t.tap(find.widgetWithText(FilledButton, '送出'));
      await settle(t, f);
      expect(find.textContaining('節點不接受這個值'), findsOneWidget);
      expect(find.textContaining('已更新'), findsNothing);
    });

    testWidgets('T-W5: the passphrase field cannot be copied, autofilled or learned; shown = the visible-password keyboard',
        (t) async {
      await openWifi(t);
      var p = field(t, 'wifi-pass');
      expect((p.obscureText, p.enableInteractiveSelection, p.autofillHints, p.enableIMEPersonalizedLearning, p.enableSuggestions),
          (true, false, null, false, false));
      await t.tap(find.byKey(const Key('wifi-show')));
      await t.pump();
      p = field(t, 'wifi-pass');
      expect((p.obscureText, p.keyboardType), (false, TextInputType.visiblePassword));
    });

    testWidgets('code review A m5: while sending, back does not close the page; the fields cannot change (B m7)', (t) async {
      await allowSecure(t);
      final f = Fx(rust);
      await pushed(t, WifiPage(app: app(), ui: UiState(MemStore()), id: id, deps: f.d));
      await settle(t, f);
      f.rigs[1].radio.silent = true;
      await t.enterText(find.byKey(const Key('wifi-pass')), secret);
      await t.pump();
      await t.tap(find.widgetWithText(FilledButton, '送出'));
      await settle(t, f);
      expect(field(t, 'wifi-ssid').enabled, isFalse);
      await t.state<NavigatorState>(find.byType(Navigator)).maybePop();
      await t.pump(const Duration(seconds: 1));
      await t.pump(); // a popped route goes on the frame after its transition
      await t.pump(const Duration(seconds: 5));
      expect(find.byType(WifiPage), findsOneWidget);
    });

    testWidgets('the page is a SecureScreen', (t) async {
      await openWifi(t);
      expect(find.byType(SecureScreen), findsOneWidget);
    });
  });

  group('5.8 country', () {
    /// [cc]: the country settings/get answers (#329 PR 6: a node still set to TW, the only way a US-only menu has
    /// something to change)
    Future<(Fx, Object)> openCountry(WidgetTester t,
        {int nodeState = 1, bool fresh = true, bool push = false, String cc = 'TW'}) async {
      final f = Fx(rust);
      (f.rigs[0].session as P4Session).now =
          SettingsView(read: true, name: 'BCM2711-6c89', country: cc, channel: 42, bwMhz: 2, rebootS: -1, applyS: -1, downS: -1, apSsid: 'node-ap');
      final a = app();
      final s = a.link.core.states[id]!;
      {
        s
          ..kind = Kind.read
          ..view = 'yellow'
          ..readAt = fresh ? a.link.now() : a.link.now() - 400000 // older than NodeLink's 300 s
          ..extra = sv('yellow', nodeState: nodeState)
          ..last = Concl.read;
      }
      final page = CountryPage(app: a, ui: pageUi = UiState(MemStore()), id: id, deps: f.d);
      if (push) {
        await pushed(t, page);
      } else {
        await t.pumpWidget(host(page));
      }
      await settle(t, f);
      return (f, a);
    }

    bool rowEnabled(WidgetTester t, String cc) => t.widget<BatRow>(find.byKey(Key('country-$cc'))).enabled;

    // #329 PR 6 D11 / T6-9: the menu is US only (「美國 US（台灣使用這個頻段）」); a node set to TW shows it as not in the
    // list and can be changed to US. Negative control: TW put back in the menu -> FAIL.
    testWidgets('T6-9: the menu has only US; a node set to TW shows 「TW（不在可選清單）」', (t) async {
      await openCountry(t);
      expect(find.byKey(const Key('country-TW')), findsNothing);
      expect(find.textContaining('台灣 TW'), findsNothing);
      expect(find.byKey(const Key('country-US')), findsOneWidget);
      expect(find.text('美國 US（台灣使用這個頻段）'), findsOneWidget);
      expect(t.widget<BatRow>(find.byKey(const Key('country-now'))).right, 'TW（不在可選清單）');
      expect(countries.keys.toSet(), {'US'});
    });

    // plan §11 MINOR: the node's value is a node string: control / format characters dropped, at most 8 characters.
    // Negative control: countryShown returning its input -> FAIL.
    testWidgets('T6-9: the current value from the node is cleaned (control characters, 8 characters)', (t) async {
      await openCountry(t, cc: 'T${String.fromCharCode(0x202e)}W\n\u0007ABCDEFGHIJ');
      expect(t.widget<BatRow>(find.byKey(const Key('country-now'))).right, 'TWABCDEF（不在可選清單）');
    });

    testWidgets('T-W7 / T6-9: a fresh read, not in a network, node TW -> US confirmed -> settings/set US -> 已更新', (t) async {
      final (f, _) = await openCountry(t);
      expect(rowEnabled(t, 'US'), isTrue);
      await t.tap(find.byKey(const Key('country-US')));
      await t.pumpAndSettle();
      expect(find.textContaining('從 TW（不在可選清單） 改成 美國 US（台灣使用這個頻段）'), findsOneWidget);
      await t.tap(find.widgetWithText(FilledButton, '改'));
      await settle(t, f);
      expect((f.rigs[1].session as P4Session).asked, ['settings/set country US']);
      expect(find.text('已更新。'), findsOneWidget);
    });

    // #255 §10b 「倒數只在重開時出現」: the reboot answer starts the countdown (key 5 + key 6 = 155 s here), on this
    // page and — through UiState — on the node's row everywhere. Negative control: markDown removed from
    // setAndReadBack -> FAILS.
    testWidgets('#255: a node that reboots to apply the country: the countdown', (t) async {
      final (f, _) = await openCountry(t);
      expect(find.byKey(const Key('away-line')), findsNothing);
      (f.rigs[1].session as P4Session).setView =
          const SettingsView(read: false, name: '', country: '', channel: -1, bwMhz: -1, rebootS: 5, applyS: -1, downS: 155, apSsid: '');
      await t.tap(find.byKey(const Key('country-US')));
      await t.pumpAndSettle();
      await t.tap(find.widgetWithText(FilledButton, '改'));
      await settle(t, f);
      expect(pageUi.downLeft(id), inInclusiveRange(140, 155));
      expect(find.textContaining(RegExp(r'^重開中，約 1[45]\d 秒後回來$')), findsOneWidget);
    });

    testWidgets('#255: a node that reboots to apply the country says so', (t) async {
      final (f, _) = await openCountry(t);
      (f.rigs[1].session as P4Session).setView =
          const SettingsView(read: false, name: '', country: '', channel: -1, bwMhz: -1, rebootS: 5, applyS: -1, downS: 155, apSsid: '');
      await t.tap(find.byKey(const Key('country-US')));
      await t.pumpAndSettle();
      await t.tap(find.widgetWithText(FilledButton, '改'));
      await settle(t, f);
      expect(find.text('已送出。節點會自己重新開機來套用，新的國家在重新開機後生效。'), findsOneWidget);
    });

    // #255 radio owner design v3 §10b (trace T9, the country row): the node applies the country in place. The row
    // spins with the old value, the menu is off, and the value shown afterwards is the one READ BACK from the node.
    // Negative control: the in-place branch disabled in CountryPage -> both FAIL.
    group('#255 in place', () {
      const live = SettingsView(read: false, name: '', country: '', channel: -1, bwMhz: -1, rebootS: -1, applyS: 483, downS: 150, apSsid: '');
      const after = SettingsView(read: true, name: 'BCM2711-6c89', country: 'US', channel: 42, bwMhz: 2, rebootS: -1, applyS: -1, downS: -1, apSsid: 'node-ap');
      setUp(() => applyPollEvery = const Duration(milliseconds: 50));
      tearDown(() => applyPollEvery = const Duration(seconds: 2));

      Future<(Fx, P4Session)> change(WidgetTester t, List<String> states) async {
        final (f, _) = await openCountry(t);
        final s = f.rigs[1].session as P4Session;
        s.setView = live;
        s.now = after;
        s.applyStates = states;
        await t.tap(find.byKey(const Key('country-US')));
        await t.pumpAndSettle();
        await t.tap(find.widgetWithText(FilledButton, '改'));
        return (f, s);
      }

      BatRow now(WidgetTester t) => t.widget<BatRow>(find.byKey(const Key('country-now')));

      testWidgets('the row keeps the old country and spins while the node applies, then shows the one read back', (t) async {
        final (f, s) = await change(t, ['pending', 'pending', 'pending', 'pending', 'pending', 'pending', 'pending', 'pending']);
        await settle(t, f);
        expect(now(t).busy, isTrue);
        expect(now(t).right, 'TW（不在可選清單）', reason: 'the old value stays');
        expect(rowEnabled(t, 'US'), isFalse, reason: 'no second change while the node applies');
        expect(find.byKey(const Key('country-line')), findsNothing);
        expect(find.byKey(const Key('country-why')), findsNothing, reason: 'no sentence explains the disabled menu');
        s.applyStates = ['ok'];
        await settle(t, f);
        expect(now(t).busy, isFalse);
        expect(now(t).right, '美國 US（台灣使用這個頻段）');
        expect(find.textContaining('已更新'), findsNothing);
        expect(find.textContaining('重新讀取'), findsNothing);
        expect(s.asked.first, 'settings/set country US');
        expect(s.asked.last, 'settings/get');
        expect(f.d.memo[id]!.country, 'US');
        expect(f.reg.current, isNull);
      });

      testWidgets('S5′ (failed(reboot)): one line, the old country stays', (t) async {
        final (f, _) = await change(t, ['pending', 'stuck']);
        await settle(t, f);
        expect(find.text(stuckLine), findsOneWidget);
        expect(now(t).busy, isFalse);
        expect(now(t).right, 'TW（不在可選清單）');
      });
    });

    testWidgets('T-W7: 取消 sends nothing', (t) async {
      final (f, _) = await openCountry(t);
      await t.tap(find.byKey(const Key('country-US')));
      await t.pumpAndSettle();
      await t.tap(find.widgetWithText(TextButton, '取消'));
      await settle(t, f);
      expect(f.logins, 1, reason: 'only the read logged in');
    });

    testWidgets('a node already US: tapping US sends nothing', (t) async {
      final (f, _) = await openCountry(t, cc: 'US');
      expect(t.widget<BatRow>(find.byKey(const Key('country-now'))).right, '美國 US（台灣使用這個頻段）');
      await t.tap(find.byKey(const Key('country-US')));
      await t.pumpAndSettle();
      expect(find.byType(AlertDialog), findsNothing);
      expect(f.logins, 1);
    });

    testWidgets('T-W6: in a network -> the menu cannot be used, and says why', (t) async {
      final (f, _) = await openCountry(t, nodeState: 2);
      expect(rowEnabled(t, 'US'), isFalse);
      expect(find.text('要先離開網路才能改國家。'), findsOneWidget);
      await t.tap(find.byKey(const Key('country-US')));
      await t.pumpAndSettle();
      expect(find.byType(AlertDialog), findsNothing);
      expect(f.logins, 1);
    });

    testWidgets('code review A m2: the menu follows the NodeLink reads while the page is open', (t) async {
      final (_, ao) = await openCountry(t, nodeState: 2);
      final a = ao as AppLink;
      expect(rowEnabled(t, 'US'), isFalse);
      a.link.core.states[id]!.extra = sv('yellow', nodeState: 1); // the next read: not in a network any more
      a.link.radio(); // nothing changes in NodeLink but it tells its listeners
      await t.pump();
      await t.pump(); // the stream delivers after this frame
      expect(rowEnabled(t, 'US'), isTrue);
      await a.link.dispose();
    });

    testWidgets('code review A m2 / B m8: the outcome not known -> 重新讀取', (t) async {
      final (f, _) = await openCountry(t);
      f.rigs[1].radio.silent = true;
      await t.tap(find.byKey(const Key('country-US')));
      await t.pumpAndSettle();
      await t.tap(find.widgetWithText(FilledButton, '改'));
      await settle(t, f);
      f.rigs[1].radio.drop();
      await settle(t, f);
      expect(find.textContaining('結果不明'), findsOneWidget);
      expect(find.widgetWithText(OutlinedButton, '重新讀取'), findsOneWidget);
    });

    testWidgets('code review A m5: while sending, back does not close the page', (t) async {
      final (f, _) = await openCountry(t, push: true);
      f.rigs[1].radio.silent = true;
      await t.tap(find.byKey(const Key('country-US')));
      await t.pumpAndSettle();
      await t.tap(find.widgetWithText(FilledButton, '改'));
      await settle(t, f);
      await t.state<NavigatorState>(find.byType(Navigator)).maybePop();
      await t.pump(const Duration(seconds: 1));
      await t.pump(); // a popped route goes on the frame after its transition
      await t.pump(const Duration(seconds: 5));
      expect(find.byType(CountryPage), findsOneWidget);
    });

    testWidgets('T-W6: no fresh read of the node -> the menu cannot be used', (t) async {
      await openCountry(t, fresh: false);
      expect(rowEnabled(t, 'US'), isFalse);
      expect(find.textContaining('先讓手機讀到這台的狀態'), findsOneWidget);
    });

    testWidgets('T-W6: the settings could not be read -> the menu cannot be used, 重新讀取', (t) async {
      final f = Fx(rust)..loginEnd = LoginForEnd.notFound;
      final a = app();
      a.link.core.states[id]! // a fresh read, not in a network: only the settings read is missing
        ..kind = Kind.read
        ..view = 'yellow'
        ..readAt = a.link.now()
        ..extra = sv('yellow', nodeState: 1)
        ..last = Concl.read;
      await t.pumpWidget(host(CountryPage(app: a, ui: UiState(MemStore()), id: id, deps: f.d)));
      await settle(t, f);
      expect(rowEnabled(t, 'US'), isFalse);
      expect(find.textContaining('讀不到目前的國家'), findsOneWidget);
      expect(find.widgetWithText(OutlinedButton, '重新讀取'), findsOneWidget);
      expect(find.textContaining('讀不到目前的國家（60 秒內沒有找到這台節點'), findsOneWidget, reason: 'the reason in brackets, as before');
    });

    // #329 honest-errors C2 (code review A-6): the found line has brackets of its own -> not inside another pair
    testWidgets('the settings read ends with the node near: the line, not in brackets', (t) async {
      final f = Fx(rust)
        ..loginEnd = LoginForEnd.notFound
        ..loginFound = true;
      final a = app();
      a.link.core.states[id]!
        ..kind = Kind.read
        ..view = 'yellow'
        ..readAt = a.link.now()
        ..extra = sv('yellow', nodeState: 1)
        ..last = Concl.read;
      await t.pumpWidget(host(CountryPage(app: a, ui: UiState(MemStore()), id: id, deps: f.d)));
      await settle(t, f);
      expect(find.textContaining('讀不到目前的國家。附近有像是這台節點的裝置，但沒有連上'), findsOneWidget);
      expect(find.textContaining('讀不到目前的國家（'), findsNothing);
      expect(find.textContaining('沒有找到這台節點'), findsNothing);
    });
  });

  // 329-takeover.md §1.2 / §7 W1–W6: the last value read in this app run (SettingsMemo) as a label only.
  group('329-takeover: the last value read', () {
    SettingsView view({String ap = 'old-ap', String cc = 'US'}) =>
        SettingsView(read: true, name: 'BCM2711-6c89', country: cc, channel: 42, bwMhz: 2, rebootS: -1, applyS: -1, downS: -1, apSsid: ap);

    /// The Wi-Fi page with [memo] put first; the page's read waits for [slow] when given.
    Future<Fx> wifi(WidgetTester t, {SettingsView? memo, Completer<void>? slow, LoginForEnd end = LoginForEnd.ok}) async {
      await allowSecure(t);
      final f = Fx(rust)
        ..slowLogin = slow
        ..loginEnd = end;
      if (memo != null) f.d.memo.put(id, memo);
      await t.pumpWidget(host(WifiPage(app: app(), ui: UiState(MemStore()), id: id, deps: f.d)));
      await t.pump();
      return f;
    }

    testWidgets('W1: a memo -> 「<名稱>（確認中…）」 at once, then the read value', (t) async {
      final slow = Completer<void>();
      final f = await wifi(t, memo: view(), slow: slow);
      expect(find.text('old-ap（確認中…）'), findsOneWidget);
      expect(find.text('讀取中…'), findsNothing);
      expect(field(t, 'wifi-ssid').controller!.text, isEmpty, reason: 'the field is not filled from the memo');
      slow.complete();
      await settle(t, f);
      expect(find.text('old-ap（確認中…）'), findsNothing);
      expect(field(t, 'wifi-ssid').controller!.text, 'node-ap');
      expect(f.d.memo[id]!.apSsid, 'node-ap', reason: 'W4: put after a read');
    });

    testWidgets('W2 / W5: a memo and a failed first read -> 「上次讀到」; the field empty, 送出 disabled', (t) async {
      final f = await wifi(t, memo: view(), end: LoginForEnd.notFound);
      await settle(t, f);
      expect(find.text('上次讀到：old-ap'), findsOneWidget);
      expect(find.text('讀不到'), findsNothing);
      expect(field(t, 'wifi-ssid').controller!.text, isEmpty);
      await t.enterText(find.byKey(const Key('wifi-pass')), secret);
      await t.pump();
      expect(sendEnabled(t), isFalse);
    });

    testWidgets('W5: a memo and a read that returns another name -> the field has the read name', (t) async {
      final f = await wifi(t, memo: view());
      await settle(t, f);
      expect(field(t, 'wifi-ssid').controller!.text, 'node-ap');
      expect(find.text('上次讀到：old-ap'), findsNothing);
    });

    for (final (what, memo) in [('no memo', null), ('an empty name in the memo', view(ap: ''))]) {
      testWidgets('W6: $what -> 「讀取中…」, then 「讀不到」 as before', (t) async {
        final slow = Completer<void>();
        final f = await wifi(t, memo: memo, slow: slow);
        expect(find.text('讀取中…'), findsOneWidget);
        f.loginEnd = LoginForEnd.notFound;
        slow.complete();
        await settle(t, f);
        expect(find.text('讀不到'), findsOneWidget);
        expect(find.textContaining('上次讀到'), findsNothing);
      });
    }

    group('W4: the memo after a set', () {
      Future<Fx> sent(WidgetTester t, void Function(Fx f) before) async {
        final f = await wifi(t);
        await settle(t, f);
        expect(f.d.memo[id]!.apSsid, 'node-ap');
        await t.enterText(find.byKey(const Key('wifi-ssid')), 'new-ap');
        await t.enterText(find.byKey(const Key('wifi-pass')), secret);
        await t.pump();
        before(f);
        await t.tap(find.widgetWithText(FilledButton, '送出'));
        await settle(t, f);
        return f;
      }

      testWidgets('a confirmed set -> put (the answer read back)', (t) async {
        // another value in the memo first: the set's answer (P4Session: node-ap) must replace it
        final f = await sent(t, (f) => f.d.memo.put(id, view(ap: 'x')));
        expect(find.textContaining('已更新'), findsOneWidget);
        expect(f.d.memo[id]!.apSsid, 'node-ap');
      });
      testWidgets('a failed login -> kept', (t) async {
        final f = await sent(t, (f) => f.loginEnd = LoginForEnd.notFound);
        expect(f.d.memo[id]!.apSsid, 'node-ap');
      });
      testWidgets('the page refuses (notSent) -> kept', (t) async {
        final slow = Completer<void>();
        final f = await sent(t, (f) => f.slowLogin = slow);
        field(t, 'wifi-pass').controller!.text = 'short'; // changed under the login: the page's own check refuses
        slow.complete();
        await settle(t, f);
        expect(find.textContaining('沒有送出'), findsOneWidget);
        expect(f.d.memo[id]!.apSsid, 'node-ap');
      });
      testWidgets('the answer lost -> gone', (t) async {
        final f = await sent(t, (f) => f.rigs[1].radio.silent = true);
        f.rigs[1].radio.drop();
        await settle(t, f);
        expect(find.textContaining('結果不明'), findsOneWidget);
        expect(f.d.memo[id], isNull);
      });
    });

    /// The country page, a fresh read of a node not in a network, [memo] put first.
    Future<Fx> country(WidgetTester t, {SettingsView? memo, Completer<void>? slow, LoginForEnd end = LoginForEnd.ok}) async {
      final f = Fx(rust)
        ..slowLogin = slow
        ..loginEnd = end;
      if (memo != null) f.d.memo.put(id, memo);
      (f.rigs[0].session as P4Session).now = view(ap: 'node-ap', cc: 'TW'); // the page's read: a node set to TW
      final a = app();
      a.link.core.states[id]!
        ..kind = Kind.read
        ..view = 'yellow'
        ..readAt = a.link.now()
        ..extra = sv('yellow', nodeState: 1)
        ..last = Concl.read;
      await t.pumpWidget(host(CountryPage(app: a, ui: UiState(MemStore()), id: id, deps: f.d)));
      await t.pump();
      return f;
    }

    String now(WidgetTester t) => t.widget<BatRow>(find.byKey(const Key('country-now'))).right!;

    testWidgets('W3: the country from the memo while the read runs, through the menu\'s names', (t) async {
      final slow = Completer<void>();
      final f = await country(t, memo: view(), slow: slow);
      expect(now(t), '美國 US（台灣使用這個頻段）（確認中…）');
      slow.complete();
      await settle(t, f);
      expect(now(t), 'TW（不在可選清單）', reason: 'the read value (P4Session answers TW)');
      expect(f.d.memo[id]!.country, 'TW');
    });

    testWidgets('W3: a memo, a failed read, not in a network -> 「上次讀到」; the menu disabled, nothing checked', (t) async {
      final f = await country(t, memo: view(), end: LoginForEnd.notFound);
      await settle(t, f);
      expect(now(t), '上次讀到：美國 US（台灣使用這個頻段）');
      expect(t.widget<BatRow>(find.byKey(const Key('country-US'))).enabled, isFalse);
      expect(t.widget<BatRow>(find.byKey(const Key('country-US'))).icon, Icons.radio_button_unchecked);
      expect(find.textContaining('先讀到目前的國家。'), findsOneWidget);
    });

    testWidgets('W4: a country set whose answer is lost -> gone', (t) async {
      final f = await country(t);
      await settle(t, f);
      expect(f.d.memo[id]!.country, 'TW');
      f.rigs[1].radio.silent = true;
      await t.tap(find.byKey(const Key('country-US')));
      await t.pumpAndSettle();
      await t.tap(find.widgetWithText(FilledButton, '改'));
      await settle(t, f);
      f.rigs[1].radio.drop();
      await settle(t, f);
      expect(find.textContaining('結果不明'), findsOneWidget);
      expect(f.d.memo[id], isNull);
    });

    testWidgets('W4: a confirmed country set -> put', (t) async {
      final f = await country(t);
      await settle(t, f);
      expect(f.d.memo[id]!.country, 'TW');
      (f.rigs[1].session as P4Session).now = view();
      await t.tap(find.byKey(const Key('country-US')));
      await t.pumpAndSettle();
      await t.tap(find.widgetWithText(FilledButton, '改'));
      await settle(t, f);
      expect(find.text('已更新。'), findsOneWidget);
      expect(f.d.memo[id]!.country, 'US');
    });
  });

  // #255 radio owner design v3 §10b (trace T9, the phone Wi-Fi row): a node that applies the change in place answers
  // with neither a reboot nor the settings. The page waits on the node's own report (status key 10) in the same
  // session, then shows the name READ BACK from the node. No 「已更新」, no 「重新讀取」, no second reminder.
  group('#255 in place', () {
    const live = SettingsView(read: false, name: '', country: '', channel: -1, bwMhz: -1, rebootS: -1, applyS: 483, downS: 150, apSsid: '');
    const after = SettingsView(read: true, name: 'BCM2711-6c89', country: 'US', channel: 42, bwMhz: 2, rebootS: -1, applyS: -1, downS: -1, apSsid: 'new-ap');
    setUp(() => applyPollEvery = const Duration(milliseconds: 50));
    tearDown(() => applyPollEvery = const Duration(seconds: 2));

    Future<(Fx, P4Session)> sendWifi(WidgetTester t, List<String> states, {int logins = 2, SettingsView answer = live}) async {
      final f = await openWifi(t, logins: logins);
      final s = f.rigs[1].session as P4Session;
      s.setView = answer;
      s.now = after;
      s.applyStates = states;
      await t.enterText(find.byKey(const Key('wifi-ssid')), 'new-ap');
      await t.enterText(find.byKey(const Key('wifi-pass')), secret);
      await t.pump();
      await t.tap(find.widgetWithText(FilledButton, '送出'));
      return (f, s);
    }

    BatRow row(WidgetTester t) => t.widget<BatRow>(find.widgetWithText(BatRow, '目前的名稱'));

    testWidgets('the row keeps the old name and spins while the node applies, then shows the name read back', (t) async {
      final (f, s) = await sendWifi(t, ['pending', 'pending', 'pending', 'pending', 'pending', 'pending', 'pending', 'pending']);
      await settle(t, f);
      expect(row(t).busy, isTrue, reason: 'still pending: the row spins');
      expect(row(t).right, 'node-ap', reason: 'the old value stays; the sent one is not shown as current');
      expect(find.byKey(const Key('wifi-line')), findsNothing, reason: 'no sentence while applying');
      expect(sendEnabled(t), isFalse);
      s.applyStates = ['ok'];
      await settle(t, f);
      expect(row(t).busy, isFalse);
      expect(row(t).right, 'new-ap', reason: 'the value the node answered after the apply');
      expect(find.textContaining('已更新'), findsNothing);
      expect(find.textContaining('重新讀取'), findsNothing);
      expect(find.textContaining('手機請用新的名稱'), findsNothing);
      expect(s.asked.first, 'settings/set ap new-ap');
      expect(s.asked.last, 'settings/get', reason: 'read back after the node said ok');
      expect(s.asked.where((a) => a == 'settings/get').length, 1, reason: 'not before');
      expect(f.d.memo[id]!.apSsid, 'new-ap');
      expect(f.reg.current, isNull, reason: 'the lease is given back');
    });

    // #255 §10b / §8 (checklist 「套用退回重開時的倒數與鎖定」): what the app waits for is recorded in UiState, so the
    // other pages close the node's reset / removal and, for a reboot, count down.
    //   in place: closed, NO countdown; the result ends it.
    //   the link goes while the node applies: it is on its fallback reboot -> the countdown, at most key 6 (150 s).
    //   stuck, or nothing within the limit: overdue.
    // Negative controls: `ui: widget.ui` removed from WifiPage's call -> all four FAIL.
    testWidgets('in place: the node is closed for the others, no countdown; the result ends it', (t) async {
      final (f, s) = await sendWifi(t, ['pending', 'pending', 'pending', 'pending', 'pending', 'pending', 'pending', 'pending']);
      await settle(t, f);
      expect(pageUi.busyLeft(id), inInclusiveRange(470, 483));
      expect(pageUi.downLeft(id), 0);
      expect(find.byKey(const Key('away-line')), findsNothing, reason: 'an apply in place has no countdown');
      s.applyStates = ['ok'];
      await settle(t, f);
      expect(row(t).right, 'new-ap');
      expect((pageUi.busyLeft(id), pageUi.overdue(id)), (0, false));
    });

    testWidgets('the link goes while the node applies: the countdown of its fallback reboot, then the value read back', (t) async {
      final (f, _) = await sendWifi(t, ['pending', 'pending', 'pending', 'pending', 'pending', 'pending', 'pending', 'pending'], logins: 3);
      await settle(t, f);
      expect(find.byKey(const Key('away-line')), findsNothing);
      f.loginEnd = LoginForEnd.notFound; // the node is away
      f.rigs[1].radio.drop();
      await settle(t, f);
      await t.pump(const Duration(seconds: 1));
      expect(pageUi.downLeft(id), inInclusiveRange(130, 150), reason: 'key 6, not the whole wait of 483 s');
      expect(pageUi.busyLeft(id), inInclusiveRange(460, 483), reason: 'the node stays closed for the apply\'s own limit');
      expect(find.textContaining(RegExp(r'^重開中，約 1[345]\d 秒後回來$')), findsOneWidget);
      expect(row(t).busy, isTrue);
      expect(row(t).right, 'node-ap', reason: 'the old value stays');
      // it is back
      (f.rigs[2].session as P4Session)
        ..now = after
        ..applyStates = ['ok'];
      f.loginEnd = LoginForEnd.ok;
      await settle(t, f);
      await settle(t, f);
      expect(row(t).right, 'new-ap');
      expect(row(t).busy, isFalse);
      expect(find.byKey(const Key('away-line')), findsNothing);
      expect((pageUi.busyLeft(id), pageUi.overdue(id)), (0, false));
    });

    testWidgets('S5′: the node is overdue for the other pages', (t) async {
      final (f, _) = await sendWifi(t, ['pending', 'stuck']);
      await settle(t, f);
      expect(find.text(stuckLine), findsOneWidget);
      expect((pageUi.busyLeft(id), pageUi.overdue(id)), (0, true));
    });

    testWidgets('no result within the limit: the node is overdue for the other pages', (t) async {
      final (g, _) = await sendWifi(t, ['pending'],
          answer: const SettingsView(read: false, name: '', country: '', channel: -1, bwMhz: -1, rebootS: -1, applyS: 0, downS: 0, apSsid: ''));
      await settle(t, g);
      expect((pageUi.busyLeft(id), pageUi.overdue(id)), (0, true));
    });

    testWidgets('S5′ (failed(reboot)): one line, the old name stays', (t) async {
      final (f, _) = await sendWifi(t, ['pending', 'stuck']);
      await settle(t, f);
      expect(find.text(stuckLine), findsOneWidget);
      expect(row(t).busy, isFalse);
      expect(row(t).right, 'node-ap');
      expect(find.textContaining('移除'), findsNothing, reason: 'never guide the owner to remove a node they still own');
    });

    // §10b: the node answers E_BUSY because it is applying another change (status key 10 pending): no sentence, the
    // row spins, and when the node is done the row shows what the node has. Nothing is sent a second time.
    // Negative control: the [SET_BUSY] branch of setAndReadBack removed -> the first FAILS (the busy line is shown).
    testWidgets('busy while the node applies another change: no sentence, the row spins, then the read value', (t) async {
      final f = await openWifi(t);
      final s = f.rigs[1].session as P4Session;
      s.setAnswer = 'busy';
      s.now = after;
      s.applyStates = ['pending', 'pending', 'pending', 'pending', 'pending', 'pending', 'pending', 'pending'];
      await t.enterText(find.byKey(const Key('wifi-ssid')), 'mine');
      await t.enterText(find.byKey(const Key('wifi-pass')), secret);
      await t.pump();
      await t.tap(find.widgetWithText(FilledButton, '送出'));
      await settle(t, f);
      expect(row(t).busy, isTrue);
      expect(find.byKey(const Key('wifi-line')), findsNothing);
      expect(find.textContaining('忙碌'), findsNothing);
      s.applyStates = ['ok'];
      await settle(t, f);
      expect(row(t).busy, isFalse);
      expect(row(t).right, 'new-ap', reason: 'what the node has now, not what this page sent');
      expect(find.textContaining('忙碌'), findsNothing);
      expect(s.asked.where((a) => a.startsWith('settings/set')).length, 1, reason: 'never sent again by itself');
    });

    testWidgets('busy for another reason (nothing pending): the node line as before', (t) async {
      final f = await openWifi(t);
      final s = f.rigs[1].session as P4Session;
      s.setAnswer = 'busy';
      s.applyStates = [''];
      await t.enterText(find.byKey(const Key('wifi-ssid')), 'mine');
      await t.enterText(find.byKey(const Key('wifi-pass')), secret);
      await t.pump();
      await t.tap(find.widgetWithText(FilledButton, '送出'));
      await settle(t, f);
      expect(row(t).busy, isFalse);
      expect(find.textContaining('節點忙碌'), findsOneWidget);
    });

    testWidgets('no result within the limit the node gave: the same line', (t) async {
      final (f, s) = await sendWifi(t, ['pending'],
          answer: const SettingsView(read: false, name: '', country: '', channel: -1, bwMhz: -1, rebootS: -1, applyS: 0, downS: 0, apSsid: ''));
      await settle(t, f);
      expect(find.text(stuckLine), findsOneWidget);
      expect(row(t).busy, isFalse);
      expect(s.asked, ['settings/set ap new-ap'], reason: 'nothing is read as a result');
    });
  });
}
