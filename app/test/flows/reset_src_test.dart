// #255 owner reset: the Dart side repeats three of Rust's values (the console's unclear line must exist before any
// Rust step does). This holds them equal to the source they repeat: rust/batman-proto/src/flow.rs.
import 'dart:io';

import 'package:batman_app/src/flows/owner_console.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  final src = File('rust/batman-proto/src/flow.rs').readAsStringSync();

  test('the 「不確定」 line is flow::Reset::NoReply\'s text', () {
    expect(src, contains('Reset::NoReply => "$resetUnclearLine".into()'));
  });

  test('the done line is flow::RESET_DONE', () {
    expect(src, contains('pub const RESET_DONE: &str = "$resetDoneLine";'));
  });

  test('the two search lengths are Rust\'s', () {
    expect(src, contains('pub const RESET_DOWN_DEFAULT_S: u64 = ${resetDownDefault.inSeconds};'));
    expect(src, contains('pub const RESET_PROBE_SHORT_S: u64 = ${resetRecheck.inSeconds};'));
  });
}
