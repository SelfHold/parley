import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:webview_flutter/webview_flutter.dart';

import '../../core/i18n.dart';
import '../../core/theme/colors.dart';
import '../../core/theme/typography.dart';
import '../../data/rpc/gen/parley.pbgrpc.dart' as pb;
import '../common/hm.dart';

/// Whether this platform can show a sign-in page inside the app.
bool get webSignInSupported => Platform.isAndroid || Platform.isIOS || Platform.isMacOS;

/// Opens the service's sign-in page and returns the field values it
/// collects ([pb.WebSignIn]), or null when the user goes back.
Future<Map<String, String>?> showWebSignIn(BuildContext context, pb.WebSignIn web, String title) => Navigator.of(context).push(
  MaterialPageRoute<Map<String, String>>(
    builder: (_) => _WebSignInPage(web: web, title: title),
  ),
);

class _WebSignInPage extends StatefulWidget {
  const _WebSignInPage({required this.web, required this.title});

  final pb.WebSignIn web;
  final String title;

  @override
  State<_WebSignInPage> createState() => _WebSignInPageState();
}

class _WebSignInPageState extends State<_WebSignInPage> {
  final _cookies = WebViewCookieManager();
  late final WebViewController _web;
  Timer? _tick;
  bool _loading = true;
  bool _checking = false;
  bool _done = false;

  @override
  void initState() {
    super.initState();
    _web = WebViewController()
      ..setJavaScriptMode(JavaScriptMode.unrestricted)
      ..setBackgroundColor(HmColors.bg)
      ..setNavigationDelegate(
        NavigationDelegate(
          // Links to the service's own app (slack://…) lead nowhere here.
          onNavigationRequest: (r) {
            final scheme = Uri.tryParse(r.url)?.scheme ?? '';
            return scheme == 'http' || scheme == 'https' || scheme == 'about' ? NavigationDecision.navigate : NavigationDecision.prevent;
          },
          onPageStarted: (_) => _setLoading(true),
          onPageFinished: (_) {
            _setLoading(false);
            _check();
          },
        ),
      );
    if (widget.web.userAgent.isNotEmpty) _web.setUserAgent(widget.web.userAgent);
    _start();
  }

  /// Starts signed out: a session left from an earlier sign-in would
  /// otherwise be taken again, whoever signs in now.
  Future<void> _start() async {
    await _cookies.clearCookies();
    await _web.clearLocalStorage();
    await _web.loadRequest(Uri.parse(widget.web.url));
    // Single-page clients write their storage after the page has loaded.
    _tick = Timer.periodic(const Duration(seconds: 1), (_) => _check());
  }

  void _setLoading(bool v) {
    if (mounted && _loading != v) setState(() => _loading = v);
  }

  @override
  void dispose() {
    _tick?.cancel();
    super.dispose();
  }

  Future<void> _check() async {
    if (_checking || _done) return;
    _checking = true;
    try {
      final values = webSignInValues(await _web.runJavaScriptReturningResult(widget.web.script));
      if (values == null || values.isEmpty) return;
      final want = widget.web.cookies;
      if (want.isNotEmpty) {
        final got = {for (final c in await _cookies.getCookies(domain: Uri.parse(widget.web.cookieUrl))) c.name: c.value};
        for (final e in want.entries) {
          final v = got[e.key] ?? '';
          if (v.isEmpty) return;
          values[e.value] = v;
        }
      }
      if (!mounted || _done) return;
      _done = true;
      _tick?.cancel();
      Navigator.of(context).pop(values);
    } catch (_) {
      // The page is between loads; the next tick tries again.
    } finally {
      _checking = false;
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    backgroundColor: HmColors.bg,
    body: SafeArea(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Container(
            height: 56,
            padding: const EdgeInsets.symmetric(horizontal: 8),
            decoration: const BoxDecoration(
              color: HmColors.surface,
              border: Border(bottom: BorderSide(color: HmColors.border)),
            ),
            child: Row(
              children: [
                HmIconButton(icon: Icons.arrow_back, label: tr('Back', 'Назад'), onPressed: () => Navigator.of(context).maybePop()),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(widget.title, style: HmText.bodyStrong, overflow: TextOverflow.ellipsis),
                ),
                if (_loading)
                  const Padding(
                    padding: EdgeInsets.all(12),
                    child: SizedBox.square(dimension: 16, child: HmSpinner()),
                  ),
                HmIconButton(icon: Icons.refresh, label: tr('Reload', 'Обновить'), onPressed: _web.reload),
              ],
            ),
          ),
          Expanded(child: WebViewWidget(controller: _web)),
        ],
      ),
    ),
  );
}

/// The script's answer as field values; Android hands it over
/// JSON-encoded once more.
@visibleForTesting
Map<String, String>? webSignInValues(Object? r) {
  Object? v = r;
  for (var i = 0; i < 2 && v is String; i++) {
    try {
      v = jsonDecode(v);
    } on FormatException {
      return null;
    }
  }
  if (v is! Map) return null;
  return {
    for (final e in v.entries)
      if (e.value is String && (e.value as String).isNotEmpty) '${e.key}': e.value as String,
  };
}
