import 'dart:async';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_bloc/flutter_bloc.dart';
import 'package:url_launcher/url_launcher.dart';

import '../../core/i18n.dart';
import '../../core/theme/colors.dart';
import '../../core/theme/layout.dart';
import '../../core/theme/typography.dart';
import '../../data/phone_book.dart';
import '../../data/rpc/core_client.dart';
import '../../data/rpc/gen/parley.pbgrpc.dart' as pb;
import '../accounts/login_wizard.dart';
import '../chats/chats_screen.dart' show openChat;
import '../chats/media.dart' show MediaAvatar;
import '../common/hm.dart';
import '../core/core_cubit.dart';
import '../core/messenger_cubit.dart';
import '../mail/compose.dart' show showCompose;
import '../mail/mail_cubit.dart' show MailCubit, hasMail;
import '../shell/app_shell.dart';
import 'contact_editor.dart';
import 'contacts_cubit.dart';
import 'sources.dart';

/// Every address book as one list of people. Desktop: the list beside the
/// person picked. Phone: the list; a person opens as a screen of its own.
class ContactsScreen extends StatelessWidget {
  const ContactsScreen({super.key});

  @override
  Widget build(BuildContext context) {
    final m = context.watch<MessengerCubit>().state;
    final s = context.watch<ContactsCubit>().state;
    if (!m.accounts.any(hasContacts) && !PhoneBookSync.available && s.sources.isEmpty) {
      return Center(
        child: HmEmptyState(
          tr(
            'No accounts with contacts yet. Add Google or Telegram to see all your contacts here.',
            'Аккаунтов с контактами пока нет. Добавьте Google или Telegram, чтобы видеть здесь все контакты.',
          ),
          icon: Icons.contacts_outlined,
          action: HmButton(tr('Add account', 'Добавить аккаунт'), variant: HmVariant.primary, icon: Icons.add, onPressed: () => showLoginWizard(context)),
        ),
      );
    }
    if (Hm.of(context).mobile) return const _PeopleList();
    final open = s.person(s.open);
    return Row(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Container(
          width: 360,
          decoration: const BoxDecoration(
            border: Border(right: BorderSide(color: HmColors.border)),
          ),
          child: const _PeopleList(),
        ),
        Expanded(
          child: open == null
              ? Center(
                  child: HmEmptyState(
                    tr('Pick a person to see how to reach them.', 'Выберите человека, чтобы увидеть, как с ним связаться.'),
                    icon: Icons.person_outline,
                  ),
                )
              : PersonView(key: ValueKey(open.id), id: open.id),
        ),
      ],
    );
  }
}

void _openPerson(BuildContext context, pb.Person p) {
  final cubit = context.read<ContactsCubit>();
  cubit.openPerson(p.id);
  if (!Hm.of(context).mobile) return;
  // Mail and contacts live in the shell, below the navigator.
  final mail = context.read<MailCubit>();
  Navigator.of(context)
      .push(
        MaterialPageRoute<void>(
          builder: (_) => MultiBlocProvider(
            providers: [
              BlocProvider.value(value: cubit),
              BlocProvider.value(value: mail),
            ],
            child: Scaffold(
              backgroundColor: HmColors.bg,
              body: SafeArea(
                child: PersonView(id: p.id, onBack: () => Navigator.of(context).maybePop()),
              ),
            ),
          ),
        ),
      )
      .whenComplete(() {
        if (cubit.state.open == p.id) cubit.openPerson(null);
      });
}

String _subtitle(pb.Person p) =>
    [if (p.phones.isNotEmpty) p.phones.first.value else if (p.emails.isNotEmpty) p.emails.first.value, if (p.org.isNotEmpty) p.org].join(' · ');

class _PeopleList extends StatefulWidget {
  const _PeopleList();

  @override
  State<_PeopleList> createState() => _PeopleListState();
}

class _PeopleListState extends State<_PeopleList> {
  late final _search = TextEditingController(text: context.read<ContactsCubit>().state.query);

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  Future<void> _turnOnPhoneBook() async {
    try {
      final ok = await context.read<ContactsCubit>().setPhoneBook(true);
      if (!ok) Toasts.show(tr('Parley may not read the contacts', 'Parley не разрешено читать контакты'), kind: ToastKind.warning);
    } catch (e) {
      Toasts.error(tr('Could not turn on the phone book', 'Не удалось включить телефонную книгу'), errorText(e));
    }
  }

