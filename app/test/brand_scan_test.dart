// #587 T1 (docs/design/larchway-app-rebrand.md §11): nothing the user can see says "batman", names the former group
// or shows its armband. Two layers:
//   1. the former group's name (Chinese and romanised) and the armband files: every text file git tracks under app/,
//      comments included, line by line, with no allowlist;
//   2. "batman" (any case) in every string literal of lib/ (generated bridge code left out) and of the Android Kotlin
//      sources, and in the Android resources, manifest and gradle resValue lines; protocol, storage and build names
//      are exempt one token at a time (test/brand_scan_exempt.txt). The Rust crates have the same check as a cargo test
//      (rust/batman-proto/tests/brand_scan.rs) over the same exempt file.
// The words searched for are kept as code points, so this file does not match itself.
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

import 'support/literal_scan.dart';

String _w(List<int> cp) => String.fromCharCodes(cp);
final _groupName = _w([26329, 35920]); // the two characters of the former group's name
final _roman = _w([115, 104, 117, 102, 111, 110, 103]); // its romanisation (lower case)
final _badgeFile = _w([98, 97, 100, 103, 101, 46, 119, 101, 98, 112]);
final _badgeRes = _w([105, 99, 95, 98, 97, 100, 103, 101]);

/// Layer 1 on one text: the lines holding a forbidden word.
List<String> layer1(String text) {
  final hits = <String>[];
  final lines = const LineSplitter().convert(text);
  for (var n = 0; n < lines.length; n++) {
    final l = lines[n];
    final low = l.toLowerCase();
    if (l.contains(_groupName) || low.contains(_roman) || l.contains(_badgeFile) || l.contains(_badgeRes)) {
      hits.add('${n + 1}: ${l.trim()}');
    }
  }
  return hits;
}

List<String> exemptTokens() => [
      for (final l in File('test/brand_scan_exempt.txt').readAsLinesSync())
        if (l.trim().isNotEmpty && !l.startsWith('#')) l.trim()
    ];

final _batman = RegExp('batman', caseSensitive: false);

/// A literal with every exempt token deleted.
String strip(String lit, List<String> tokens) {
  var s = lit;
  for (final t in tokens) {
    // a token that ends in a word character must not continue into a longer word (batman-ap is not batman-app);
    // one that ends in a separator (package:batman_app/) is followed by the rest of a path
    final tail = RegExp(r'[A-Za-z0-9_]$').hasMatch(t) ? '(?![A-Za-z0-9_])' : '';
    s = s.replaceAll(RegExp('${RegExp.escape(t)}$tail'), '');
  }
  return s;
}

/// Layer 2 on one source: the literals that still say "batman" after the exempt tokens are deleted.
/// [keysFile]: Keys.kt, whose literal "batman" (the Keystore alias prefix) is exempt as a whole literal.
List<String> layer2(String src, Lang lang, List<String> tokens, {bool keysFile = false}) => [
      for (final l in literals(src, lang))
        if (!(keysFile && l.text == 'batman') && _batman.hasMatch(strip(l.text, tokens))) l.toString()
    ];

List<String> _tracked(String path) {
  final r = Process.runSync('git', ['ls-files', '-z', path]);
  if (r.exitCode != 0) throw StateError('git ls-files $path: ${r.stderr}');
  return (r.stdout as String).split('\x00').where((f) => f.isNotEmpty).toList();
}

String? _text(String f) {
  try {
    return utf8.decode(File(f).readAsBytesSync());
  } on FormatException {
    return null; // binary (an image, a jar): not text
  } on FileSystemException {
    return null; // tracked but deleted in the working tree
  }
}

