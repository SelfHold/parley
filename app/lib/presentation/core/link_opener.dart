import 'dart:async';

import 'package:flutter/material.dart';
import 'package:grpc/grpc.dart';

import '../../core/desktop/desktop_window.dart';
import '../../core/i18n.dart';
import '../../core/theme/typography.dart';
import '../../data/link_inbox.dart';
import '../../data/rpc/core_client.dart';
import '../../data/rpc/gen/parley.pbgrpc.dart' as pb;
import '../accounts/providers.dart';
import '../chats/chats_screen.dart' show openChat;
import '../chats/profile_view.dart' show members;
import '../common/hm.dart';
import '../shell/app_shell.dart' show AppShell, Section;
import 'core_cubit.dart';
import 'messenger_cubit.dart';

/// Opens messengers' own links inside the app (CAPABILITY_LINKS: Telegram's
/// tg:// and t.me): the chat when the account can open it, else the chat to
/// join, after asking. Links come from the system ([LinkInbox]: the app is
/// the tg:// handler) and from taps in the app ([messengerLinks]).
class LinkOpener {
  LinkOpener(this._core, this._messenger, this._nav) {
    messengerLinks = (uri) => open(uri);
    LinkInbox.instance.listen((uri) => unawaited(open(uri, external: true)));
  }

  final CoreCubit _core;
  final MessengerCubit _messenger;
  final GlobalKey<NavigatorState> _nav;

  /// How long a link waits for its account to come online.
  static const _onlineWait = Duration(seconds: 20);

  /// Opens [uri] when an account's messenger owns it and tells whether it
  /// did. A link from the system ([external]) waits until the vault is
  /// unlocked; one no account owns gets a message instead of the browser
  /// (the system sent it here, not to the browser).
  Future<bool> open(Uri uri, {bool external = false}) async {
    if (external) {
      unawaited(DesktopWindow.instance.show());
      if (!await _ready()) return true;
    } else if (!_core.state.unlocked) {
      return false;
    }
    final url = uri.toString();
    List<String> owners;
    try {
      owners = (await _core.api.linkAccounts(pb.LinkRequest(url: url))).accountIds;
    } catch (_) {
      owners = const [];
    }
    if (owners.isEmpty) {
      if (!external && uri.scheme != 'tg') return false;
      Toasts.error(
        tr('No account opens this link', 'Ни один аккаунт не открывает эту ссылку'),
        tr('Add a Telegram account in Accounts to open Telegram links.', 'Добавьте аккаунт Telegram в «Аккаунтах», чтобы открывать ссылки Telegram.'),
      );
      return true;
    }
    final found = await Future.wait(owners.map((a) => _resolve(a, url)));
    final chat = found.where((r) => r.target?.hasChat() ?? false).firstOrNull;
    if (chat != null) {
      _show(chat.target!.chat, message: chat.target!.messageId);
      return true;
    }
    final joinable = found.where((r) => r.target != null).toList();
    if (joinable.isEmpty) {
      final err = found.first.error!;
      Toasts.error(tr('Could not open the link', 'Не удалось открыть ссылку'), _errorText(err));
      return true;
    }
    final pick = joinable.length == 1 ? joinable.first : await _pickAccount(joinable);
    if (pick != null) await _join(pick.account, pick.target!, url, several: owners.length > 1);
    return true;
  }

  /// Waits until the vault is unlocked and the accounts are loaded; false
  /// when the app closes first.
  Future<bool> _ready() async {
    try {
      if (!_core.state.unlocked) await _core.stream.firstWhere((s) => s.unlocked);
      if (_messenger.state.accounts.isEmpty) {
        await _messenger.stream.firstWhere((s) => s.accounts.isNotEmpty).timeout(const Duration(seconds: 10));
      }
      return true;
    } on TimeoutException {
      return true; // no accounts: open() says so
    } on StateError {
      return false; // the stream closed
    }
  }

  /// What [url] names for [account]; an account still connecting is waited
  /// for once.
  Future<_Found> _resolve(String account, String url) async {
    for (var attempt = 0; ; attempt++) {
      try {
        final t = await _core.api.openLink(pb.LinkRequest(accountId: account, url: url));
        return (account: account, target: t, error: null);
      } on GrpcError catch (e) {
        if (e.code != StatusCode.unavailable || attempt > 0 || !await _online(account)) {
          return (account: account, target: null, error: e);
        }
      } catch (e) {
        return (account: account, target: null, error: e);
      }
    }
  }

