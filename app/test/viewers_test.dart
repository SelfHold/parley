import 'package:fixnum/fixnum.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:parley/data/rpc/gen/parley.pbgrpc.dart' as pb;
import 'package:parley/presentation/chats/viewers.dart';

void main() {
  final telegram = pb.Account(capabilities: [pb.Capability.CAPABILITY_VIEWERS, pb.Capability.CAPABILITY_READERS]);
  final slack = pb.Account(capabilities: [pb.Capability.CAPABILITY_VIEWERS]);
  final group = pb.Chat(kind: pb.ChatKind.CHAT_KIND_GROUP);
  final channel = pb.Chat(kind: pb.ChatKind.CHAT_KIND_CHANNEL);
  final own = pb.Message(id: '1', outgoing: true);
  final liked = pb.Message(
    id: '2',
    reactions: [pb.Reaction(emoji: '👍', count: 1)],
  );

  test('who read: the account’s message once read, where the messenger tells', () {
    expect(viewersLabel(telegram, group, own, read: true), isNotNull);
    expect(viewersLabel(telegram, group, own, read: false), isNull);
    expect(viewersLabel(slack, group, own, read: true), isNull);
  });

  test('who reacted: any message with reactions', () {
    expect(viewersLabel(slack, group, liked), isNotNull);
    expect(viewersLabel(pb.Account(), group, liked), isNull);
    expect(viewersLabel(telegram, group, liked..deleted = true), isNull);
  });

  test('channel posts: views', () {
    expect(viewersLabel(telegram, channel, pb.Message(id: '3')), isNotNull);
    expect(viewersLabel(slack, channel, pb.Message(id: '3')), isNull);
  });

  test('detail: read time first, then reaction time', () {
    final now = Int64(DateTime.now().millisecondsSinceEpoch);
    expect(viewerDetail(pb.Viewer(readMs: now, reactedMs: now)), contains('read'));
    expect(viewerDetail(pb.Viewer(reactedMs: now, reactions: ['👍'])), contains('reacted'));
    expect(viewerDetail(pb.Viewer(reactions: ['👍'])), isEmpty);
  });
}
