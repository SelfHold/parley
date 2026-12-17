import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:parley/core/theme/app_theme.dart';
import 'package:parley/presentation/common/hm.dart';

/// [text] with the selection written as "[" and "]" (one "|": collapsed).
TextEditingValue v(String text) {
  final caret = text.indexOf('|');
  if (caret >= 0) {
    return TextEditingValue(
      text: text.replaceFirst('|', ''),
      selection: TextSelection.collapsed(offset: caret),
    );
  }
  final a = text.indexOf('['), b = text.indexOf(']') - 1;
  return TextEditingValue(
    text: text.replaceFirst('[', '').replaceFirst(']', ''),
    selection: TextSelection(baseOffset: a, extentOffset: b),
  );
}

/// [x] written back the same way.
String show(TextEditingValue x) {
  final s = x.selection;
  if (s.isCollapsed) return x.text.replaceRange(s.start, s.start, '|');
  return x.text.replaceRange(s.end, s.end, ']').replaceRange(s.start, s.start, '[');
}

void main() {
  test('inline styles wrap the selection and come off again', () {
    expect(show(applyMd(v('say [hello] now'), MdStyle.bold)), 'say **[hello]** now');
    expect(show(applyMd(v('say **[hello]** now'), MdStyle.bold)), 'say [hello] now');
    expect(show(applyMd(v('say [**hello**] now'), MdStyle.bold)), 'say [hello] now');
    expect(show(applyMd(v('[hi ]there'), MdStyle.italic)), '_[hi]_ there');
    expect(show(applyMd(v('a|b'), MdStyle.code)), 'a`|`b');
    expect(show(applyMd(v('[x]'), MdStyle.underline)), '<u>[x]</u>');
    expect(show(applyMd(v('[x]'), MdStyle.spoiler)), '||[x]||');
    expect(show(applyMd(v('[x]'), MdStyle.strike)), '~~[x]~~');
  });

  test('a link: text becomes the label, an address the target', () {
    expect(show(applyMd(v('see [docs]'), MdStyle.link)), 'see [docs]([https://])');
    expect(show(applyMd(v('[https://a.b/c]'), MdStyle.link)), '[|](https://a.b/c)');
    expect(show(applyMd(v('|'), MdStyle.link)), '[|](https://)');
  });

  test('line styles mark every line touched, and come off', () {
    expect(show(applyMd(v('o[ne\ntw]o'), MdStyle.bullets)), '[- one\n- two]');
    expect(show(applyMd(v('[- one\n- two]'), MdStyle.bullets)), '[one\ntwo]');
    expect(show(applyMd(v('[one\n\ntwo]'), MdStyle.numbers)), '[1. one\n\n2. two]');
    expect(show(applyMd(v('[- one\n- two]'), MdStyle.numbers)), '[1. one\n2. two]');
    expect(show(applyMd(v('[1. one\n2. two]'), MdStyle.numbers)), '[one\ntwo]');
    expect(show(applyMd(v('first\nsec|ond'), MdStyle.quote)), 'first\n> second|');
    expect(show(applyMd(v('|'), MdStyle.heading)), '# |');
  });

  test('a code block fences the lines, and the fences come off', () {
    expect(show(applyMd(v('a\n[b\nc]'), MdStyle.codeBlock)), 'a\n```\n[b\nc]\n```');
    expect(show(applyMd(v('a\n```\n[b\nc]\n```'), MdStyle.codeBlock)), 'a\n[b\nc]');
    expect(show(applyMd(v('|'), MdStyle.codeBlock)), '```\n|\n```');
  });

  testWidgets('the bar styles the selection of its field', (tester) async {
    final c = TextEditingController.fromValue(v('say [hi]'));
    await tester.pumpWidget(
      MaterialApp(
        theme: AppTheme.dark,
        home: Scaffold(body: HmFormatBar(controller: c)),
      ),
    );
    await tester.tap(find.byIcon(Icons.format_bold));
    expect(show(c.value), 'say **[hi]**');
    await tester.tap(find.byIcon(Icons.format_list_bulleted));
    expect(c.text, '- say **hi**');
  });
}
