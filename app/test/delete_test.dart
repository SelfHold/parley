import 'package:flutter_test/flutter_test.dart';
import 'package:parley/data/rpc/gen/parley.pbgrpc.dart' as pb;
import 'package:parley/presentation/chats/messages.dart';

void main() {
  final both = pb.Account(capabilities: [pb.Capability.CAPABILITY_DELETE, pb.Capability.CAPABILITY_DELETE_FOR_ME]);
  final onlyAll = pb.Account(capabilities: [pb.Capability.CAPABILITY_DELETE]);
  final own = pb.Message(id: '1', outgoing: true);
  final other = pb.Message(id: '2');
  final gone = pb.Message(id: '3', outgoing: true, deleted: true);

  (int, bool, bool) scope(pb.Account a, pb.Chat? c, List<pb.Message> ms, {String thread = ''}) {
    final s = deleteScope(a, c, ms, thread: thread);
    return (s.msgs.length, s.forMe, s.forAll);
  }

  test('own messages: only here or for everyone', () {
    expect(scope(both, pb.Chat(), [own, gone]), (1, true, true));
    expect(scope(onlyAll, pb.Chat(), [own]), (1, false, true));
    expect(scope(pb.Account(), pb.Chat(), [own]), (0, false, false));
  });

  test("someone's message: only here unless the chat lets more", () {
    expect(scope(both, pb.Chat(), [other]), (1, true, false));
    expect(scope(both, pb.Chat(), [own, other]), (2, true, false));
    expect(scope(both, pb.Chat(deleteAny: true), [own, other]), (2, true, true));
    expect(scope(onlyAll, pb.Chat(), [own, other]), (1, false, true));
  });

  test('a chat where nothing is deleted only for me', () {
    expect(scope(both, pb.Chat(noDeleteForMe: true), [own, other]), (1, false, true));
    expect(scope(both, pb.Chat(noDeleteForMe: true, deleteAny: true), [other]), (1, false, true));
  });

  test('replies of a thread: own ones only', () {
    expect(scope(both, pb.Chat(deleteAny: true), [own, other], thread: 't'), (1, true, true));
  });
}
