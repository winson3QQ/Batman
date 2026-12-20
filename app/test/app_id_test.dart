// #587 T5 (design §11, R6): the applicationId and its suffixes are the decided ones, and the names that must NOT move
// with it (namespace / Kotlin package, the Keystore alias prefix) stay. Changing any of them loses the phone's keys.
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

void main() {
  final g = File('android/app/build.gradle.kts').readAsStringSync();

  test('T5 applicationId app.larchway.mesh with the dev / dev2 suffixes', () {
    expect(RegExp(r'^\s*applicationId = "([^"]+)"', multiLine: true).allMatches(g).map((m) => m[1]).toList(),
        ['app.larchway.mesh']);
    expect(RegExp(r'applicationIdSuffix = "([^"]+)"').allMatches(g).map((m) => m[1]).toList(), ['.dev', '.dev2']);
  });

  test('T5 namespace and the Keystore alias prefix stay', () {
    expect(RegExp(r'namespace = "([^"]+)"').firstMatch(g)?[1], 'dev.batman.batman_app');
    final keys = File('android/app/src/main/kotlin/dev/batman/batman_app/keystore/Keys.kt').readAsStringSync();
    expect(keys, contains('class Keys(private val prefix: String = "batman")'));
  });

  test('T6 (static half) field has no signingConfig, dev / dev2 use the debug key, the release type sets none', () {
    String block(String name) {
      final i = g.indexOf('create("$name") {');
      expect(i, greaterThanOrEqualTo(0), reason: name);
      return g.substring(i, g.indexOf('\n        }', i));
    }

    expect(block('dev'), contains('signingConfig = signingConfigs.getByName("debug")'));
    expect(block('dev2'), contains('signingConfig = signingConfigs.getByName("debug")'));
    expect(block('field'), isNot(contains('signingConfig =')));
    expect(g, isNot(contains('buildTypes {')), reason: 'a release build type signingConfig would override the flavors');
    for (final s in ['storeFile', 'storePassword', 'keyPassword', '.jks', '.keystore']) {
      expect(g, isNot(contains(s)), reason: 'no keystore path or password in the repo (#587 §1)');
    }
    expect(g, contains('class UnsignedGate'));
  });
}
