// #587 (design §3): writes the launcher's adaptive-icon foreground and monochrome layers from the vertex table in
// lib/ui/brand.dart, the shape's only source. test/brand_icon_test.dart compares the result with the committed files;
// to write them after changing the table: UPDATE_LAUNCHER_ICON=1 flutter test test/brand_icon_test.dart
import 'dart:ui' show Color, Offset;

import 'package:batman_app/ui/brand.dart';

String _n(double v) {
  final s = v.toStringAsFixed(2);
  return s.contains('.') ? s.replaceFirst(RegExp(r'0+$'), '').replaceFirst(RegExp(r'\.$'), '') : s;
}

String _c(Color c) => '#${c.toARGB32().toRadixString(16).padLeft(8, '0').toUpperCase()}';

String _poly(List<String> names, {required bool close}) {
  final pts = [for (final n in names) markVertices[n]!];
  final b = StringBuffer('M${_n(pts.first.dx)},${_n(pts.first.dy)}');
  for (final p in pts.skip(1)) {
    b.write(' L${_n(p.dx)},${_n(p.dy)}');
  }
  if (close) b.write(' Z');
  return b.toString();
}

String _circle(Offset c, double r) =>
    'M${_n(c.dx - r)},${_n(c.dy)} a${_n(r)},${_n(r)} 0 1,0 ${_n(2 * r)},0 a${_n(r)},${_n(r)} 0 1,0 ${_n(-2 * r)},0';

String _trunk() {
  final t = markTrunk;
  final x0 = t.x, y0 = t.y, x1 = t.x + t.w, y1 = t.y + t.h, r = t.r;
  return 'M${_n(x0 + r)},${_n(y0)} L${_n(x1 - r)},${_n(y0)} A${_n(r)},${_n(r)} 0 0,1 ${_n(x1)},${_n(y0 + r)} '
      'L${_n(x1)},${_n(y1 - r)} A${_n(r)},${_n(r)} 0 0,1 ${_n(x1 - r)},${_n(y1)} L${_n(x0 + r)},${_n(y1)} '
      'A${_n(r)},${_n(r)} 0 0,1 ${_n(x0)},${_n(y1 - r)} L${_n(x0)},${_n(y0 + r)} A${_n(r)},${_n(r)} 0 0,1 ${_n(x0 + r)},${_n(y0)} Z';
}

String _wrap(String comment, String body) => '''<?xml version="1.0" encoding="utf-8"?>
<!-- $comment
     Generated from lib/ui/brand.dart by test/support/launcher_vector.dart; do not edit by hand (#587). -->
<vector xmlns:android="http://schemas.android.com/apk/res/android"
    android:width="108dp"
    android:height="108dp"
    android:viewportWidth="108"
    android:viewportHeight="108">
    <group
        android:pivotX="54"
        android:pivotY="54"
        android:scaleX="${_n(launcherScale)}"
        android:scaleY="${_n(launcherScale)}">
$body    </group>
</vector>
''';

String _path(String d, {String? fill, String? stroke, double? width}) {
  final b = StringBuffer('        <path\n');
  if (fill != null) b.write('            android:fillColor="$fill"\n');
  if (stroke != null) {
    b.write('            android:strokeColor="$stroke"\n');
    b.write('            android:strokeWidth="${_n(width!)}"\n');
    b.write('            android:strokeLineJoin="round"\n');
  }
  b.write('            android:pathData="$d" />\n');
  return b.toString();
}

/// res/drawable/ic_launcher_foreground.xml
String foregroundXml() {
  final b = StringBuffer();
  b.write(_path(_trunk(), fill: _c(markTrunkColor)));
  for (final (names, color) in markFaces) {
    b.write(_path(_poly(names, close: true), fill: _c(color)));
  }
  for (final names in markLines) {
    b.write(_path(_poly(names, close: false), stroke: _c(markLineColor), width: markLineWidth));
  }
  for (final n in markNodes) {
    b.write(_path(_circle(markVertices[n]!, markNodeRadius), fill: _c(markNodeColor)));
  }
  b.write(_path(_circle(markVertices[markApex]!, markApexRadius), fill: _c(markApexColor)));
  return _wrap('#587: the Larchway mark, launcher foreground (66 dp safe zone, design §3).', b.toString());
}

/// res/drawable/ic_launcher_monochrome.xml (Android 13+ themed icons): the silhouette in one colour.
String monochromeXml() {
  final b = StringBuffer();
  b.write(_path(_trunk(), fill: '#FFFFFFFF'));
  for (final (names, _) in markFaces) {
    b.write(_path(_poly(names, close: true), fill: '#FFFFFFFF'));
  }
  b.write(_path(_circle(markVertices[markApex]!, markApexRadius), fill: '#FFFFFFFF'));
  return _wrap('#587: the Larchway mark, monochrome layer for themed icons.', b.toString());
}
