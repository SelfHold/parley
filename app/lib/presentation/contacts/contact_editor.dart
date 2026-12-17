import 'package:flutter/material.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

import '../../core/i18n.dart';
import '../../core/theme/colors.dart';
import '../../core/theme/layout.dart';
import '../../core/theme/typography.dart';
import '../../data/rpc/core_client.dart';
import '../../data/rpc/gen/parley.pbgrpc.dart' as pb;
import '../common/hm.dart';
import '../core/messenger_cubit.dart';
import 'contacts_cubit.dart';
import 'sources.dart';

/// Opens the editor: a change of [contact] in its own address book, or a
/// new contact (prefilled from [from], a person to add to more places)
/// saved to the places the user ticks.
Future<void> showContactEditor(BuildContext context, {pb.Contact? contact, pb.Person? from}) {
  final cubit = context.read<ContactsCubit>();
  final m = context.read<MessengerCubit>();
  return showHmModal<void>(
    context,
    title: contact != null
        ? tr('Edit contact', 'Изменить контакт')
        : from != null
        ? tr('Save to more places', 'Сохранить ещё куда-то')
        : tr('New contact', 'Новый контакт'),
    size: HmModalSize.lg,
    body: (ctx) => MultiBlocProvider(
      providers: [
        BlocProvider.value(value: cubit),
        BlocProvider.value(value: m),
      ],
      child: _Editor(contact: contact, from: from),
    ),
  );
}

/// What a place keeps of the contact being written: nothing when it
/// cannot take it, notes on what it drops.
({String? refuse, List<String> drops}) fitOf(pb.ContactRules r, {required int phones, required bool emails, required bool org, required bool isNew}) {
  if (isNew && r.needsPhone && phones == 0) return (refuse: tr('needs a phone number', 'нужен номер телефона'), drops: const []);
  return (
    refuse: null,
    drops: [
      if (r.onePhone && phones > 1) tr('only the first number', 'только первый номер'),
      if (r.noEmails && emails) tr('no e-mail', 'без почты'),
      if (r.noOrg && org) tr('no organization', 'без организации'),
    ],
  );
}

class _Editor extends StatefulWidget {
  const _Editor({this.contact, this.from});

  final pb.Contact? contact;
  final pb.Person? from;

  @override
  State<_Editor> createState() => _EditorState();
}

class _EditorState extends State<_Editor> {
  final _first = TextEditingController();
  final _last = TextEditingController();
  final _org = TextEditingController();
  final List<TextEditingController> _phones = [];
  final List<TextEditingController> _emails = [];
  // Labels the source gave, kept for the values in their place.
  final List<String> _phoneLabels = [];
  final List<String> _emailLabels = [];
  final Set<String> _to = {};
  String? _error;
  Map<String, String> _failed = {};
  bool _saving = false;

  bool get _isNew => widget.contact == null;

  /// Places that already hold the person (adding to more places).
  late final Set<String> _has = {for (final c in widget.from?.contacts ?? const <pb.Contact>[]) c.accountId};

  @override
  void initState() {
    super.initState();
    final c = widget.contact;
    final p = widget.from;
    if (c != null) {
      _first.text = c.firstName;
      _last.text = c.lastName;
      _org.text = c.org;
      for (final v in c.phones) {
        _phones.add(TextEditingController(text: v.value));
        _phoneLabels.add(v.label);
      }
      for (final v in c.emails) {
        _emails.add(TextEditingController(text: v.value));
        _emailLabels.add(v.label);
      }
    } else if (p != null) {
      final named = p.contacts.where((c) => c.firstName.isNotEmpty || c.lastName.isNotEmpty).firstOrNull;
      _first.text = named?.firstName ?? p.name;
      _last.text = named?.lastName ?? '';
      _org.text = p.org;
      for (final v in p.phones) {
        _phones.add(TextEditingController(text: v.value));
        _phoneLabels.add(v.label);
      }
      for (final v in p.emails) {
        _emails.add(TextEditingController(text: v.value));
        _emailLabels.add(v.label);
      }
    }
    for (final c in [_first, _last, _org, ..._phones, ..._emails]) {
      c.addListener(_changed);
    }
    if (_phones.isEmpty) _addValue(_phones, _phoneLabels);
    if (_emails.isEmpty) _addValue(_emails, _emailLabels);
    if (_isNew) {
      // The first place that takes any contact, unless the person is there.
      final first = _targets.where((t) => !t.rules.needsPhone).firstOrNull ?? _targets.firstOrNull;
      if (first != null) _to.add(first.accountId);
    }
  }

  List<pb.ContactSource> get _targets => context.read<ContactsCubit>().state.targets.where((t) => !_has.contains(t.accountId)).toList();