  @override
  Widget build(BuildContext context) {
    final hm = Hm.of(context);
    final s = context.watch<ContactsCubit>().state;
    final m = context.watch<MessengerCubit>().state;
    final cubit = context.read<ContactsCubit>();
    final people = s.shown;
    final header = Padding(
      padding: EdgeInsets.fromLTRB(hm.mobile ? 16 : 14, 12, hm.mobile ? 8 : 12, 8),
      child: Row(
        children: [
          Expanded(
            child: HmSearchField(controller: _search, placeholder: tr('Name, number or address', 'Имя, номер или адрес'), onChanged: cubit.search),
          ),
          const SizedBox(width: 8),
          HmIconButton(icon: Icons.person_add_alt_1_outlined, label: tr('New contact', 'Новый контакт'), onPressed: () => showContactEditor(context)),
        ],
      ),
    );
    final notes = [
      if (PhoneBookSync.available && !s.phoneBook)
        HmBanner(
          tr(
            'Turn on the phone book to see its contacts here and to keep the people of your accounts in it.',
            'Включите телефонную книгу, чтобы видеть здесь её контакты и хранить в ней людей из ваших аккаунтов.',
          ),
          action: HmButton(tr('Turn on', 'Включить'), small: true, onPressed: _turnOnPhoneBook),
        ),
      for (final f in s.failed) HmBanner('${sourceName(f.accountId, m)}: ${f.error}', tone: HmTone.warning),
      if (s.error != null)
        HmBanner(
          s.error!,
          tone: HmTone.error,
          action: HmButton(tr('Retry', 'Повторить'), small: true, onPressed: cubit.load),
        ),
    ];
    final Widget list;
    if (people.isEmpty) {
      list = s.loading
          ? const HmLoading()
          : Center(
              child: HmEmptyState(
                s.query.isNotEmpty ? tr('Nobody matches.', 'Никого не нашлось.') : tr('No contacts yet.', 'Контактов пока нет.'),
                icon: Icons.contacts_outlined,
              ),
            );
    } else {
      list = RefreshIndicator(
        onRefresh: cubit.load,
        color: HmColors.accent,
        backgroundColor: HmColors.surface,
        child: ListView.builder(
          itemCount: people.length,
          itemBuilder: (context, i) {
            final p = people[i];
            final places = {for (final c in p.contacts) c.accountId};
            return HmListItem(
              selected: !hm.mobile && s.open == p.id,
              leading: MediaAvatar(account: p.avatarAccount, photo: p.avatar, label: p.name),
              title: Text(p.name, maxLines: 1, overflow: TextOverflow.ellipsis),
              subtitle: _subtitle(p).isEmpty ? null : Text(_subtitle(p), maxLines: 1, overflow: TextOverflow.ellipsis),
              trailing: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  for (final a in places)
                    Padding(
                      padding: const EdgeInsets.only(left: 4),
                      child: Tooltip(
                        message: sourceName(a, m),
                        child: Icon(sourceIcon(a, m), size: 13, color: sourceColor(a, m)),
                      ),
                    ),
                ],
              ),
              onTap: () => _openPerson(context, p),
            );
          },
        ),
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        header,
        for (final n in notes) Padding(padding: EdgeInsets.fromLTRB(hm.mobile ? 16 : 14, 0, hm.mobile ? 16 : 12, 8), child: n),
        if (people.isNotEmpty) HmListHeader(tr('People', 'Люди'), count: people.length),
        Expanded(child: list),
      ],
    );
  }
}

/// One person: how to reach them, and the address books they are in.
class PersonView extends StatelessWidget {
  const PersonView({super.key, required this.id, this.onBack});

  final String id;
  final VoidCallback? onBack;

