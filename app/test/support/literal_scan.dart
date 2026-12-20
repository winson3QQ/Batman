// #587 T1 (design §11): the string literals of a Dart or Kotlin source, for the brand scan. Not a full lexer: it knows
// comments, the string forms of both languages (single, double, triple, raw), Kotlin char literals, and `${…}`
// interpolation (scanned again, so a literal inside it is found). A single-line literal that reaches the end of its
// line, or any literal or comment that reaches the end of the file, is an error: a scanner that lost its place must
// fail, not pass (design §11 "fail-closed").

enum Lang { dart, kotlin }

class Literal {
  Literal(this.line, this.text);
  final int line; // 1-based
  final String text;
  @override
  String toString() => '$line: $text';
}

class ScanError implements Exception {
  ScanError(this.message);
  final String message;
  @override
  String toString() => 'ScanError: $message';
}

List<Literal> literals(String src, Lang lang) {
  final out = <Literal>[];
  _Scanner(src, lang, out).code(stopAtBrace: false);
  return out;
}

class _Scanner {
  _Scanner(this.s, this.lang, this.out);
  final String s;
  final Lang lang;
  final List<Literal> out;
  int i = 0;

  int get line => '\n'.allMatches(s.substring(0, i)).length + 1;
  bool at(String t) => s.startsWith(t, i);

  /// Code until the end (or, inside `${`, until its closing brace).
  void code({required bool stopAtBrace}) {
    var depth = 0;
    while (i < s.length) {
      if (at('//')) {
        final e = s.indexOf('\n', i);
        i = e < 0 ? s.length : e + 1;
      } else if (at('/*')) {
        _blockComment();
      } else if (stopAtBrace && s[i] == '}' && depth == 0) {
        i++;
        return;
      } else if (s[i] == '{') {
        depth++;
        i++;
      } else if (s[i] == '}') {
        depth--;
        i++;
      } else if (lang == Lang.dart && (at("r'") || at('r"')) && (i == 0 || !_ident(s[i - 1]))) {
        i++;
        _string(raw: true);
      } else if (s[i] == '"' || (s[i] == "'" && lang == Lang.dart)) {
        _string(raw: false);
      } else if (s[i] == "'" && lang == Lang.kotlin) {
        _kotlinChar();
      } else {
        i++;
      }
    }
    if (stopAtBrace) throw ScanError('`\${` not closed (from line $line)');
  }

  void _blockComment() {
    final start = line;
    var depth = 0;
    while (i < s.length) {
      if (at('/*')) {
        depth++;
        i += 2;
      } else if (at('*/')) {
        depth--;
        i += 2;
        if (depth == 0) return;
      } else {
        i++;
      }
    }
    throw ScanError('comment from line $start not closed');
  }

  void _kotlinChar() {
    final start = line;
    i++; // '
    if (at('\\u')) {
      i += 6;
    } else {
      if (at('\\')) i++;
      i++;
    }
    if (i >= s.length || s[i] != "'") throw ScanError("char literal at line $start not closed");
    i++;
  }

  void _string({required bool raw}) {
    final q = s[i];
    final triple = at(q * 3);
    final start = line;
    i += triple ? 3 : 1;
    final b = StringBuffer();
    while (true) {
      if (i >= s.length) throw ScanError('string from line $start not closed');
      if (triple ? at(q * 3) : s[i] == q) {
        i += triple ? 3 : 1;
        out.add(Literal(start, b.toString()));
        return;
      }
      final c = s[i];
      if (!triple && c == '\n') throw ScanError('string at line $start reaches the end of its line');
      if (!raw && c == '\\' && !(lang == Lang.kotlin && triple)) {
        b.write(s.substring(i, i + 2));
        i += 2;
      } else if (!raw && c == r'$' && i + 1 < s.length && s[i + 1] == '{') {
        i += 2;
        code(stopAtBrace: true); // literals inside the interpolation are found too
        b.write(r'${…}');
      } else {
        b.write(c);
        i++;
      }
    }
  }

  static bool _ident(String c) => RegExp(r'[A-Za-z0-9_]').hasMatch(c);
}
