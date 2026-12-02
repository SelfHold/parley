import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:parley/core/theme/colors.dart';
import 'package:parley/presentation/common/mail_html.dart';

final _png = base64Decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==');

void main() {
  Widget app(String html, MediaLoader load, {double width = 400}) => MaterialApp(
    home: Scaffold(
      body: SelectionArea(
        child: Center(
          child: SizedBox(
            width: width,
            child: ListView(
              children: [HmMailHtml(html, account: 'a', load: load)],
            ),
          ),
        ),
      ),
    ),
  );

  test('a picture address gives its media ref', () {
    expect(mailMediaRef('parley-media:part%3A1%232'), 'part:1#2');
    expect(mailMediaRef('https://x/y.png'), isNull);
    expect(mailMediaRef('parley-media:%zz'), isNull);
  });

  testWidgets('tables and pictures of the message are drawn, nothing else is loaded', (tester) async {
    final asked = <String>[];
    await tester.pumpWidget(
      app('<table width="600" style="border:1px solid #cccccc"><tr><td>one</td><td><b>two</b></td></tr></table>'
          '<img src="parley-media:r1" width="40"><img src="https://t/p.gif"><img src="file:///etc/hostname"><img src="asset:assets/x.png">', (ref) async {
        asked.add(ref);
        return _png;
      }),
    );
    await tester.pump();
    expect(asked, ['r1']);
    expect(find.textContaining('one', findRichText: true), findsWidgets);
    final providers = tester.widgetList<Image>(find.byType(Image)).map((i) => i.image);
    expect(providers, everyElement(isA<MailImage>()));
    expect(tester.takeException(), isNull);
  });

  testWidgets('a picture that cannot be had leaves the text', (tester) async {
    await tester.pumpWidget(app('<p>hello</p><img src="parley-media:gone">', (_) async => null));
    await tester.pumpAndSettle();
    expect(find.textContaining('hello', findRichText: true), findsWidgets);
    expect(tester.takeException(), isNull);
  });

  testWidgets('a picture next to text in a table cell lays out, at any width', (tester) async {
    for (final w in [300.0, 780.0]) {
      await tester.pumpWidget(
        app('<table width="100%"><tr><td align="center"><img src="parley-media:r2" width="64"><br>one</td></tr></table>', (_) async => _png, width: w),
      );
      for (var i = 0; i < 4; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
        await tester.pump();
      }
      expect(tester.takeException(), isNull);
      expect(tester.getSize(find.byType(Image)).width, 64);
    }
  });

  testWidgets('only designed mail gets the white page', (tester) async {
    bool paper(Widget w) => w is Container && (w.decoration as BoxDecoration?)?.color == HmColors.paper;
    await tester.pumpWidget(app('<p>hi <b>there</b></p>', (_) async => null));
    await tester.pumpAndSettle();
    expect(find.byWidgetPredicate(paper), findsNothing);
    await tester.pumpWidget(app('<p style="color:#333333">hi</p>', (_) async => null));
    await tester.pumpAndSettle();
    expect(find.byWidgetPredicate(paper), findsOneWidget);
  });
}