  @override
  Widget build(BuildContext context) {
    final hm = Hm.of(context);
    final s = context.watch<ContactsCubit>().state;
    final m = context.watch<MessengerCubit>().state;
    final p = s.person(id);
    final toolbar = Container(
      height: hm.mobile ? 56 : 52,
      padding: EdgeInsets.symmetric(horizontal: hm.mobile ? 4 : 16),
      decoration: const BoxDecoration(
        border: Border(bottom: BorderSide(color: HmColors.border)),
      ),
      child: Row(
        children: [
          if (onBack != null) HmIconButton(icon: Icons.arrow_back, label: tr('Back', 'Назад'), onPressed: onBack),
          const Spacer(),
          if (p != null && s.targets.any((t) => !p.contacts.any((c) => c.accountId == t.accountId)))
            HmIconButton(
              icon: Icons.library_add_outlined,
              label: tr('Save to more places', 'Сохранить ещё куда-то'),
              onPressed: () => showContactEditor(context, from: p),
            ),
        ],
      ),
    );
    if (p == null) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          toolbar,
          Expanded(
            child: Center(child: HmEmptyState(tr('This person is gone.', 'Этого человека больше нет.'), icon: Icons.person_off_outlined)),
          ),
        ],
      );
    }
    final writers = [
      for (final c in p.contacts)
        if (c.userId.isNotEmpty && (sourceAccount(c.accountId, m)?.capabilities.contains(pb.Capability.CAPABILITY_DIRECT) ?? false)) c,
    ];
    final canMail = p.emails.isNotEmpty && m.accounts.any(hasMail);
    final canCall = Platform.isAndroid && p.phones.isNotEmpty;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        toolbar,
        Expanded(
          child: HmPage(
            children: [
              Row(
                children: [
                  MediaAvatar(account: p.avatarAccount, photo: p.avatar, label: p.name, size: hm.mobile ? 56 : 64),
                  SizedBox(width: hm.gapSm),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        SelectableText(p.name, style: HmText.dialogHeading),
                        if (p.org.isNotEmpty) Text(p.org, style: HmText.small),
                      ],
                    ),
                  ),
                ],
              ),
              if (writers.isNotEmpty || canMail || canCall)
                Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  children: [
                    for (final c in writers)
                      HmButton(
                        writers.length > 1 ? '${tr('Write', 'Написать')} · ${sourceName(c.accountId, m)}' : tr('Write', 'Написать'),
                        variant: HmVariant.primary,
                        icon: Icons.chat_bubble_outline,
                        onPressed: () => _write(context, c),
                      ),
                    if (canMail)
                      HmButton(
                        tr('Write mail', 'Написать письмо'),
                        icon: Icons.mail_outline,
                        onPressed: () => showCompose(
                          context,
                          to: [pb.Address(name: p.name, email: p.emails.first.value)],
                        ),
                      ),
                    if (canCall)
                      HmButton(tr('Call', 'Позвонить'), variant: HmVariant.green, icon: Icons.call_outlined, onPressed: () => _dial(p.phones.first.value)),
                  ],
                ),
              if (p.phones.isNotEmpty) _Values(title: tr('Phone', 'Телефон'), values: p.phones, onTap: canCall ? _dial : null),
              if (p.emails.isNotEmpty)
                _Values(
                  title: tr('E-mail', 'Почта'),
                  values: p.emails,
                  onTap: canMail
                      ? (v) => showCompose(
                          context,
                          to: [pb.Address(name: p.name, email: v)],
                        )
                      : null,
                ),
              Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  HmSectionTitle(tr('Saved in', 'Где хранится')),
                  const SizedBox(height: 8),
                  for (final c in p.contacts) _ContactCard(contact: c, editable: s.source(c.accountId)?.editable ?? false),
                ],
              ),
            ],
          ),
        ),
      ],
    );
  }

  Future<void> _dial(String number) async {
    final ok = await launchUrl(Uri(scheme: 'tel', path: number.replaceAll(RegExp(r'[^0-9+*#]'), ''))).catchError((_) => false);
    if (!ok) Toasts.error(tr('Could not open the dialer', 'Не удалось открыть набор номера'));
  }

  /// Opens the chat with the person in a messenger, in the Chats section.
  Future<void> _write(BuildContext context, pb.Contact c) async {
    final messenger = context.read<MessengerCubit>();
    final nav = Navigator.of(context);
    final mobile = Hm.of(context).mobile;
    final pb.Chat chat;
    try {
      chat = await context.read<CoreCubit>().api.directChat(pb.DirectChatRequest(accountId: c.accountId, userId: c.userId));
    } catch (e) {
      Toasts.error(tr('Could not open the chat', 'Не удалось открыть чат'), errorText(e));
      return;
    }
    messenger.upsertChat(chat);
    if (!nav.mounted) return;
    if (mobile) nav.popUntil((r) => r.isFirst);
    AppShell.requests.add(Section.chats);
    openChat(nav.context, chatKey(chat));
  }
}

