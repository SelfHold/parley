import 'package:fixnum/fixnum.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:parley/data/rpc/gen/parley.pbgrpc.dart' as pb;
import 'package:parley/presentation/core/messenger_cubit.dart';

pb.Chat chat(String id, int at, {bool archived = false, bool pinned = false, bool muted = false, int unread = 0, List<String> folders = const []}) =>
    pb.Chat(accountId: 'a', id: id, title: id, updatedMs: Int64(at), archived: archived, pinned: pinned, muted: muted, unread: unread, folders: folders);

void main() {
  final chats = [
    chat('old', 1),
    chat('new', 5),
    chat('pin', 2, pinned: true),
    chat('arch', 9, archived: true, folders: ['work']),
    chat('work', 3, folders: ['work'], unread: 1),
    chat('hand', 0),
  ];
  final work = pb.ChatFolder(accountId: 'a', id: 'work', always: ['hand'], pinned: ['hand'], excludeArchived: true);
  MessengerState state(Set<String> views) => MessengerState(chats: {for (final c in chats) chatKey(c): c}, folders: [work], views: views);

  test('the main list leaves the archive out and puts pinned chats first', () {
    expect(state({}).shown.map((c) => c.id), ['pin', 'new', 'work', 'old', 'hand']);
    expect(state({}).archived.map((c) => c.id), ['arch']);
  });

  test('the archive shows only archived chats', () {
    expect(state({archiveView}).shown.map((c) => c.id), ['arch']);
  });

  test('a folder: its pins first, rules and exclusions applied', () {
    expect(state({folderView(work)}).shown.map((c) => c.id), ['hand', 'work']);
    expect(inFolder(work, chats[3]), isFalse); // archived, excluded
  });

  test('a folder and the archive together: chats of either, once', () {
    final s = state({folderView(work), archiveView});
    expect(s.shown.map((c) => c.id), ['hand', 'arch', 'work']);
    expect(s.archiveOnly, isFalse);
    expect(state({archiveView}).archiveOnly, isTrue);
  });

  test('folders of several accounts with the same name show as one', () {
    final other = pb.ChatFolder(accountId: 'b', id: '7', title: 'Work', pinned: ['x']);
    final mine = pb.ChatFolder(accountId: 'a', id: 'work', title: 'Work');
    final b = pb.Chat(accountId: 'b', id: 'x', title: 'x', updatedMs: Int64(4), folders: ['7']);
    final s = MessengerState(
      chats: {
        for (final c in [...chats, b]) chatKey(c): c,
      },
      folders: [mine, other],
      views: {folderView(mine)},
    );
    expect(folderView(mine), folderView(other));
    expect(s.shown.map((c) => '${c.accountId}/${c.id}'), ['b/x', 'a/arch', 'a/work']);
    final onlyA = MessengerState(chats: s.chats, folders: s.folders, views: s.views, filter: 'a');
    expect(onlyA.shown.map((c) => c.id), ['arch', 'work']);
  });

  test('the saved chat has the app’s name', () {
    expect(chatTitle(pb.Chat(title: 'Me', saved: true)), isNot('Me'));
  });
}
