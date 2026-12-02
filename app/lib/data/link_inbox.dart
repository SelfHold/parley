import 'dart:async';

import 'package:flutter/services.dart';

/// Links the system hands to the app: `parley tg://join?invite=…` on Linux
/// (also forwarded from a second launch to the running window), a VIEW
/// intent on Android. The native side keeps them until the app takes them
/// ("take"), and calls "changed" when a new one arrives.
class LinkInbox {
  LinkInbox._();

  static final instance = LinkInbox._();

  static const _ch = MethodChannel('dev.selfhold.parley/links');

  void Function(Uri)? _handler;

  /// Hands every link, those that came before too, to [handler].
  void listen(void Function(Uri) handler) {
    _handler = handler;
    _ch.setMethodCallHandler((call) async {
      if (call.method == 'changed') await _take();
    });
    unawaited(_take());
  }

  Future<void> _take() async {
    List<String>? links;
    try {
      links = await _ch.invokeListMethod<String>('take');
    } on MissingPluginException {
      return; // no native side (tests, other platforms)
    } on PlatformException {
      return;
    }
    for (final l in links ?? const <String>[]) {
      final uri = Uri.tryParse(l.trim());
      if (uri != null && uri.scheme.isNotEmpty) _handler?.call(uri);
    }
  }
}
