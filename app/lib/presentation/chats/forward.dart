import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

import '../../core/i18n.dart';
import '../../data/local_files.dart';
import '../../data/media_store.dart';
import '../../data/rpc/core_client.dart';
import '../../data/rpc/gen/parley.pbgrpc.dart' as pb;
import '../accounts/providers.dart';
import '../common/hm.dart';
import '../core/core_cubit.dart';
import '../core/messenger_cubit.dart';
import 'attach.dart';
import 'media.dart';
import 'messages.dart';

/// Forwards [parts] (oldest first; an album's parts are all of it) or a
/// [fragment] of the only one to a chat the user picks, of any account.
/// Inside the account a messenger with CAPABILITY_FORWARD forwards them
/// itself ([native]: the messages are in their chat's history, not in a
/// thread elsewhere); otherwise the text goes with its author on top and
/// the files are downloaded and sent again where the chat takes files.
/// [only]: just this attachment of them (a picture of an album, a file).
/// True when it was forwarded.
Future<bool> forwardMessages(BuildContext context, List<pb.Message> parts, {String? fragment, bool native = true, pb.Attachment? only}) async {
  var live = parts.where((p) => !p.deleted && !p.service).toList();
  if (only != null) {
    // The part that carries it; the other attachments of that part stay.
    live = live.where((p) => p.attachments.any((a) => a.ref == only.ref)).take(1).toList();
  }
  if (live.isEmpty) return false;
  final m = context.read<MessengerCubit>().state;
  final media = context.read<MessengerCubit>().media;
  final core = context.read<CoreCubit>();
  final to = await _pickChat(context, m);
  if (to == null) return false;
  final src = live.first;
  final caps = m.account(src.accountId)?.capabilities ?? const [];
  // One attachment of a message with several cannot be forwarded natively.
  final whole = only == null || src.attachments.length == 1;
  final inside = native && whole && fragment == null && to.account == src.accountId && caps.contains(pb.Capability.CAPABILITY_FORWARD);
  final title = m.chats[to] == null ? '' : chatTitle(m.chats[to]!);
  final takesFiles = fragment == null && canSendFiles(m.account(to.account));
  var named = false; // some file went only by its name
  String? refused; // why the chat refused a file
  try {
    if (inside) {
      await core.api.forward(pb.ForwardRequest(accountId: src.accountId, chatId: src.chatId, messageIds: [for (final p in live) p.id], toChatId: to.chat));
    } else {
      for (final g in groupAlbums(live)) {
        final msg = g.message;
        final wanted = [
          for (final a in msg.attachments)
            if (only == null || a.ref == only.ref) a,
        ];
        var files = takesFiles ? await _download(media, msg.accountId, wanted) : const <pb.OutFile>[];
        Future<void> send() => core.api.send(
          pb.SendRequest(
            accountId: to.account,
            chatId: to.chat,
            text: _forwardBody(msg, wanted, sent: files.length, fragment: fragment, caption: only == null),
            files: files,
          ),
        );
        try {
          await send();
        } catch (e) {
          // The other messenger refused a file (its type, its size): the
          // text goes alone, with the files by name.
          if (files.isEmpty) rethrow;
          refused = errorText(e);
          files = const [];
          await send();
        }
        named = named || files.length < wanted.length;
      }
    }
  } catch (e) {
    Toasts.error(tr('Not forwarded', 'Не переслано'), errorText(e));
    return false;
  }
  Toasts.success(
    '${tr('Forwarded to', 'Переслано в')} «$title»',
    refused != null
        ? '${tr('Some files went only by name: that chat refused them.', 'Часть файлов ушла только названиями: этот чат их не принял.')}\n$refused'
        : named
        ? tr(
            'Some files went only by name: that chat takes no files, or they are too large.',
            'Часть файлов ушла только названиями: этот чат не принимает файлы, или они слишком большие.',
          )
        : null,
  );
  return true;
}

/// The files of [atts] to send again, downloaded in order while they fit
/// into one message ([maxUpload]); one that fails or does not fit stops
/// the rest, which then go by name.
Future<List<pb.OutFile>> _download(MediaStore media, String account, List<pb.Attachment> atts) async {
  final out = <pb.OutFile>[];
  var total = 0;
  for (final a in atts) {
    // maxBytes 0 would mean no limit.
    if (a.ref.isEmpty || total >= maxUpload) break;
    Uint8List? data;
    try {
      data = await media.load(account, a.ref, maxBytes: maxUpload - total, keep: false);
    } catch (_) {
      data = null; // too large, gone
    }
    if (data == null) break;
    total += data.length;
    out.add(pb.OutFile(name: attachmentFileName(a), mime: a.mime, data: data));
  }
  return out;
}

/// The text of a forward sent again: the author on top, the text ([caption]:
/// not when one attachment goes alone) and the names of the attachments
/// after the first [sent] ones, which go as files.
String _forwardBody(pb.Message m, List<pb.Attachment> atts, {required int sent, String? fragment, bool caption = true}) {
  if (fragment != null) return forwardText(m, fragment: fragment);
  final from = m.forwarded && m.forwardedFrom.isNotEmpty ? m.forwardedFrom : authorName(m);
  final body = [if (caption && m.text.isNotEmpty) m.text, for (final a in atts.skip(sent)) '[${attachmentText(a).$1}]'].join('\n');
  return body.isEmpty ? '${tr('Forwarded from', 'Переслано от')} $from' : '${tr('Forwarded from', 'Переслано от')} $from:\n$body';
}

/// Every chat the user can write in, latest activity first.
Future<ChatKey?> _pickChat(BuildContext context, MessengerState m) {
  final chats = m.sorted.where((c) => !c.readOnly).toList();
  String where(pb.Chat c) {
    final a = m.account(c.accountId);
    final provider = a?.provider ?? '';
    return [if (a != null && a.name.isNotEmpty) a.name, providerName(provider, m.provider(provider))].where((s) => s.isNotEmpty).join(' · ');
  }

  final keys = {for (final c in chats) (account: c.accountId, chat: c.id): c};
  return pickOption<ChatKey>(
    context,
    title: tr('Forward to', 'Переслать в'),
    options: {for (final e in keys.entries) e.key: chatTitle(e.value)},
    describe: (k) => where(keys[k]!),
  );
}
