import 'package:flutter/material.dart';

import '../../core/i18n.dart';
import '../../core/theme/colors.dart';
import '../../data/rpc/gen/parley.pbgrpc.dart' as pb;
import '../accounts/providers.dart';
import '../core/messenger_cubit.dart';
import '../mail/mail_screen.dart' show accountName;
import 'contacts_cubit.dart';

/// How a place contacts come from is named and marked: an account, or
/// the phone book.

pb.Account? sourceAccount(String id, MessengerState m) => m.accounts.where((a) => a.id == id).firstOrNull;

String sourceName(String id, MessengerState m) {
  if (id == phoneBookId) return tr('Phone book', 'Телефонная книга');
  final a = sourceAccount(id, m);
  if (a == null) return id;
  final name = accountName(a);
  final kind = providerName(a.provider, null);
  return name.toLowerCase().contains(kind.toLowerCase()) ? name : '$kind · $name';
}

IconData sourceIcon(String id, MessengerState m) => id == phoneBookId ? Icons.smartphone_outlined : providerIcon(sourceAccount(id, m)?.provider ?? '');

Color sourceColor(String id, MessengerState m) => id == phoneBookId ? HmColors.text : providerColor(sourceAccount(id, m)?.provider ?? '');
