import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:parley/core/theme/app_theme.dart';
import 'package:parley/presentation/common/hm.dart';

void main() {
  for (final size in const [Size(800, 600), Size(360, 700)]) {
    testWidgets('ticks several options, searches them and clears, at ${size.width}', (t) async {
      t.view.devicePixelRatio = 1;
      t.view.physicalSize = size;
      addTearDown(t.view.reset);
      var values = <String>{};
      await t.pumpWidget(
        MaterialApp(
          theme: AppTheme.dark,
          home: Scaffold(
            body: StatefulBuilder(
              builder: (c, set) => HmMultiSelect<String>(
                label: 'Folders',
                placeholder: 'All chats',
                allLabel: 'All chats',
                options: const {'w': 'Work', 'f': 'Friends', 'a': 'Archive'},
                values: values,
                counts: const {'w': 2},
                onChanged: (v) => set(() => values = v),
              ),
            ),
          ),
        ),
      );
      await t.tap(find.text('All chats'));
      await t.pumpAndSettle();
      expect(t.takeException(), isNull);
      await t.tap(find.text('Work'));
      await t.pump();
      await t.tap(find.text('Archive'));
      await t.pump();
      expect(values, {'w', 'a'});

      await t.enterText(find.byType(TextField), 'fri');
      await t.pump();
      expect(find.text('Work'), findsNothing);
      expect(find.text('Friends'), findsOneWidget);
      await t.enterText(find.byType(TextField), '');
      await t.pump();

      await t.tap(find.text('All chats').last);
      await t.pump();
      expect(values, isEmpty);
    });
  }
}
