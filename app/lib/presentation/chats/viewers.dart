import 'package:fixnum/fixnum.dart';
import 'package:flutter/material.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

import '../../core/format.dart';
import '../../core/i18n.dart';
import '../../core/theme/colors.dart';
import '../../core/theme/typography.dart';
import '../../data/rpc/core_client.dart';
import '../../data/rpc/gen/parley.pbgrpc.dart' as pb;
import '../common/hm.dart';
import '../core/core_cubit.dart';
import 'media.dart';

bool _has(pb.Account? account, pb.Capability c) => (account?.capabilities ?? const []).contains(c);

/// What the message menu offers about who saw [m] and who reacted, as its
/// label; null: nothing to show. [read]: the other side read it (the read
/// mark), so the messenger may name who did.
String? viewersLabel(pb.Account? account, pb.Chat? chat, pb.Message m, {bool? read}) {
  if (!_has(account, pb.Capability.CAPABILITY_VIEWERS) || m.deleted || m.service || m.id.isEmpty) return null;
  final readers = _has(account, pb.Capability.CAPABILITY_READERS);
  final reacted = m.reactions.isNotEmpty;
  if (readers && chat?.kind == pb.ChatKind.CHAT_KIND_CHANNEL) return tr('Views', 'Просмотры');
  if (readers && m.outgoing && read == true) return reacted ? tr('Read and reactions', 'Прочтения и реакции') : tr('Read by', 'Кто прочитал');
  return reacted ? tr('Reactions', 'Кто отреагировал') : null;
}

/// When something happened, as a sentence ends: "today at 05:33".
String whenText(Int64 ms) {
  final t = fromMs(ms), now = DateTime.now();
  final day = sameDay(t, now)
      ? tr('today', 'сегодня')
      : sameDay(t, now.subtract(const Duration(days: 1)))
      ? tr('yesterday', 'вчера')
      : formatDay(t);
  return '$day ${tr('at', 'в')} ${formatClock(ms)}';
}

/// The line under a person: when they read the message or reacted.
String viewerDetail(pb.Viewer v) {
  if (v.readMs > Int64.ZERO) return '${tr('read', 'прочитал(а)')} ${whenText(v.readMs)}';
  if (v.reactedMs > Int64.ZERO) return '${tr('reacted', 'отреагировал(а)')} ${whenText(v.reactedMs)}';
  return '';
}

/// Shows who read [m] and who reacted to it, as the messenger tells;
/// [emoji] opens with only those who chose it. [read]: the read mark of
/// [m], to tell that it was read when the messenger hides by whom.
Future<void> showViewers(BuildContext context, pb.Message m, {String? emoji, bool? read}) => showHmModal<void>(
  context,
  title: tr('Seen and reactions', 'Просмотры и реакции'),
  size: HmModalSize.sm,
  body: (_) => _Viewers(message: m, emoji: emoji, read: read),
);

class _Viewers extends StatefulWidget {
  const _Viewers({required this.message, this.emoji, this.read});

  final pb.Message message;
  final String? emoji;
  final bool? read;

  @override
  State<_Viewers> createState() => _ViewersState();
}

class _ViewersState extends State<_Viewers> {
  pb.ViewersReply? _reply;
  String? _error;
  String? _emoji;

  pb.Message get m => widget.message;

  @override
  void initState() {
    super.initState();
    _emoji = widget.emoji;
    _load();
  }

  Future<void> _load() async {
    try {
      final r = await context.read<CoreCubit>().api.viewers(pb.ViewersRequest(accountId: m.accountId, chatId: m.chatId, messageId: m.id));
      if (mounted) setState(() => _reply = r);
    } catch (e) {
      if (mounted) setState(() => _error = errorText(e));
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_error != null) return HmBanner(_error!, tone: HmTone.error);
    final r = _reply;
    if (r == null) return const SizedBox(height: 120, child: HmLoading());
    // Each emoji with how many chose it, most first.
    final counts = <String, int>{};
    for (final v in r.viewers) {
      for (final e in v.reactions) {
        counts[e] = (counts[e] ?? 0) + 1;
      }
    }
    final emojis = counts.keys.toList()..sort((a, b) => counts[b]!.compareTo(counts[a]!));
    final shown = [
      for (final v in r.viewers)
        if (_emoji == null || v.reactions.contains(_emoji)) v,
    ];
    final readers = r.viewers.where((v) => v.readMs > Int64.ZERO).length;
    final notes = <String>[
      if (r.views > 0) '${tr('Views', 'Просмотров')}: ${r.views}',
      if (r.reads && readers > 0) '${tr('Read', 'Прочитали')}: $readers',
      if (r.reads && readers == 0 && m.outgoing) tr('Nobody has read it yet.', 'Ещё никто не прочитал.'),
      if (!r.reads && widget.read == true) tr('Read; the messenger does not tell by whom or when.', 'Прочитано; мессенджер не сообщает кем и когда.'),
    ];
    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        for (final n in notes)
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Text(n, style: HmText.small),
          ),
        if (emojis.length > 1 || (emojis.isNotEmpty && readers > 0))
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Wrap(
              spacing: 6,
              runSpacing: 6,
              children: [
                HmChip(label: tr('All', 'Все'), active: _emoji == null, count: r.viewers.length, onTap: () => setState(() => _emoji = null)),
                for (final e in emojis) HmChip(label: e, active: _emoji == e, count: counts[e]!, onTap: () => setState(() => _emoji = e)),
              ],
            ),
          ),
        if (shown.isEmpty && notes.isEmpty) HmEmptyState(tr('Nobody yet', 'Пока никого'), icon: Icons.visibility_outlined),
        if (shown.isNotEmpty)
          ConstrainedBox(
            constraints: const BoxConstraints(maxHeight: 420),
            child: ListView(
              shrinkWrap: true,
              children: [for (final v in shown) _ViewerRow(account: m.accountId, viewer: v)],
            ),
          ),
      ],
    );
  }
}

class _ViewerRow extends StatelessWidget {
  const _ViewerRow({required this.account, required this.viewer});

  final String account;
  final pb.Viewer viewer;

  @override
  Widget build(BuildContext context) {
    final u = viewer.user;
    final name = u.name.isNotEmpty ? u.name : (u.username.isNotEmpty ? u.username : u.id);
    final detail = viewerDetail(viewer);
    return HmListItem(
      leading: MediaAvatar(account: account, photo: u.avatarUrl, label: name, size: 32),
      title: Text(name),
      subtitle: detail.isEmpty
          ? null
          : Row(
              children: [
                if (viewer.readMs > Int64.ZERO) ...[const Icon(Icons.done_all, size: 14, color: HmColors.accent), const SizedBox(width: 4)],
                Flexible(child: Text(detail, overflow: TextOverflow.ellipsis)),
              ],
            ),
      trailing: viewer.reactions.isEmpty
          ? null
          : Text(
              viewer.reactions.join(' '),
              style: viewer.reactions.any((e) => e.startsWith(':')) ? HmText.jb(11, color: HmColors.muted) : const TextStyle(fontSize: 18, height: 1.2),
            ),
    );
  }
}