  /// Waits until [account] is online; false when it does not come in time.
  Future<bool> _online(String account) async {
    bool on(MessengerState s) => s.account(account)?.status == pb.AccountStatus.ACCOUNT_STATUS_ONLINE;
    if (on(_messenger.state)) return true;
    try {
      await _messenger.stream.firstWhere(on).timeout(_onlineWait);
      return true;
    } catch (_) {
      return false;
    }
  }

  String _errorText(Object e) {
    if (e is GrpcError) {
      switch (e.code) {
        case StatusCode.notFound:
          return tr('The link is invalid or has expired.', 'Ссылка неверна или устарела.');
        case StatusCode.unavailable:
          return tr('The account is offline.', 'Аккаунт не в сети.');
        default:
      }
    }
    return errorText(e);
  }

  String _accountName(String id) {
    final a = _messenger.state.account(id);
    if (a == null) return id;
    return a.name.isNotEmpty ? a.name : a.login;
  }

  /// Asks which account joins (several accounts of the messenger).
  Future<_Found?> _pickAccount(List<_Found> options) async {
    final context = _nav.currentContext;
    if (context == null) return null;
    return showHmModal<_Found>(
      context,
      title: tr('Join with which account?', 'Каким аккаунтом вступить?'),
      size: HmModalSize.sm,
      body: (ctx) => Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          for (final o in options)
            HmListItem(
              leading: HmAvatar(
                label: _accountName(o.account),
                icon: providerIcon(_messenger.state.account(o.account)?.provider ?? ''),
                color: providerColor(_messenger.state.account(o.account)?.provider ?? ''),
              ),
              title: Text(_accountName(o.account)),
              subtitle: Text(_messenger.state.account(o.account)?.login ?? '', style: HmText.small),
              onTap: () => Navigator.of(ctx).pop(o),
            ),
        ],
      ),
    );
  }

  /// Shows what the link invites to and joins when the user agrees.
  Future<void> _join(String account, pb.LinkTarget t, String url, {required bool several}) async {
    final context = _nav.currentContext;
    if (context == null || !context.mounted) return;
    final channel = t.kind == pb.ChatKind.CHAT_KIND_CHANNEL;
    final title = t.title.isNotEmpty ? t.title : tr('this chat', 'этот чат');
    final lines = [
      if (t.members > 0) '${t.members} ${members(t.members, channel: channel)}',
      if (t.about.isNotEmpty) t.about,
      if (t.request) tr('The admins approve new members: joining sends them a request.', 'Новых участников одобряют админы: вступление отправит им заявку.'),
      if (several) tr('Account: ${_accountName(account)}', 'Аккаунт: ${_accountName(account)}'),
    ];
    final ok = await confirm(
      context,
      title: channel ? tr('Join the channel “$title”?', 'Подписаться на канал «$title»?') : tr('Join the group “$title”?', 'Вступить в группу «$title»?'),
      message: lines.isEmpty ? tr('You are not in this chat yet.', 'Вы пока не в этом чате.') : lines.join('\n\n'),
      action: t.request ? tr('Send a request', 'Отправить заявку') : (channel ? tr('Subscribe', 'Подписаться') : tr('Join', 'Вступить')),
    );
    if (!ok) return;
    try {
      final r = await _core.api.joinLink(pb.LinkRequest(accountId: account, url: url));
      if (r.hasChat()) {
        _show(r.chat);
      } else if (r.request) {
        Toasts.success(tr('Request sent', 'Заявка отправлена'), tr('The admins of “$title” decide on it.', 'Её рассмотрят админы «$title».'));
      }
    } catch (e) {
      Toasts.error(tr('Could not join', 'Не удалось вступить'), _errorText(e));
    }
  }

  /// Opens a chat in the chat list, at [message] when a link names one.
  void _show(pb.Chat c, {String message = ''}) {
    _messenger.upsertChat(c);
    if (message.isNotEmpty) _messenger.showMessage(chatKey(c), message);
    AppShell.requests.add(Section.chats);
    final context = _nav.currentContext;
    if (context != null && context.mounted) {
      openChat(context, chatKey(c));
    } else {
      _messenger.openChat(chatKey(c));
    }
  }

  void close() {
    messengerLinks = null;
  }
}

typedef _Found = ({String account, pb.LinkTarget? target, Object? error});