class _Values extends StatelessWidget {
  const _Values({required this.title, required this.values, this.onTap});

  final String title;
  final List<pb.ContactValue> values;
  final ValueChanged<String>? onTap;

  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      HmSectionTitle(title),
      const SizedBox(height: 4),
      for (final v in values)
        HmListItem(
          dense: true,
          title: Text(v.value),
          trailing: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (v.label.isNotEmpty) Text(v.label, style: HmText.small),
              HmIconButton(
                icon: Icons.copy_outlined,
                label: tr('Copy', 'Копировать'),
                dense: true,
                onPressed: () {
                  unawaited(Clipboard.setData(ClipboardData(text: v.value)));
                  Toasts.success(tr('Copied', 'Скопировано'));
                },
              ),
            ],
          ),
          onTap: onTap == null ? null : () => onTap!(v.value),
        ),
    ],
  );
}

/// One contact of the person in one address book, with what it holds.
class _ContactCard extends StatelessWidget {
  const _ContactCard({required this.contact, required this.editable});

  final pb.Contact contact;
  final bool editable;

  Future<void> _delete(BuildContext context, String place) async {
    final ok = await confirm(
      context,
      title: tr('Delete the contact?', 'Удалить контакт?'),
      message: contact.accountId == phoneBookId
          ? tr(
              'It is deleted from the phone book of this device and every account it syncs with.',
              'Он удалится из телефонной книги этого устройства и всех аккаунтов, с которыми она синхронизируется.',
            )
          : tr('It is deleted from $place.', 'Он удалится из $place.'),
      action: tr('Delete', 'Удалить'),
      destructive: true,
    );
    if (!ok || !context.mounted) return;
    try {
      await context.read<ContactsCubit>().delete(contact);
      Toasts.success(tr('Deleted', 'Удалено'));
    } catch (e) {
      Toasts.error(tr('Could not delete', 'Не удалось удалить'), errorText(e));
    }
  }

  @override
  Widget build(BuildContext context) {
    final m = context.watch<MessengerCubit>().state;
    final c = contact;
    final place = sourceName(c.accountId, m);
    final name = [c.firstName, c.lastName].where((x) => x.isNotEmpty).join(' ');
    final details = [
      if (name.isNotEmpty) name,
      if (c.username.isNotEmpty) '@${c.username}',
      ...c.phones.map((v) => v.value),
      ...c.emails.map((v) => v.value),
      if (c.org.isNotEmpty) c.org,
    ].join(' · ');
    return Padding(
      padding: const EdgeInsets.only(bottom: 8),
      child: HmCard(
        padding: const EdgeInsets.fromLTRB(12, 10, 8, 10),
        child: Row(
          children: [
            Icon(sourceIcon(c.accountId, m), size: 16, color: sourceColor(c.accountId, m)),
            const SizedBox(width: 10),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(place, style: HmText.bodyStrong),
                  if (details.isNotEmpty) Text(details, style: HmText.small),
                ],
              ),
            ),
            if (editable) ...[
              HmIconButton(
                icon: Icons.edit_outlined,
                label: tr('Edit', 'Изменить'),
                dense: true,
                onPressed: () => showContactEditor(context, contact: c),
              ),
              HmIconButton(
                icon: Icons.delete_outline,
                label: tr('Delete', 'Удалить'),
                color: HmColors.error,
                dense: true,
                onPressed: () => _delete(context, place),
              ),
            ],
          ],
        ),
      ),
    );
  }
}