  // What the places keep follows what is typed.
  void _changed() => setState(() {});

  void _addValue(List<TextEditingController> list, List<String> labels) {
    final c = TextEditingController();
    c.addListener(_changed);
    list.add(c);
    labels.add('');
  }

  @override
  void dispose() {
    for (final c in [_first, _last, _org, ..._phones, ..._emails]) {
      c.dispose();
    }
    super.dispose();
  }

  List<pb.ContactValue> _values(List<TextEditingController> list, List<String> labels) => [
    for (final (i, c) in list.indexed)
      if (c.text.trim().isNotEmpty) pb.ContactValue(value: c.text.trim(), label: labels[i]),
  ];

  pb.Contact _contact() => pb.Contact(
    accountId: widget.contact?.accountId ?? '',
    id: widget.contact?.id ?? '',
    firstName: _first.text.trim(),
    lastName: _last.text.trim(),
    org: _org.text.trim(),
    phones: _values(_phones, _phoneLabels),
    emails: _values(_emails, _emailLabels),
    userId: widget.contact?.userId ?? '',
    username: widget.contact?.username ?? '',
  );

  ({String? refuse, List<String> drops}) _fit(pb.ContactSource s, pb.Contact c) =>
      fitOf(s.rules, phones: c.phones.length, emails: c.emails.isNotEmpty, org: c.org.isNotEmpty, isNew: _isNew);

  Future<void> _save() async {
    final c = _contact();
    if (c.firstName.isEmpty && c.lastName.isEmpty && c.org.isEmpty && c.phones.isEmpty && c.emails.isEmpty) {
      setState(() => _error = tr('Give a name, a number or an address.', 'Укажите имя, номер или адрес.'));
      return;
    }
    final cubit = context.read<ContactsCubit>();
    final m = context.read<MessengerCubit>().state;
    if (_isNew) {
      final to = _targets.where((t) => _to.contains(t.accountId)).toList();
      if (to.isEmpty) {
        setState(() => _error = tr('Choose where to save it.', 'Выберите, куда сохранить.'));
        return;
      }
      final refused = [
        for (final t in to)
          if (_fit(t, c).refuse case final why?) '${sourceName(t.accountId, m)}: $why',
      ];
      if (refused.isNotEmpty) {
        setState(() => _error = refused.join('\n'));
        return;
      }
    }
    setState(() {
      _saving = true;
      _error = null;
      _failed = {};
    });
    try {
      if (!_isNew) {
        await cubit.save(c);
        if (!mounted) return;
        Toasts.success(tr('Saved', 'Сохранено'));
        Navigator.pop(context);
        return;
      }
      final r = await cubit.create(c, [
        for (final t in _targets)
          if (_to.contains(t.accountId)) t.accountId,
      ]);
      if (!mounted) return;
      final saved = [for (final s in r.saved) sourceName(s.accountId, m)];
      if (r.failed.isEmpty) {
        Toasts.success(tr('Saved', 'Сохранено'), saved.join(', '));
        Navigator.pop(context);
        return;
      }
      // What was saved stays; the places that failed stay ticked to retry.
      setState(() {
        _to.removeWhere((a) => r.saved.any((s) => s.accountId == a));
        _has.addAll(r.saved.map((s) => s.accountId));
        _failed = {for (final f in r.failed) f.accountId: f.error};
        if (saved.isNotEmpty) _error = '${tr('Saved to', 'Сохранено в')}: ${saved.join(', ')}';
      });
    } catch (e) {
      if (mounted) setState(() => _error = errorText(e));
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  Widget _valueList(String label, List<TextEditingController> list, List<String> labels, TextInputType keyboard, String add) {
    return HmFormField(
      label: label,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          for (final (i, c) in list.indexed)
            Padding(
              padding: const EdgeInsets.only(bottom: 6),
              child: Row(
                children: [
                  Expanded(
                    child: HmTextField(label: label, showLabel: false, controller: c, keyboard: keyboard, placeholder: labels[i].isEmpty ? null : labels[i]),
                  ),
                  if (list.length > 1)
                    HmIconButton(
                      icon: Icons.close,
                      label: tr('Remove', 'Убрать'),
                      dense: true,
                      onPressed: () => setState(() {
                        list.removeAt(i).dispose();
                        labels.removeAt(i);
                      }),
                    ),
                ],
              ),
            ),
          Align(
            alignment: Alignment.centerLeft,
            child: HmButton(add, variant: HmVariant.neutral, small: true, icon: Icons.add, onPressed: () => setState(() => _addValue(list, labels))),
          ),
        ],
      ),
    );
  }

