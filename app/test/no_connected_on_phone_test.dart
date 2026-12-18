// #587 T7 (design §1, §11): no run instruction in the app tree tells anyone to run a command that uninstalls the app
// on a phone (and with it the owner keys and records): gradle connected*AndroidTest, flutter run / install / drive,
// flutter test -d, adb uninstall, pm clear. Lines that say NOT to (never / 不要 / 禁止) are allowed.
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

final _bad = [
  RegExp(r'connected[A-Za-z]*AndroidTest'),
  RegExp(r'flutter (run|install|drive)\b'),
  RegExp(r'flutter test\b.*\s-d\s'),
  RegExp(r'adb\b.*\buninstall\b'),
  RegExp(r'\bpm clear\b'),
];
final _saysNot = RegExp(r'\bnever\b|\bNever\b|\bnot\b|不要|禁止|uninstall(s|ed)? (apps|the app)');

List<String> offending(String text) {
  final out = <String>[];
  final lines = text.split('\n');
  for (var n = 0; n < lines.length; n++) {
    final l = lines[n];
    if (_bad.any((r) => r.hasMatch(l)) && !_saysNot.hasMatch(l)) out.add('${n + 1}: ${l.trim()}');
  }
  return out;
}

List<String> _tracked(List<String> paths) {
  final r = Process.runSync('git', ['ls-files', '-z', ...paths]);
  if (r.exitCode != 0) throw StateError('git ls-files: ${r.stderr}');
  return (r.stdout as String).split('\x00').where((f) => f.isNotEmpty).toList();
}

void main() {
  test('T7 no app-removing command against a phone in the app tree instructions', () {
    final files = [
      ..._tracked(['android/app/src/androidTest', 'device_check', 'tools']),
      ..._tracked(['.']).where((f) => f.endsWith('.md')),
    ];
    expect(files.any((f) => f.endsWith('SwCleartextTest.kt')), isTrue, reason: 'the scan must reach the androidTest sources');
    final hits = <String>[];
    for (final f in files) {
      String t;
      try {
        t = File(f).readAsStringSync();
      } on FileSystemException {
        continue;
      }
      hits.addAll(offending(t).map((h) => '$f:$h'));
    }
    expect(hits, isEmpty);
  });

  test('T7 negative controls: each forbidden command is caught; a "never" line is not', () {
    expect(offending(' *   ./gradlew :app:connectedDevDebugAndroidTest -P…'), hasLength(1));
    expect(offending('//   flutter run -d RFCN30HMRAR'), hasLength(1));
    expect(offending('flutter install'), hasLength(1));
    expect(offending('flutter drive --target=x'), hasLength(1));
    expect(offending('flutter test -d RFCN30HMRAR integration_test'), hasLength(1));
    expect(offending('adb -s x uninstall app.larchway.mesh.dev'), hasLength(1));
    expect(offending('adb shell pm clear app.larchway.mesh.dev'), hasLength(1));
    expect(offending(' * Never with gradle connected* tasks or flutter run on a phone'), isEmpty);
  });
}
