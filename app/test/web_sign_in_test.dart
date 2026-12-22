import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:parley/presentation/accounts/web_sign_in.dart';

void main() {
  test('script answers', () {
    const obj = '{"token":"xoxc-1","workspace":"https://acme.slack.com/","empty":""}';
    final want = {'token': 'xoxc-1', 'workspace': 'https://acme.slack.com/'};
    expect(webSignInValues(obj), want); // WebKit: the string itself
    expect(webSignInValues(jsonEncode(obj)), want); // Android: JSON-encoded
    expect(webSignInValues(null), isNull);
    expect(webSignInValues('null'), isNull);
    expect(webSignInValues('not json'), isNull);
    expect(webSignInValues(42), isNull);
  });
}
