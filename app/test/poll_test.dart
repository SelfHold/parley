import 'package:fixnum/fixnum.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:parley/core/theme/app_theme.dart';
import 'package:parley/data/rpc/gen/parley.pbgrpc.dart' as pb;
import 'package:parley/presentation/chats/chat_view.dart';

pb.Message poll({bool multiple = false, bool voted = false, bool quiz = false}) => pb.Message(
  id: '1',
  accountId: 'a',
  chatId: 'c',
  timeMs: Int64(1700000000000),
  sender: pb.User(id: 'u', name: 'Ann'),
  poll: pb.Poll(
    question: 'Where?',
    multiple: multiple,
    quiz: quiz,
    voters: 4,
    solution: quiz ? 'Because.' : '',
    options: [
      pb.PollOption(id: 'a', text: 'Office', votes: 3, chosen: voted, correct: quiz),
      pb.PollOption(id: 'b', text: 'Café', votes: 1),
    ],
  ),
);

Widget host(Widget child) => MaterialApp(
  theme: AppTheme.dark,
  home: Scaffold(body: ListView(children: [child])),
);

void main() {
  testWidgets('one tap votes in a single-choice poll', (tester) async {
    List<String>? sent;
    await tester.pumpWidget(host(MessageTile(message: poll(), quoted: null, showSender: false, gap: false, onVote: (ids) async => sent = ids)));
    expect(find.text('Where?'), findsOneWidget);
    expect(find.text('75%'), findsNothing); // no results before the vote
    await tester.tap(find.text('Café'));
    await tester.pump();
    expect(sent, ['b']);
  });

  testWidgets('a multiple-choice poll sends the marked options', (tester) async {
    List<String>? sent;
    await tester.pumpWidget(host(MessageTile(message: poll(multiple: true), quoted: null, showSender: false, gap: false, onVote: (ids) async => sent = ids)));
    await tester.tap(find.text('Café'));
    await tester.tap(find.text('Office'));
    await tester.pump();
    expect(sent, isNull);
    await tester.tap(find.text('Vote'));
    await tester.pump();
    expect(sent, ['a', 'b']);
  });

  testWidgets('after the vote: shares, and the vote can be taken back', (tester) async {
    List<String>? sent;
    await tester.pumpWidget(host(MessageTile(message: poll(voted: true), quoted: null, showSender: true, gap: false, onVote: (ids) async => sent = ids)));
    expect(find.text('75%'), findsOneWidget);
    expect(find.text('25%'), findsOneWidget);
    expect(find.text('4 votes'), findsOneWidget);
    await tester.longPress(find.text('Ann'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Retract vote'));
    await tester.pumpAndSettle();
    expect(sent, isEmpty);
  });

  testWidgets('a quiz shows its explanation once answered', (tester) async {
    await tester.pumpWidget(host(MessageTile(message: poll(voted: true, quiz: true), quoted: null, showSender: false, gap: false)));
    expect(find.text('Because.'), findsOneWidget);
  });
}
