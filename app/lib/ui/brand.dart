// #587 (docs/design/larchway-app-rebrand.md §3): the Larchway mark, a low-poly larch. This vertex table is the only
// source of the shape: LarchMark paints it, and app/tool/gen_launcher_icon.dart writes the launcher vector from it
// (test/brand_icon_test.dart checks the two agree and that the launcher shape stays inside the 66 dp safe zone).

import 'package:flutter/foundation.dart' show LicenseEntryWithLineBreaks, LicenseRegistry;
import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show rootBundle;

/// The name the user sees (R1). Not a protocol or storage identifier: those keep their names (design §0).
const appName = 'Larchway';

/// Spoken label of the mark (R2).
const markLabel = 'Larchway 標誌';

/// The 108 × 108 canvas of an adaptive icon; the mark is drawn in it.
const markCanvas = 108.0;

/// Background of the mark and of the launcher icon.
const markBackground = Color(0xFFF3F7EA);

/// Vertices (design §3).
const Map<String, Offset> markVertices = {
  'A': Offset(54, 20),
  'L1': Offset(42, 38),
  'C1': Offset(55, 41),
  'R1': Offset(66, 38),
  'L2': Offset(35, 56),
  'C2': Offset(54, 59),
  'R2': Offset(74, 56),
  'L3': Offset(28, 74),
  'C3': Offset(55, 77),
  'R3': Offset(81, 74),
};

/// The trunk: left, top, width, height, corner radius.
const markTrunk = (x: 51.5, y: 74.0, w: 5.0, h: 14.0, r: 1.0);
const markTrunkColor = Color(0xFF9A7650);

/// The faces, lit from the left: three vertex names and a fill.
const List<(List<String>, Color)> markFaces = [
  (['A', 'L1', 'C1'], Color(0xFFC3E08A)),
  (['A', 'C1', 'R1'], Color(0xFF6FA044)),
  (['L1', 'L2', 'C2'], Color(0xFF9CC762)),
  (['L1', 'C2', 'C1'], Color(0xFFB0D474)),
  (['C1', 'C2', 'R2'], Color(0xFF4E7D31)),
  (['C1', 'R2', 'R1'], Color(0xFF5E8F3A)),
  (['L2', 'L3', 'C3'], Color(0xFF88B852)),
  (['L2', 'C3', 'C2'], Color(0xFF9CC762)),
  (['C2', 'C3', 'R3'], Color(0xFF416B2A)),
  (['C2', 'R3', 'R2'], Color(0xFF4E7D31)),
];

/// The mesh lines: polylines through vertex names.
const List<List<String>> markLines = [
  ['A', 'L1', 'L2', 'L3', 'C3', 'R3', 'R2', 'R1', 'A'],
  ['L1', 'C1', 'R1'],
  ['L2', 'C2', 'R2'],
  ['A', 'C1', 'C2', 'C3'],
  ['L1', 'C2'],
  ['R1', 'C2'],
  ['L2', 'C3'],
  ['R2', 'C3'],
];
const markLineColor = Color(0xFF3D6B2C);
const markLineWidth = 1.3;

/// The nodes on the mesh, and the top node.
const markNodes = ['L1', 'R1', 'L2', 'R2', 'L3', 'R3', 'C2', 'C1'];
const markNodeRadius = 3.2;
const markNodeColor = Color(0xFF3D6B2C);
const markApex = 'A';
const markApexRadius = 5.0;
const markApexColor = Color(0xFFF0B83A);

/// The launcher foreground is scaled about the centre so the whole mark sits in the 66 dp safe zone (design §3).
const launcherScale = 0.80;

/// #587 R4: the repo's LICENSE, copied to assets/legal/LICENSE (Flutter assets cannot reach ../LICENSE;
/// test/brand_license_test.dart keeps the two the same).
const licenseAsset = 'assets/legal/LICENSE';

/// The copyright line on the about page: the same as LICENSE line 3 (checked by the same test).
const copyrightLine = 'Copyright (c) 2026 The Larchway Authors';

/// Adds the app's own licence to the licence page, next to the third-party ones Flutter collects.
void registerOwnLicense() {
  LicenseRegistry.addLicense(() async* {
    yield LicenseEntryWithLineBreaks([appName], await rootBundle.loadString(licenseAsset));
  });
}

/// The mark in a rounded square (in-app use: splash, home bar, first use, about).
class LarchMark extends StatelessWidget {
  const LarchMark({super.key, required this.size});

  final double size;

  @override
  Widget build(BuildContext context) => Semantics(
        label: markLabel,
        image: true,
        child: ClipRRect(
          borderRadius: BorderRadius.circular(size * 0.26),
          child: SizedBox.square(dimension: size, child: const CustomPaint(painter: _MarkPainter())),
        ),
      );
}

class _MarkPainter extends CustomPainter {
  const _MarkPainter();

  @override
  void paint(Canvas canvas, Size size) {
    canvas.scale(size.width / markCanvas, size.height / markCanvas);
    canvas.drawRect(const Rect.fromLTWH(0, 0, markCanvas, markCanvas), Paint()..color = markBackground);
    canvas.drawRRect(
        RRect.fromRectAndRadius(Rect.fromLTWH(markTrunk.x, markTrunk.y, markTrunk.w, markTrunk.h),
            Radius.circular(markTrunk.r)),
        Paint()..color = markTrunkColor);
    for (final (names, color) in markFaces) {
      final p = Path()..addPolygon([for (final n in names) markVertices[n]!], true);
      canvas.drawPath(p, Paint()..color = color);
    }
    final line = Paint()
      ..color = markLineColor
      ..strokeWidth = markLineWidth
      ..style = PaintingStyle.stroke
      ..strokeJoin = StrokeJoin.round;
    for (final names in markLines) {
      canvas.drawPath(Path()..addPolygon([for (final n in names) markVertices[n]!], false), line);
    }
    for (final n in markNodes) {
      canvas.drawCircle(markVertices[n]!, markNodeRadius, Paint()..color = markNodeColor);
    }
    canvas.drawCircle(markVertices[markApex]!, markApexRadius, Paint()..color = markApexColor);
  }

  @override
  bool shouldRepaint(_MarkPainter oldDelegate) => false;
}
