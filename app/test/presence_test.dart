import 'package:fixnum/fixnum.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:parley/core/format.dart';
import 'package:parley/core/theme/app_theme.dart';
import 'package:parley/data/rpc/gen/parley.pbgrpc.dart' as pb;
import 'package:parley/presentation/chats/chat_view.dart';
import 'package:parley/presentation/chats/messages.dart';
import 'package:parley/presentation/common/lists.dart';

Widget host(Widget child) => MaterialApp(
  theme: AppTheme.dark,
  home: Scaffold(body: Center(child: child)),
);

void main() {
  test('last seen', () {
    final now = DateTime.now();
    Int64 ms(DateTime t) => Int64(t.millisecondsSinceEpoch);
    expect(formatLastSeen(ms(now)), 'last seen at ${formatClock(ms(now))}');
    expect(formatLastSeen(ms(DateTime(now.year, now.month, now.day - 1, 14, 5))), 'last seen yesterday at 14:05');
    expect(formatLastSeen(ms(DateTime(2020, 3, 12, 9, 30))), 'last seen 12.03.2020 at 09:30');
    expect(formatLastSeen(Int64.ZERO, pb.SeenRough.SEEN_ROUGH_RECENTLY), 'last seen recently');
    expect(formatLastSeen(Int64.ZERO), '');
  });

  test('read marks', () {
    final account = pb.Account(capabilities: [pb.Capability.CAPABILITY_READ_RECEIPTS]);
    final own = pb.Message(outgoing: true, seq: Int64(5));
    expect(readMark(account, own, Int64(4)), false);
    expect(readMark(account, own, Int64(5)), true);
    expect(readMark(account, pb.Message(seq: Int64(5)), Int64(9)), null);
    expect(readMark(account, pb.Message(outgoing: true), Int64(9)), null, reason: 'order unknown');
    expect(readMark(pb.Account(), own, Int64(9)), null, reason: 'the messenger does not tell');
  });

  testWidgets('a message shows its read mark', (tester) async {
    final m = pb.Message(id: '1', text: 'hi', outgoing: true, timeMs: Int64(1700000000000));
    for (final (read, icon) in [(false, Icons.done), (true, Icons.done_all)]) {
      await tester.pumpWidget(host(MessageTile(message: m, quoted: null, showSender: false, gap: false, read: read)));
      expect(find.byIcon(icon), findsOneWidget);
    }
    await tester.pumpWidget(host(MessageTile(message: m, quoted: null, showSender: false, gap: false)));
    expect(find.byType(ReadMark), findsNothing);
  });

  testWidgets('an online contact gets a dot on the avatar', (tester) async {
    await tester.pumpWidget(host(const HmAvatar(label: 'Ann Lee', online: true)));
    expect(find.bySemanticsLabel('online'), findsOneWidget);
    await tester.pumpWidget(host(const HmAvatar(label: 'Ann Lee')));
    expect(find.bySemanticsLabel('online'), findsNothing);
    // Beside the provider marker it moves to the top.
    await tester.pumpWidget(host(const HmAvatar(label: 'Ann Lee', online: true, corner: SizedBox.square(dimension: 16))));
    expect(find.bySemanticsLabel('online'), findsOneWidget);
  });
}
