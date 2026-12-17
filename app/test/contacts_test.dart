import 'package:flutter_test/flutter_test.dart';
import 'package:parley/data/rpc/gen/parley.pb.dart' as pb;
import 'package:parley/presentation/contacts/contact_editor.dart';
import 'package:parley/presentation/contacts/contacts_cubit.dart';

void main() {
  final anna = pb.Person(
    id: 'g/people/c1',
    name: 'Anna Petrova',
    org: 'Example Ltd',
    phones: [pb.ContactValue(value: '+7 916 123-45-67')],
    emails: [pb.ContactValue(value: 'anna@example.com')],
    contacts: [pb.Contact(accountId: 't', id: 'u1', username: 'anna_p')],
  );

  test('search by name, org, address, username and phone digits', () {
    expect(personMatches(anna, ''), isTrue);
    expect(personMatches(anna, 'petrova anna'), isTrue);
    expect(personMatches(anna, 'EXAMPLE'), isTrue);
    expect(personMatches(anna, 'anna@'), isTrue);
    expect(personMatches(anna, 'anna_p'), isTrue);
    expect(personMatches(anna, '916123'), isTrue);
    expect(personMatches(anna, '916 12'), isTrue);
    expect(personMatches(anna, '12'), isFalse); // too few digits
    expect(personMatches(anna, 'boris'), isFalse);
  });

  test('ё and е match each other', () {
    final p = pb.Person(name: 'Семён');
    expect(personMatches(p, 'семен'), isTrue);
  });

  test('what a place keeps of a new contact', () {
    final tg = pb.ContactRules(needsPhone: true, onePhone: true, noEmails: true, noOrg: true);
    expect(fitOf(tg, phones: 0, emails: true, org: false, isNew: true).refuse, isNotNull);
    // A change of a Telegram contact needs no number: it is found by its user.
    expect(fitOf(tg, phones: 0, emails: false, org: false, isNew: false).refuse, isNull);
    final f = fitOf(tg, phones: 2, emails: true, org: true, isNew: true);
    expect(f.refuse, isNull);
    expect(f.drops, hasLength(3));
    final google = fitOf(pb.ContactRules(), phones: 2, emails: true, org: true, isNew: true);
    expect(google.refuse, isNull);
    expect(google.drops, isEmpty);
  });
}
