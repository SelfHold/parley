import 'dart:ui' as ui;

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_widget_from_html_core/flutter_widget_from_html_core.dart';

import '../../core/theme/colors.dart';
import '../../core/theme/typography.dart';
import 'links.dart';

/// Loads the content of a media ref; null when it cannot be had.
typedef MediaLoader = Future<Uint8List?> Function(String ref);

/// The scheme of the pictures that came with a message (see richtext.SanitizeHTML).
const mailMediaScheme = 'parley-media:';

/// The media ref of a picture's address; null when it is not a part of the message.
String? mailMediaRef(String url) {
  if (!url.startsWith(mailMediaScheme)) return null;
  try {
    return Uri.decodeQueryComponent(url.substring(mailMediaScheme.length));
  } catch (_) {
    return null; // a broken escape
  }
}

/// Whether the sender chose colours or pictures, which are made for a white page.
bool needsPaper(String html) => RegExp(r'color[:=]|<img', caseSensitive: false).hasMatch(html);

/// The sanitized HTML of a message. Nothing is loaded from the network or the
/// disk: pictures come from [load] (or are inside the HTML), links open outside.
class HmMailHtml extends StatelessWidget {
  const HmMailHtml(this.html, {super.key, required this.account, required this.load});

  final String html;
  final String account;
  final MediaLoader load;

  @override
  Widget build(BuildContext context) {
    final paper = needsPaper(html);
    final fg = paper ? HmColors.onPaper : HmColors.text;
    final body = HtmlWidget(
      html,
      key: ValueKey((account, html)),
      factoryBuilder: () => _MailFactory(account, load),
      textStyle: HmText.body.copyWith(color: fg, height: 1.5),
      customStylesBuilder: (e) => switch (e.localName) {
        'a' => {'color': paper ? _css(HmColors.active) : _css(HmColors.accent)},
        // A picture on the text's baseline fails the layout of a table cell.
        'img' => {'vertical-align': 'bottom'},
        _ => null,
      },
      onTapUrl: (url) async {
        final uri = Uri.tryParse(url);
        if (uri != null) await openLink(uri);
        return true; // never the package's own handling
      },
      onErrorBuilder: (_, _, _) => const SizedBox.shrink(),
    );
    if (!paper) return body;
    // Mail is designed about 600 px wide; tables would stretch over a wide window.
    return Align(
      alignment: Alignment.topLeft,
      child: Container(
        constraints: const BoxConstraints(maxWidth: 680),
        padding: const EdgeInsets.all(16),
        decoration: BoxDecoration(color: HmColors.paper, borderRadius: BorderRadius.circular(4)),
        child: body,
      ),
    );
  }

  static String _css(Color c) => '#${(c.toARGB32() & 0xFFFFFF).toRadixString(16).padLeft(6, '0')}';
}

class _MailFactory extends WidgetFactory {
  _MailFactory(this.account, this.load);

  final String account;
  final MediaLoader load;

  @override
  ImageProvider? imageProviderFromNetwork(String url) {
    final ref = mailMediaRef(url);
    return ref == null ? null : MailImage(account, ref, load);
  }

  @override
  ImageProvider? imageProviderFromAsset(String url) => null;

  @override
  ImageProvider? imageProviderFromFileUri(String url) => null;
}

/// A picture of a message, fetched through the core.
@immutable
class MailImage extends ImageProvider<MailImage> {
  const MailImage(this.account, this.ref, this.load);

  final String account;
  final String ref;
  final MediaLoader load;

  @override
  Future<MailImage> obtainKey(ImageConfiguration configuration) => SynchronousFuture(this);

  @override
  ImageStreamCompleter loadImage(MailImage key, ImageDecoderCallback decode) => MultiFrameImageStreamCompleter(codec: _codec(key, decode), scale: 1);

  Future<ui.Codec> _codec(MailImage key, ImageDecoderCallback decode) async {
    try {
      final data = await load(ref);
      if (data == null || data.isEmpty) throw StateError('the picture is not available');
      return await decode(await ui.ImmutableBuffer.fromUint8List(data));
    } catch (_) {
      // A failure is not kept: the next showing asks again.
      PaintingBinding.instance.imageCache.evict(key);
      rethrow;
    }
  }

  @override
  bool operator ==(Object other) => other is MailImage && other.account == account && other.ref == ref;

  @override
  int get hashCode => Object.hash(account, ref);
}
