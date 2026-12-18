// #587 T2 (design §11, R4): the licence page carries the app's own MIT licence, word for word the repo's LICENSE, and
// the about page's copyright line is LICENSE's line 3.
import 'dart:io';

import 'package:batman_app/ui/brand.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('T2 the app copy of LICENSE is the repo LICENSE, byte for byte', () {
    expect(File(licenseAsset).readAsStringSync(), File('../LICENSE').readAsStringSync());
  });

  test('T2 the about page copyright line is LICENSE line 3', () {
    final l = File('../LICENSE').readAsLinesSync();
    expect(l[0], 'MIT License');
    expect(l[2], copyrightLine);
  });

  test('T2 the licence page has a Larchway entry with the MIT text', () async {
    registerOwnLicense();
    final mine = await LicenseRegistry.licenses.where((e) => e.packages.contains(appName)).toList();
    expect(mine, hasLength(1));
    final text = mine.single.paragraphs.map((p) => p.text).join('\n');
    expect(text, contains('MIT License'));
    expect(text, contains(copyrightLine));
  });
}