void main() {
  final tokens = exemptTokens();

  test('T1 layer 1: no trace of the former group or its armband in any text file under app/', () {
    final files = _tracked('.');
    expect(files.length, greaterThan(500), reason: 'an empty or partial scan is a FAIL (git ls-files from app/)');
    final hits = <String>[];
    var texts = 0;
    for (final f in files) {
      final t = _text(f);
      if (t == null) continue;
      texts++;
      for (final h in layer1(t)) {
        hits.add('$f:$h');
      }
    }
    expect(texts, greaterThan(400));
    expect(hits, isEmpty);
  });

  test('T1 layer 2: no "batman" in a user-visible string of lib/ or the Android sources', () {
    final dart = [
      for (final f in _tracked('lib'))
        if (f.endsWith('.dart') && !f.contains('frb_generated')) f
    ];
    final kt = [
      for (final f in _tracked('android/app/src/main/kotlin'))
        if (f.endsWith('.kt')) f
    ];
    // the scan must reach the files whose strings this design changes (design §11)
    expect(dart, containsAll(['lib/main.dart', 'lib/ui/settings_page.dart', 'lib/ui/intro_pages.dart']));
    expect(kt.any((f) => f.endsWith('/MainActivity.kt')), isTrue);
    expect(dart.length + kt.length, greaterThan(80), reason: 'too few files: the file set is wrong'); // 91 on 2026-12-18
    final hits = <String>[];
    for (final f in dart) {
      hits.addAll(layer2(File(f).readAsStringSync(), Lang.dart, tokens).map((h) => '$f:$h'));
    }
    for (final f in kt) {
      hits.addAll(layer2(File(f).readAsStringSync(), Lang.kotlin, tokens, keysFile: f.endsWith('/keystore/Keys.kt'))
          .map((h) => '$f:$h'));
    }
    expect(hits, isEmpty);
  });

  test('T1 layer 2: Android resources, manifest and the gradle app_name say no "batman"', () {
    final res = [
      for (final f in _tracked('android/app/src/main/res'))
        if (f.endsWith('.xml')) f
    ];
    expect(res, isNotEmpty);
    final hits = <String>[];
    for (final f in [...res, 'android/app/src/main/AndroidManifest.xml']) {
      final lines = File(f).readAsLinesSync();
      for (var n = 0; n < lines.length; n++) {
        if (_batman.hasMatch(strip(lines[n], tokens))) hits.add('$f:${n + 1}: ${lines[n].trim()}');
      }
    }
    for (final l in File('android/app/build.gradle.kts').readAsLinesSync().where((l) => l.contains('resValue('))) {
      if (_batman.hasMatch(l)) hits.add('build.gradle.kts: ${l.trim()}');
    }
    expect(hits, isEmpty);
  });

  group('T1 negative controls (each must be caught)', () {
    test('layer 1: the group name in a comment, its romanisation in any case, the armband files', () {
      expect(layer1('// ${_groupName}x'), hasLength(1));
      expect(layer1('<!-- T${_roman.toUpperCase()} -->'), hasLength(1));
      expect(layer1("Image.asset('assets/brand/$_badgeFile')"), hasLength(1));
      expect(layer1('@drawable/$_badgeRes'), hasLength(1));
    });

    test('layer 2: plants in Dart', () {
      expect(layer2("Text('BATMAN')", Lang.dart, tokens), hasLength(1));
      expect(layer2("Text(\n  'Batman')", Lang.dart, tokens), hasLength(1));
      expect(layer2("const n = 'Batman'; Text(n);", Lang.dart, tokens), hasLength(1), reason: 'through a variable');
      expect(layer2("'Batman，使用 batman-adv'", Lang.dart, tokens), hasLength(1), reason: 'tokens are deleted, not lines');
      expect(layer2("'batman-x-v1'", Lang.dart, tokens), hasLength(1), reason: 'not on the list');
      expect(layer2("'batman-app'", Lang.dart, tokens), hasLength(1), reason: 'a token only at a word boundary');
      expect(layer2(r"'${x ?? ''}' + 'Batman'", Lang.dart, tokens), hasLength(1), reason: 'after an interpolation with quotes');
      expect(layer2("r'Batman'", Lang.dart, tokens), hasLength(1));
      expect(layer2("'''\nBatman\n'''", Lang.dart, tokens), hasLength(1));
      expect(layer2(r"'${'Batman'}'", Lang.dart, tokens), hasLength(1), reason: 'inside an interpolation');
    });

    test('layer 2: plants in Kotlin', () {
      expect(layer2('val a = "Batman"', Lang.kotlin, tokens), hasLength(1));
      expect(layer2("val c = '\"'; val a = \"Batman\"", Lang.kotlin, tokens), hasLength(1), reason: 'after a char literal');
      expect(layer2('val a = """\nBatman\n"""', Lang.kotlin, tokens), hasLength(1));
      expect(layer2(r'val a = "${b} Batman"', Lang.kotlin, tokens), hasLength(1));
      expect(layer2('val p = "batman"', Lang.kotlin, tokens), hasLength(1), reason: 'only Keys.kt may say it');
      expect(layer2('val p = "batman"', Lang.kotlin, tokens, keysFile: true), isEmpty);
    });

    test('a scanner that loses its place fails instead of passing', () {
      expect(() => literals("'not closed\nText('Batman')", Lang.dart), throwsA(isA<ScanError>()));
      expect(() => literals('/* not closed', Lang.dart), throwsA(isA<ScanError>()));
      expect(() => literals("'''never closed", Lang.dart), throwsA(isA<ScanError>()));
    });

    test('no false alarm on code that only names the package or a channel', () {
      expect(layer2("import 'package:batman_app/x.dart';", Lang.dart, tokens), isEmpty);
      expect(layer2("const MethodChannel('dev.batman/platform')", Lang.dart, tokens), isEmpty);
      expect(layer2('val l = "batman-netcfg-v1".toByteArray()', Lang.kotlin, tokens), isEmpty);
    });
  });
}
