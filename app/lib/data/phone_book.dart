import 'dart:io';

import 'package:flutter/services.dart';

/// Phone book sync (Android only, `PhoneBook.kt`): when on, the core reads
/// and edits the phone's contacts and keeps the people only Parley's
/// accounts know in it, under Parley's own account.
class PhoneBookSync {
  static const _ch = MethodChannel('dev.selfhold.parley/contacts');

  /// The platform has a phone book.
  static bool get available => Platform.isAndroid;

  /// Whether it is on (and still allowed).
  static Future<bool> enabled() async {
    if (!available) return false;
    try {
      final r = await _ch.invokeMapMethod<String, bool>('state');
      return r?['enabled'] ?? false;
    } catch (_) {
      return false;
    }
  }

  /// Asks for the contacts permission when needed; true when it is on.
  static Future<bool> enable() async => await _ch.invokeMethod<bool>('enable') ?? false;

  /// Turns it off: Parley's entries leave the phone book.
  static Future<void> disable() => _ch.invokeMethod('disable');
}