  Widget _where(MessengerState m, pb.Contact c) {
    final s = context.watch<ContactsCubit>().state;
    if (!_isNew) {
      final src = s.source(widget.contact!.accountId);
      final fit = src == null ? null : _fit(src, c);
      return HmField(
        tr('Saved in', 'Где хранится'),
        Row(
          children: [
            Icon(sourceIcon(widget.contact!.accountId, m), size: 14, color: sourceColor(widget.contact!.accountId, m)),
            const SizedBox(width: 6),
            Expanded(child: Text([sourceName(widget.contact!.accountId, m), if (fit != null && fit.drops.isNotEmpty) fit.drops.join(', ')].join(' · '))),
          ],
        ),
        mono: false,
      );
    }
    final targets = _targets;
    if (targets.isEmpty) {
      return HmBanner(
        tr(
          'There is nowhere to save a contact: add a Google or Telegram account, or turn on the phone book.',
          'Контакт некуда сохранить: добавьте аккаунт Google или Telegram или включите телефонную книгу.',
        ),
        tone: HmTone.warning,
      );
    }
    final mirrored = s.phoneBook && !_to.contains(phoneBookId) && !_has.contains(phoneBookId);
    return HmFormField(
      label: tr('Save to', 'Сохранить в'),
      required: true,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          for (final t in targets) ...[
            HmCheckRow(
              label: sourceName(t.accountId, m),
              value: _to.contains(t.accountId),
              onChanged: (on) => setState(() => on ? _to.add(t.accountId) : _to.remove(t.accountId)),
            ),
            if (_note(t, c) case final note?)
              Padding(
                padding: const EdgeInsets.only(left: 28, bottom: 4),
                child: Text(note.$1, style: HmText.small.copyWith(color: note.$2)),
              ),
          ],
          if (mirrored)
            Padding(
              padding: const EdgeInsets.only(top: 4),
              child: Text(
                tr(
                  'Phone book sync is on: people with a number or an address also show in the phone book.',
                  'Синхронизация с телефонной книгой включена: люди с номером или адресом видны и в ней.',
                ),
                style: HmText.small,
              ),
            ),
        ],
      ),
    );
  }

  /// A line under a place: why it fails, what it drops, or the error it gave.
  (String, Color)? _note(pb.ContactSource t, pb.Contact c) {
    if (_failed[t.accountId] case final err?) return (err, HmColors.error);
    if (!_to.contains(t.accountId)) return null;
    final fit = _fit(t, c);
    if (fit.refuse != null) return (fit.refuse!, HmColors.error);
    if (fit.drops.isNotEmpty) return ('${tr('Keeps', 'Сохранит')}: ${fit.drops.join(', ')}', HmColors.warning);
    return null;
  }

  @override
  Widget build(BuildContext context) {
    final hm = Hm.of(context);
    final m = context.watch<MessengerCubit>().state;
    final c = _contact();
    final names = [
      HmTextField(label: tr('First name', 'Имя'), controller: _first, autofocus: _isNew && widget.from == null),
      HmTextField(label: tr('Last name', 'Фамилия'), controller: _last),
    ];
    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (hm.mobile) ...[
          names[0],
          SizedBox(height: hm.gapSm),
          names[1],
        ] else
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(child: names[0]),
              SizedBox(width: hm.gapSm),
              Expanded(child: names[1]),
            ],
          ),
        SizedBox(height: hm.gapSm),
        HmTextField(label: tr('Organization', 'Организация'), controller: _org),
        SizedBox(height: hm.gapSm),
        _valueList(tr('Phone', 'Телефон'), _phones, _phoneLabels, TextInputType.phone, tr('Add a number', 'Добавить номер')),
        SizedBox(height: hm.gapSm),
        _valueList(tr('E-mail', 'Почта'), _emails, _emailLabels, TextInputType.emailAddress, tr('Add an address', 'Добавить адрес')),
        SizedBox(height: hm.gapMd),
        _where(m, c),
        if (_error != null) ...[SizedBox(height: hm.gapSm), HmBanner(_error!, tone: _failed.isEmpty ? HmTone.error : HmTone.warning)],
        SizedBox(height: hm.gapMd),
        Row(
          mainAxisAlignment: MainAxisAlignment.end,
          children: [
            HmButton(tr('Cancel', 'Отмена'), variant: HmVariant.neutral, onPressed: () => Navigator.pop(context)),
            const SizedBox(width: 8),
            HmButton(tr('Save', 'Сохранить'), variant: HmVariant.primary, loading: _saving, onPressed: _saving ? null : _save),
          ],
        ),
      ],
    );
  }
}
