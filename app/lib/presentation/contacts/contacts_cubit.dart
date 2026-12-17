import 'dart:async';

import 'package:equatable/equatable.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

import '../../data/phone_book.dart';
import '../../data/rpc/core_client.dart';
import '../../data/rpc/gen/parley.pbgrpc.dart' as pb;
import '../core/core_cubit.dart';

/// The account id of the phone book (model.PhoneBook in the core).
const phoneBookId = 'phone';

bool hasContacts(pb.Account a) => a.capabilities.contains(pb.Capability.CAPABILITY_CONTACTS);

/// Lower case, ё as е, for search.
String _fold(String s) => s.toLowerCase().replaceAll('ё', 'е');

/// Whether [p] matches what was typed: words of the name, the org or an
/// address, or digits of a phone number.
bool personMatches(pb.Person p, String query) {
  final q = _fold(query.trim());
  if (q.isEmpty) return true;
  final text = _fold([p.name, p.org, for (final e in p.emails) e.value, for (final c in p.contacts) c.username].join(' '));
  if (q.split(RegExp(r'\s+')).every(text.contains)) return true;
  final digits = q.replaceAll(RegExp(r'[^0-9]'), '');
  return digits.length >= 3 && p.phones.any((v) => v.value.replaceAll(RegExp(r'[^0-9]'), '').contains(digits));
}

class ContactsState extends Equatable {
  const ContactsState({
    this.loading = false,
    this.error,
    this.people = const [],
    this.failed = const [],
    this.sources = const [],
    this.query = '',
    this.open,
    this.phoneBook = false,
    this.rev = 0,
  });

  final bool loading;
  final String? error;
  final List<pb.Person> people;
  final List<pb.AccountError> failed;
  final List<pb.ContactSource> sources;
  final String query;

  /// The id of the person shown (desktops: beside the list).
  final String? open;

  /// Phone book sync is on (Android).
  final bool phoneBook;
  final int rev;

  List<pb.Person> get shown => query.isEmpty ? people : people.where((p) => personMatches(p, query)).toList();

  pb.Person? person(String? id) => id == null ? null : people.where((p) => p.id == id).firstOrNull;

  pb.ContactSource? source(String account) => sources.where((s) => s.accountId == account).firstOrNull;

  /// Places a new contact can be saved to.
  List<pb.ContactSource> get targets => sources.where((s) => s.editable).toList();

  ContactsState copyWith({
    bool? loading,
    String? error,
    List<pb.Person>? people,
    List<pb.AccountError>? failed,
    List<pb.ContactSource>? sources,
    String? query,
    String? open,
    bool clearOpen = false,
    bool? phoneBook,
    bool clearError = false,
  }) => ContactsState(
    loading: loading ?? this.loading,
    error: clearError ? null : error ?? this.error,
    people: people ?? this.people,
    failed: failed ?? this.failed,
    sources: sources ?? this.sources,
    query: query ?? this.query,
    open: clearOpen ? null : open ?? this.open,
    phoneBook: phoneBook ?? this.phoneBook,
    rev: rev + 1,
  );

  @override
  List<Object?> get props => [rev];
}

/// Every address book as one list of people, reloaded when one changes.
class ContactsCubit extends Cubit<ContactsState> {
  ContactsCubit(this._core) : super(const ContactsState()) {
    _coreSub = _core.stream.listen(_onCore);
    _eventSub = _core.events.listen(_onEvent);
    _onCore(_core.state);
  }

  final CoreCubit _core;
  late final StreamSubscription<CoreState> _coreSub;
  late final StreamSubscription<pb.Event> _eventSub;
  int? _session;
  Timer? _reload;
  int _gen = 0;
  Set<String> _online = {};

  pb.ParleyClient get api => _core.api;

  void _onCore(CoreState s) {
    if (!s.unlocked) {
      _session = null;
      if (state.people.isNotEmpty) emit(ContactsState(phoneBook: state.phoneBook));
      return;
    }
    if (s.conn != Conn.ready || s.session == _session) return;
    _session = s.session;
    unawaited(PhoneBookSync.enabled().then((on) => isClosed ? null : emit(state.copyWith(phoneBook: on))));
    unawaited(load());
  }

  void _onEvent(pb.Event ev) {
    if (!_core.state.unlocked) return;
    switch (ev.kind) {
      case pb.Event_Kind.KIND_CONTACTS:
        _schedule();
      case pb.Event_Kind.KIND_ACCOUNT:
        final a = ev.account;
        final online = a.status == pb.AccountStatus.ACCOUNT_STATUS_ONLINE && hasContacts(a);
        if (a.provider.isEmpty || online != _online.contains(a.id)) {
          online ? _online.add(a.id) : _online.remove(a.id);
          _schedule();
        }
      default:
    }
  }

  void _schedule() {
    _reload?.cancel();
    _reload = Timer(const Duration(milliseconds: 500), () => unawaited(load()));
  }

  Future<void> load() async {
    final gen = ++_gen;
    emit(state.copyWith(loading: true, clearError: true));
    try {
      final r = await api.contacts(pb.AccountsRequest());
      if (isClosed || gen != _gen) return;
      _online = {for (final s in r.sources) s.accountId};
      // The person shown keeps being shown when its id changed (a contact
      // joined it): follow one of its contacts.
      var open = state.open;
      final was = state.person(open);
      if (open != null && !r.people.any((p) => p.id == open) && was != null) {
        bool shares(pb.Person p) => p.contacts.any((c) => was.contacts.any((w) => w.accountId == c.accountId && w.id == c.id));
        open = r.people.where(shares).firstOrNull?.id;
      }
      emit(
        ContactsState(people: r.people, failed: r.failed, sources: r.sources, query: state.query, open: open, phoneBook: state.phoneBook, rev: state.rev + 1),
      );
    } catch (e) {
      if (!isClosed && gen == _gen) emit(state.copyWith(loading: false, error: errorText(e)));
    }
  }

  void search(String q) => emit(state.copyWith(query: q));

  void openPerson(String? id) => emit(id == null ? state.copyWith(clearOpen: true) : state.copyWith(open: id));

  /// Saves a change of one contact.
  Future<pb.Contact> save(pb.Contact c) async {
    final out = await api.saveContact(c);
    await load();
    return out;
  }

  /// Creates [c] in each of [accounts]; returns what failed.
  Future<pb.CreateContactReply> create(pb.Contact c, List<String> accounts) async {
    final out = await api.createContact(pb.CreateContactRequest(contact: c, accountIds: accounts));
    await load();
    if (out.saved.isNotEmpty) {
      final s = out.saved.first;
      final p = state.people.where((p) => p.contacts.any((x) => x.accountId == s.accountId && x.id == s.id)).firstOrNull;
      if (p != null) openPerson(p.id);
    }
    return out;
  }

  Future<void> delete(pb.Contact c) async {
    await api.deleteContact(pb.DeleteContactRequest(accountId: c.accountId, id: c.id));
    await load();
  }

  /// Turns phone book sync on or off (Android); false when the permission
  /// was refused.
  Future<bool> setPhoneBook(bool on) async {
    if (on) {
      final ok = await PhoneBookSync.enable();
      if (isClosed) return ok;
      emit(state.copyWith(phoneBook: ok));
      if (ok) _schedule();
      return ok;
    }
    await PhoneBookSync.disable();
    if (!isClosed) {
      emit(state.copyWith(phoneBook: false));
      _schedule();
    }
    return true;
  }

  @override
  Future<void> close() async {
    await _coreSub.cancel();
    await _eventSub.cancel();
    _reload?.cancel();
    return super.close();
  }
}
