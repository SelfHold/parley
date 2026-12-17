import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:parley/data/media_store.dart';
import 'package:parley/presentation/chats/media.dart';
import 'package:parley/presentation/common/chat.dart';

Widget _wrap(Widget w) => MaterialApp(
  home: Scaffold(body: Center(child: w)),
);

void main() {
  testWidgets('the download button: arrow, ring with a cross, then the file', (tester) async {
    var taps = 0;
    await tester.pumpWidget(_wrap(HmDownloadButton(state: HmDownload.idle, onTap: () => taps++)));
    expect(find.byIcon(Icons.arrow_downward), findsOneWidget);
    expect(find.byType(CircularProgressIndicator), findsNothing);
    await tester.tap(find.byType(HmDownloadButton));
    expect(taps, 1);

    await tester.pumpWidget(_wrap(HmDownloadButton(state: HmDownload.running, progress: 0.4, onTap: () => taps++)));
    await tester.pumpAndSettle();
    expect(find.byIcon(Icons.close), findsOneWidget);
    final ring = tester.widget<CircularProgressIndicator>(find.byType(CircularProgressIndicator));
    expect(ring.value, closeTo(0.4, 0.001));
    await tester.tap(find.byType(HmDownloadButton));
    expect(taps, 2);

    // The size not known yet: it spins.
    await tester.pumpWidget(_wrap(const HmDownloadButton(state: HmDownload.running)));
    expect(tester.widget<CircularProgressIndicator>(find.byType(CircularProgressIndicator)).value, isNull);

    await tester.pumpWidget(_wrap(const HmDownloadButton(state: HmDownload.done, doneIcon: Icons.picture_as_pdf_outlined)));
    expect(find.byIcon(Icons.picture_as_pdf_outlined), findsOneWidget);
    expect(find.byType(CircularProgressIndicator), findsNothing);
  });

  test('download state and text', () {
    expect(downloadState(null, false), HmDownload.idle);
    expect(downloadState(null, true), HmDownload.done);
    expect(const MediaProgress(5, 10).fraction, 0.5);
    expect(const MediaProgress(5, 0).fraction, isNull);
    expect(const MediaProgress(20, 10).fraction, 1.0);
    // The attachment's own size until the core tells.
    expect(downloadText(const MediaProgress(512 << 10, 0), 2 << 20), contains('/'));
    expect(downloadText(const MediaProgress(512 << 10, 0), 0), isNot(contains('/')));
  });
}
