// #587 T4 (design §3, §11): the launcher vectors are generated from the vertex table in lib/ui/brand.dart, and the
// launcher shape stays inside the adaptive icon's 66 dp safe zone (radius 33 about the centre of the 108 canvas).
import 'dart:io';
import 'dart:math' as math;

import 'package:batman_app/ui/brand.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/launcher_vector.dart';

const _fg = 'android/app/src/main/res/drawable/ic_launcher_foreground.xml';
const _mono = 'android/app/src/main/res/drawable/ic_launcher_monochrome.xml';

/// The farthest any drawn point gets from the centre, in canvas units after scaling: node and apex discs by their
/// radius, mesh lines by half their width (round joins), the trunk by its corners.
double maxLauncherRadius({double scale = launcherScale, Map<String, Offset>? vertices}) {
  final v = vertices ?? markVertices;
  const c = Offset(markCanvas / 2, markCanvas / 2);
  double d(Offset p) => (p - c).distance;
  var m = 0.0;
  for (final p in v.values) {
    m = math.max(m, d(p) + markLineWidth / 2);
  }
  for (final n in markNodes) {
    m = math.max(m, d(v[n]!) + markNodeRadius);
  }
  m = math.max(m, d(v[markApex]!) + markApexRadius);
  final t = markTrunk;
  for (final p in [Offset(t.x, t.y + t.h), Offset(t.x + t.w, t.y + t.h)]) {
    m = math.max(m, d(p));
  }
  return m * scale;
}

void main() {
  test('T4 the committed launcher vectors are the ones generated from the vertex table', () {
    if (Platform.environment['UPDATE_LAUNCHER_ICON'] == '1') {
      File(_fg).writeAsStringSync(foregroundXml());
      File(_mono).writeAsStringSync(monochromeXml());
    }
    expect(File(_fg).readAsStringSync(), foregroundXml(), reason: 'regenerate: UPDATE_LAUNCHER_ICON=1 flutter test test/brand_icon_test.dart');
    expect(File(_mono).readAsStringSync(), monochromeXml());
  });

  test('T4 the launcher shape stays inside the 66 dp safe zone', () {
    expect(maxLauncherRadius(), lessThanOrEqualTo(33.0));
  });

  test('T4 negative controls: unscaled, or a vertex moved outward, leaves the safe zone', () {
    expect(maxLauncherRadius(scale: 1.0), greaterThan(33.0));
    final moved = Map<String, Offset>.of(markVertices)..['A'] = const Offset(54, 10);
    expect(maxLauncherRadius(vertices: moved), greaterThan(33.0));
  });

  test('T4 the adaptive icon uses the generated foreground and monochrome layers', () {
    final x = File('android/app/src/main/res/mipmap-anydpi-v26/ic_launcher.xml').readAsStringSync();
    expect(x, contains('@drawable/ic_launcher_foreground'));
    expect(x, contains('<monochrome android:drawable="@drawable/ic_launcher_monochrome"'));
    final bg = File('android/app/src/main/res/values/ic_launcher_colors.xml').readAsStringSync();
    expect(bg, contains('#${markBackground.toARGB32().toRadixString(16).substring(2).toUpperCase()}'));
  });
}
