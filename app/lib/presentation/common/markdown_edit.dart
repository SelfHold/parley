import 'package:flutter/services.dart';

/// A style the formatting bar puts into the composer's Markdown (the core
/// reads it: core/richtext).
enum MdStyle { bold, italic, underline, strike, spoiler, code, link, heading, bullets, numbers, quote, codeBlock }

/// The marks around an inline style.
const _inline = <MdStyle, (String, String)>{
  MdStyle.bold: ('**', '**'),
  MdStyle.italic: ('_', '_'),
  MdStyle.underline: ('<u>', '</u>'),
  MdStyle.strike: ('~~', '~~'),
  MdStyle.spoiler: ('||', '||'),
  MdStyle.code: ('`', '`'),
};

/// The prefix of a line style; numbers count up from 1.
String _prefix(MdStyle s, int i) => switch (s) {
  MdStyle.heading => '# ',
  MdStyle.bullets => '- ',
  MdStyle.numbers => '${i + 1}. ',
  MdStyle.quote => '> ',
  _ => '',
};

final _listMark = RegExp(r'^(- |\d+\. )');
final _numberMark = RegExp(r'^\d+\. ');

/// [v] with [style] applied to its selection, or taken off where the
/// selection already has it. Inline styles wrap the selection (none: the
/// marks go in with the cursor between them); line styles mark every line
/// the selection touches; a code block fences them.
TextEditingValue applyMd(TextEditingValue v, MdStyle style) {
  final sel = v.selection.isValid ? v.selection : TextSelection.collapsed(offset: v.text.length);
  final marks = _inline[style];
  if (marks != null) return _wrap(v.text, sel, marks.$1, marks.$2);
  return switch (style) {
    MdStyle.link => _link(v.text, sel),
    MdStyle.codeBlock => _fence(v.text, sel),
    _ => _lines(v.text, sel, style),
  };
}

TextEditingValue _wrap(String text, TextSelection sel, String open, String close) {
  var start = sel.start, end = sel.end;
  // "**word **" is not bold: the marks hug the words.
  while (start < end && _isSpace(text.codeUnitAt(start))) {
    start++;
  }
  while (end > start && _isSpace(text.codeUnitAt(end - 1))) {
    end--;
  }
  // Already styled around the selection: take the marks off.
  if (start >= open.length && text.startsWith(open, start - open.length) && text.startsWith(close, end)) {
    final out = text.replaceRange(end, end + close.length, '').replaceRange(start - open.length, start, '');
    return TextEditingValue(
      text: out,
      selection: TextSelection(baseOffset: start - open.length, extentOffset: end - open.length),
    );
  }
  final inner = text.substring(start, end);
  if (inner.length >= open.length + close.length && inner.startsWith(open) && inner.endsWith(close)) {
    final bare = inner.substring(open.length, inner.length - close.length);
    return TextEditingValue(
      text: text.replaceRange(start, end, bare),
      selection: TextSelection(baseOffset: start, extentOffset: start + bare.length),
    );
  }
  final out = text.replaceRange(start, end, '$open$inner$close');
  final at = start + open.length;
  return TextEditingValue(
    text: out,
    selection: inner.isEmpty ? TextSelection.collapsed(offset: at) : TextSelection(baseOffset: at, extentOffset: at + inner.length),
  );
}

/// [label](url): a selected address becomes the target, other text the
/// label with "https://" selected for the address.
TextEditingValue _link(String text, TextSelection sel) {
  final inner = text.substring(sel.start, sel.end).trim();
  final isUrl = RegExp(r'^(https?://|mailto:)\S+$').hasMatch(inner);
  if (isUrl) {
    final out = text.replaceRange(sel.start, sel.end, '[]($inner)');
    return TextEditingValue(
      text: out,
      selection: TextSelection.collapsed(offset: sel.start + 1),
    );
  }
  const url = 'https://';
  final out = text.replaceRange(sel.start, sel.end, '[$inner]($url)');
  if (inner.isEmpty) {
    return TextEditingValue(
      text: out,
      selection: TextSelection.collapsed(offset: sel.start + 1),
    );
  }
  final at = sel.start + inner.length + 3;
  return TextEditingValue(
    text: out,
    selection: TextSelection(baseOffset: at, extentOffset: at + url.length),
  );
}

/// The whole lines the selection touches: [start, end) without the last
/// line break.
(int, int) _lineRange(String text, TextSelection sel) {
  final start = sel.start == 0 ? 0 : text.lastIndexOf('\n', sel.start - 1) + 1;
  var end = text.indexOf('\n', sel.end > sel.start && sel.end > 0 && text[sel.end - 1] == '\n' ? sel.end - 1 : sel.end);
  if (end < 0) end = text.length;
  return (start, end);
}

TextEditingValue _lines(String text, TextSelection sel, MdStyle style) {
  final (start, end) = _lineRange(text, sel);
  final lines = text.substring(start, end).split('\n');
  final filled = lines.where((l) => l.trim().isNotEmpty).toList();
  bool has(String l) => switch (style) {
    MdStyle.numbers => _numberMark.hasMatch(l),
    _ => l.startsWith(_prefix(style, 0)),
  };
  final off = filled.isNotEmpty && filled.every(has);
  var n = 0;
  final out = <String>[];
  for (final l in lines) {
    if (filled.isNotEmpty && l.trim().isEmpty) {
      out.add(l); // a blank line between marked ones stays blank
      continue;
    }
    if (off) {
      out.add(style == MdStyle.numbers ? l.replaceFirst(_numberMark, '') : l.substring(_prefix(style, 0).length));
      continue;
    }
    // A list becomes the other kind instead of getting both marks.
    final bare = style == MdStyle.bullets || style == MdStyle.numbers ? l.replaceFirst(_listMark, '') : l;
    out.add('${_prefix(style, n++)}$bare');
  }
  final block = out.join('\n');
  final result = text.replaceRange(start, end, block);
  final selection = sel.isCollapsed && lines.length == 1
      ? TextSelection.collapsed(offset: start + block.length)
      : TextSelection(baseOffset: start, extentOffset: start + block.length);
  return TextEditingValue(text: result, selection: selection);
}

TextEditingValue _fence(String text, TextSelection sel) {
  final (start, end) = _lineRange(text, sel);
  // Fenced already: the fences go.
  final before = start > 0 ? text.lastIndexOf('\n', start - 2) + 1 : -1;
  final after = end < text.length ? text.indexOf('\n', end + 1) : -1;
  if (before >= 0 && text.substring(before, start - 1).trim() == '```' && end < text.length) {
    final afterEnd = after < 0 ? text.length : after;
    if (text.substring(end + 1, afterEnd).trim() == '```') {
      final body = text.substring(start, end);
      final out = text.replaceRange(before, afterEnd, body);
      return TextEditingValue(
        text: out,
        selection: TextSelection(baseOffset: before, extentOffset: before + body.length),
      );
    }
  }
  final body = text.substring(start, end);
  final out = text.replaceRange(start, end, '```\n$body\n```');
  final at = start + 4;
  return TextEditingValue(
    text: out,
    selection: body.isEmpty ? TextSelection.collapsed(offset: at) : TextSelection(baseOffset: at, extentOffset: at + body.length),
  );
}

bool _isSpace(int c) => c == 0x20 || c == 0x09 || c == 0x0a;
