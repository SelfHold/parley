import 'package:flutter/material.dart';

import '../../core/i18n.dart';
import '../../core/theme/colors.dart';
import '../../core/theme/layout.dart';
import '../../core/theme/typography.dart';
import 'buttons.dart';

/// A message bubble: own messages on the right in an accent tint, others
/// on the left on the surface. The corner next to the sender is sharp.
class HmBubble extends StatelessWidget {
  const HmBubble({super.key, required this.child, required this.outgoing, this.dim = false, this.boxKey});

  final Widget child;

  /// The key of the bubble's own box (not of the full-width row it is
  /// aligned in): menus anchor to it.
  final Key? boxKey;
  final bool outgoing;

  /// A deleted message: muted and without the tint.
  final bool dim;

  @override
  Widget build(BuildContext context) {
    final hm = Hm.of(context);
    final max = MediaQuery.sizeOf(context).width * (hm.mobile ? 0.82 : 0.5);
    const r = Radius.circular(12), sharp = Radius.circular(4);
    final tinted = outgoing && !dim;
    return Align(
      alignment: outgoing ? Alignment.centerRight : Alignment.centerLeft,
      child: Container(
        key: boxKey,
        constraints: BoxConstraints(maxWidth: max.clamp(240.0, 720.0)),
        padding: const EdgeInsets.fromLTRB(12, 8, 12, 6),
        decoration: BoxDecoration(
          color: tinted ? HmColors.tint(HmColors.accent, HmColors.resting) : HmColors.surface,
          borderRadius: BorderRadius.only(topLeft: r, topRight: r, bottomLeft: outgoing ? r : sharp, bottomRight: outgoing ? sharp : r),
          border: Border.all(color: tinted ? HmColors.tint(HmColors.accent, HmColors.ring) : HmColors.border),
        ),
        child: DefaultTextStyle(
          style: HmText.body.copyWith(height: 1.45, color: dim ? HmColors.muted : HmColors.text),
          child: child,
        ),
      ),
    );
  }
}

/// A centred line between messages: a service message or a day.
class HmServiceNote extends StatelessWidget {
  const HmServiceNote(this.text, {super.key});

  final String text;

  @override
  Widget build(BuildContext context) => Center(
    child: Container(
      margin: const EdgeInsets.symmetric(vertical: 8),
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 4),
      decoration: BoxDecoration(
        color: HmColors.tint(HmColors.text, HmColors.subtle),
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: HmColors.border),
      ),
      child: Text(text, textAlign: TextAlign.center, style: HmText.footer),
    ),
  );
}

/// What a [HmDownloadButton] shows.
enum HmDownload {
  /// Not here yet: an arrow down; a tap downloads.
  idle,

  /// Arriving: a ring of the progress with a cross; a tap cancels.
  running,

  /// Here: the file's own icon; a tap opens.
  done,
}

/// The round button of a file that is downloaded on demand: an arrow,
/// then a ring filling up with a cross to cancel, then the file's icon.
class HmDownloadButton extends StatelessWidget {
  const HmDownloadButton({
    super.key,
    required this.state,
    this.progress,
    this.doneIcon = Icons.insert_drive_file_outlined,
    this.size = 36,
    this.overlay = false,
    this.onTap,
  });

  final HmDownload state;

  /// 0..1 while [HmDownload.running]; null: not known yet (spins).
  final double? progress;
  final IconData doneIcon;
  final double size;

  /// Over a picture: a dark see-through disc.
  final bool overlay;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final icon = switch (state) {
      HmDownload.idle => Icons.arrow_downward,
      HmDownload.running => Icons.close,
      HmDownload.done => doneIcon,
    };
    final label = switch (state) {
      HmDownload.idle => tr('Download', 'Скачать'),
      HmDownload.running => tr('Cancel download', 'Отменить загрузку'),
      HmDownload.done => tr('Open', 'Открыть'),
    };
    final disc = Container(
      width: size,
      height: size,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        color: overlay ? HmColors.bg.withValues(alpha: 0.7) : HmColors.tint(HmColors.accent, HmColors.subtle),
        border: Border.all(color: HmColors.tint(HmColors.accent, HmColors.ring)),
      ),
      child: Stack(
        alignment: Alignment.center,
        children: [
          if (state == HmDownload.running)
            Positioned.fill(
              child: Padding(
                padding: const EdgeInsets.all(2),
                child: progress == null
                    ? const CircularProgressIndicator(strokeWidth: 2, color: HmColors.accent)
                    : TweenAnimationBuilder<double>(
                        tween: Tween(end: progress!.clamp(0.0, 1.0)),
                        duration: const Duration(milliseconds: 200),
                        builder: (context, v, _) => CircularProgressIndicator(
                          value: v,
                          strokeWidth: 2,
                          color: HmColors.accent,
                          backgroundColor: HmColors.tint(HmColors.accent, HmColors.subtle),
                        ),
                      ),
              ),
            ),
          Icon(icon, size: size * 0.5, color: HmColors.accent),
        ],
      ),
    );
    if (onTap == null) return disc;
    return Tooltip(
      message: label,
      waitDuration: const Duration(milliseconds: 500),
      child: MouseRegion(
        cursor: SystemMouseCursors.click,
        child: GestureDetector(behavior: HitTestBehavior.opaque, onTap: onTap, child: disc),
      ),
    );
  }
}

/// An attachment inside a bubble: kind icon, name and size.
class HmAttachment extends StatelessWidget {
  const HmAttachment({super.key, required this.icon, required this.name, this.detail, this.leading, this.trailing});

  final IconData icon;
  final String name;
  final String? detail;

  /// Shown instead of the icon (a small preview of a picture).
  final Widget? leading;

  /// After the size: an action on the file (download, remove).
  final Widget? trailing;

  @override
  Widget build(BuildContext context) => Container(
    margin: const EdgeInsets.only(top: 4, bottom: 2),
    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
    decoration: BoxDecoration(
      color: HmColors.bg,
      borderRadius: BorderRadius.circular(8),
      border: Border.all(color: HmColors.border),
    ),
    child: Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        leading ?? Icon(icon, size: 16, color: HmColors.accent),
        const SizedBox(width: 8),
        Flexible(
          child: Text(name, style: HmText.jb(12), maxLines: 1, overflow: TextOverflow.ellipsis),
        ),
        if (detail != null && detail!.isNotEmpty) ...[const SizedBox(width: 8), Text(detail!, style: HmText.footer)],
        if (trailing != null) ...[const SizedBox(width: 4), trailing!],
      ],
    ),
  );
}

/// The quoted message of a reply (in a bubble and above the composer).
class HmQuote extends StatelessWidget {
  const HmQuote({super.key, required this.title, required this.text, this.trailing});

  final String title;
  final String text;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) => Container(
    margin: const EdgeInsets.only(bottom: 6),
    padding: const EdgeInsets.fromLTRB(8, 4, 4, 4),
    decoration: BoxDecoration(
      color: HmColors.tint(HmColors.accent, HmColors.subtle),
      border: const Border(left: BorderSide(color: HmColors.accent, width: 2)),
    ),
    child: Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Flexible(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                title,
                style: HmText.jb(11, weight: 600, color: HmColors.accent),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
              Text(text, style: HmText.small, maxLines: 1, overflow: TextOverflow.ellipsis),
            ],
          ),
        ),
        ?trailing,
      ],
    ),
  );
}

/// A picture in a message (photo, video preview, sticker): sized by its
/// aspect ratio within [maxWidth] × [maxHeight], rounded, with a spinner
/// while [image] is null and an optional overlay (play button, duration).
class HmPhoto extends StatelessWidget {
  const HmPhoto({
    super.key,
    required this.image,
    this.width = 0,
    this.height = 0,
    this.maxWidth = 320,
    this.maxHeight = 320,
    this.failed = false,
    this.play = false,
    this.badge,
    this.plain = false,
    this.download = false,
    this.center,
    this.onTap,
  });

  final ImageProvider? image;

  /// The picture's own size in pixels (0: unknown, a square is used).
  final int width;
  final int height;
  final double maxWidth;
  final double maxHeight;

  /// It could not be loaded: an icon instead of the spinner.
  final bool failed;

  /// A video: a play button over it.
  final bool play;

  /// A short text in the corner (duration, size).
  final String? badge;

  /// A sticker: no frame and no background.
  final bool plain;

  /// Not loaded until a tap ([onTap] loads it): a download sign instead of
  /// the spinner.
  final bool download;

  /// In the middle instead of the download sign, play button or spinner:
  /// a [HmDownloadButton] with its own taps.
  final Widget? center;
  final VoidCallback? onTap;

  Size _size() {
    final w = width > 0 ? width.toDouble() : maxWidth;
    final h = height > 0 ? height.toDouble() : maxWidth;
    final scale = [maxWidth / w, maxHeight / h, 1.0].reduce((a, b) => a < b ? a : b);
    var sw = w * scale, sh = h * scale;
    // Very thin pictures still get a usable box.
    if (sw < 120) sw = 120;
    if (sh < 80) sh = 80;
    return Size(sw, sh);
  }

  @override
  Widget build(BuildContext context) {
    final size = _size();
    Widget body;
    if (image != null) {
      body = Image(
        image: image!,
        width: size.width,
        height: size.height,
        fit: plain ? BoxFit.contain : BoxFit.cover,
        gaplessPlayback: true,
        filterQuality: FilterQuality.medium,
        errorBuilder: (_, _, _) => const Center(child: Icon(Icons.broken_image_outlined, color: HmColors.muted)),
      );
    } else if (center != null) {
      body = const SizedBox.shrink();
    } else {
      body = Center(
        child: download
            ? Container(
                width: 44,
                height: 44,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  color: HmColors.surface,
                  border: Border.all(color: HmColors.tint(HmColors.accent, HmColors.ring)),
                ),
                child: const Icon(Icons.download, color: HmColors.accent),
              )
            : failed
            ? Icon(play ? Icons.movie_outlined : Icons.image_outlined, size: 28, color: HmColors.muted)
            : const SizedBox.square(dimension: 20, child: CircularProgressIndicator(strokeWidth: 2, color: HmColors.accent)),
      );
    }
    final box = ClipRRect(
      borderRadius: BorderRadius.circular(plain ? 0 : 8),
      child: Container(
        width: size.width,
        height: size.height,
        color: plain ? null : HmColors.bg,
        child: Stack(
          fit: StackFit.expand,
          children: [
            body,
            if (center != null)
              Center(child: center)
            else if (play && !download)
              Center(
                child: Container(
                  width: 44,
                  height: 44,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    color: HmColors.bg.withValues(alpha: 0.7),
                    border: Border.all(color: HmColors.tint(HmColors.accent, HmColors.ring)),
                  ),
                  child: const Icon(Icons.play_arrow, color: HmColors.accent),
                ),
              ),
            if (badge != null && badge!.isNotEmpty)
              Positioned(
                left: 6,
                top: 6,
                child: Container(
                  padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                  decoration: BoxDecoration(color: HmColors.bg.withValues(alpha: 0.75), borderRadius: BorderRadius.circular(6)),
                  child: Text(badge!, style: HmText.footer.copyWith(color: HmColors.text)),
                ),
              ),
          ],
        ),
      ),
    );
    if (onTap == null) return box;
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      child: GestureDetector(onTap: onTap, child: box),
    );
  }
}

/// The reactions under a message: emoji with counts; the account's own
/// are lit. A tap toggles one ([onTap] null: display only); a long press
/// or a right click shows who chose it ([onHold]).
class HmReactions extends StatelessWidget {
  const HmReactions({super.key, required this.items, this.onTap, this.onHold});

  /// (emoji, count, mine)
  final List<(String, int, bool)> items;
  final ValueChanged<String>? onTap;
  final ValueChanged<String>? onHold;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(top: 6),
    child: Wrap(
      spacing: 4,
      runSpacing: 4,
      children: [
        for (final (emoji, count, mine) in items)
          MouseRegion(
            cursor: onTap == null && onHold == null ? MouseCursor.defer : SystemMouseCursors.click,
            child: GestureDetector(
              onTap: onTap == null ? (onHold == null ? null : () => onHold!(emoji)) : () => onTap!(emoji),
              onLongPress: onHold == null ? null : () => onHold!(emoji),
              onSecondaryTap: onHold == null ? null : () => onHold!(emoji),
              child: Container(
                padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
                decoration: BoxDecoration(
                  color: mine ? HmColors.tint(HmColors.accent, HmColors.badge) : HmColors.tint(HmColors.text, HmColors.subtle),
                  borderRadius: BorderRadius.circular(10),
                  border: Border.all(color: mine ? HmColors.tint(HmColors.accent, HmColors.ring) : HmColors.border),
                ),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(emoji, style: emoji.startsWith(':') ? HmText.jb(11, color: HmColors.muted) : const TextStyle(fontSize: 14, height: 1.2)),
                    if (count > 0) ...[const SizedBox(width: 4), Text('$count', style: HmText.badge.copyWith(color: mine ? HmColors.accent : HmColors.muted))],
                  ],
                ),
              ),
            ),
          ),
      ],
    ),
  );
}

/// The line under a message that has a thread: who answered, how many
/// replies, when the last one came. A tap opens the thread.
class HmThreadSummary extends StatefulWidget {
  const HmThreadSummary({super.key, required this.label, required this.avatars, this.detail, required this.onTap});

  final String label;
  final List<Widget> avatars;
  final String? detail;
  final VoidCallback onTap;

  @override
  State<HmThreadSummary> createState() => _HmThreadSummaryState();
}

class _HmThreadSummaryState extends State<HmThreadSummary> {
  bool _hot = false;

  @override
  Widget build(BuildContext context) => MouseRegion(
    cursor: SystemMouseCursors.click,
    onEnter: (_) => setState(() => _hot = true),
    onExit: (_) => setState(() => _hot = false),
    child: GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: widget.onTap,
      child: Container(
        margin: const EdgeInsets.only(top: 6),
        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 4),
        decoration: BoxDecoration(
          color: _hot ? HmColors.tint(HmColors.accent, HmColors.resting) : Colors.transparent,
          borderRadius: BorderRadius.circular(6),
          border: Border.all(color: _hot ? HmColors.tint(HmColors.accent, HmColors.ring) : Colors.transparent),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            for (final a in widget.avatars) Padding(padding: const EdgeInsets.only(right: 4), child: a),
            if (widget.avatars.isNotEmpty) const SizedBox(width: 2),
            Text(widget.label, style: HmText.jb(12, weight: 600, color: HmColors.accent)),
            if (widget.detail != null && widget.detail!.isNotEmpty) ...[
              const SizedBox(width: 8),
              Flexible(
                child: Text(widget.detail!, style: HmText.footer, overflow: TextOverflow.ellipsis),
              ),
            ],
            const SizedBox(width: 4),
            const Icon(Icons.chevron_right, size: 14, color: HmColors.muted),
          ],
        ),
      ),
    ),
  );
}

/// A voice message or an audio file in a bubble: play / pause, a bar that
/// seeks on tap or drag, the time.
class HmAudio extends StatelessWidget {
  const HmAudio({
    super.key,
    required this.title,
    required this.playing,
    required this.position,
    required this.time,
    required this.onToggle,
    this.loading = false,
    this.progress,
    this.onSeek,
    this.voice = false,
    this.width = 280,
  });

  final String title;
  final bool playing;

  /// The file is downloading: a ring of [progress] (null: unknown) with a
  /// cross, and [onToggle] cancels.
  final bool loading;
  final double? progress;

  /// 0..1 of the length.
  final double position;
  final String time;
  final VoidCallback onToggle;
  final ValueChanged<double>? onSeek;
  final bool voice;
  final double width;

  @override
  Widget build(BuildContext context) {
    void seek(double dx, double w) => onSeek?.call((dx / w).clamp(0.0, 1.0));
    return Container(
      width: width,
      margin: const EdgeInsets.only(top: 4, bottom: 2),
      padding: const EdgeInsets.fromLTRB(4, 4, 10, 4),
      decoration: BoxDecoration(
        color: HmColors.bg,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: HmColors.border),
      ),
      child: Row(
        children: [
          SizedBox.square(
            dimension: 36,
            child: loading
                ? Padding(
                    padding: const EdgeInsets.all(3),
                    child: HmDownloadButton(state: HmDownload.running, progress: progress, size: 30, onTap: onToggle),
                  )
                : IconButton(
                    padding: EdgeInsets.zero,
                    tooltip: playing ? tr('Pause', 'Пауза') : tr('Play', 'Слушать'),
                    icon: Icon(playing ? Icons.pause_circle_filled : Icons.play_circle_fill, size: 30, color: HmColors.accent),
                    onPressed: onToggle,
                  ),
          ),
          const SizedBox(width: 6),
          Expanded(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Row(
                  children: [
                    if (voice)
                      const Padding(
                        padding: EdgeInsets.only(right: 4),
                        child: Icon(Icons.mic_none, size: 13, color: HmColors.muted),
                      ),
                    Expanded(
                      child: Text(title, style: HmText.jb(12), maxLines: 1, overflow: TextOverflow.ellipsis),
                    ),
                    const SizedBox(width: 8),
                    Text(time, style: HmText.footer),
                  ],
                ),
                const SizedBox(height: 6),
                LayoutBuilder(
                  builder: (context, c) => MouseRegion(
                    cursor: onSeek == null ? MouseCursor.defer : SystemMouseCursors.click,
                    child: GestureDetector(
                      behavior: HitTestBehavior.opaque,
                      onTapDown: (d) => seek(d.localPosition.dx, c.maxWidth),
                      onHorizontalDragUpdate: (d) => seek(d.localPosition.dx, c.maxWidth),
                      child: Padding(
                        padding: const EdgeInsets.symmetric(vertical: 4),
                        child: ClipRRect(
                          borderRadius: BorderRadius.circular(2),
                          child: LinearProgressIndicator(value: position.clamp(0, 1), minHeight: 3, color: HmColors.accent, backgroundColor: HmColors.border),
                        ),
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

/// One answer of a poll for [HmPoll].
class HmPollOption {
  const HmPollOption(this.text, {this.votes = 0, this.chosen = false, this.correct = false});

  final String text;
  final int votes;

  /// The account chose it.
  final bool chosen;

  /// A quiz's right answer.
  final bool correct;
}

/// A poll or a quiz in a message. Before the account votes, the options
/// are choices: one tap votes, or with [multiple] taps mark options and
/// "Vote" sends them. After the vote (or once [closed], or when voting is
/// not possible here: [onVote] null) each option shows its share.
class HmPoll extends StatefulWidget {
  const HmPoll({
    super.key,
    required this.question,
    required this.options,
    this.voters = 0,
    this.multiple = false,
    this.quiz = false,
    this.public = false,
    this.closed = false,
    this.solution = '',
    this.onVote,
  });

  final String question;
  final List<HmPollOption> options;
  final int voters;
  final bool multiple;
  final bool quiz;
  final bool public;
  final bool closed;
  final String solution;

  /// Votes for the options at these indexes (null: no voting here).
  final Future<void> Function(List<int>)? onVote;

  @override
  State<HmPoll> createState() => _HmPollState();
}

class _HmPollState extends State<HmPoll> {
  final _picked = <int>{};
  bool _busy = false;

  bool get _voted => widget.options.any((o) => o.chosen);
  bool get _results => _voted || widget.closed || widget.onVote == null;

  @override
  void didUpdateWidget(HmPoll old) {
    super.didUpdateWidget(old);
    if (_voted) _picked.clear();
  }

  Future<void> _vote(List<int> picked) async {
    if (_busy || picked.isEmpty) return;
    setState(() => _busy = true);
    try {
      await widget.onVote!(picked);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  void _tap(int i) {
    if (widget.multiple) {
      setState(() => _picked.contains(i) ? _picked.remove(i) : _picked.add(i));
    } else {
      _vote([i]);
    }
  }

  String get _kind {
    final parts = [
      if (widget.quiz) tr('Quiz', 'Викторина') else tr('Poll', 'Опрос'),
      if (!widget.public) tr('anonymous', 'анонимный'),
      if (widget.multiple) tr('multiple answers', 'несколько ответов'),
      if (widget.closed) tr('closed', 'завершён'),
    ];
    return parts.join(' · ');
  }

  static String _votes(int n) {
    if (lang.value != Lang.ru) return n == 1 ? '1 vote' : '$n votes';
    final d = n % 10, h = n % 100;
    return '$n ${d == 1 && h != 11 ? 'голос' : (d >= 2 && d <= 4 && (h < 12 || h > 14) ? 'голоса' : 'голосов')}';
  }

  @override
  Widget build(BuildContext context) {
    final results = _results;
    final total = widget.voters > 0 ? widget.voters : widget.options.fold<int>(0, (s, o) => s + o.votes);
    return Padding(
      padding: const EdgeInsets.only(top: 2, bottom: 2),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: [
          Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(widget.quiz ? Icons.quiz_outlined : Icons.poll_outlined, size: 13, color: HmColors.muted),
              const SizedBox(width: 4),
              Flexible(
                child: Text(_kind, style: HmText.jb(11, color: HmColors.muted)),
              ),
            ],
          ),
          const SizedBox(height: 4),
          Text(widget.question, style: HmText.bodyStrong),
          const SizedBox(height: 6),
          for (final (i, o) in widget.options.indexed)
            _PollRow(
              option: o,
              share: total > 0 ? o.votes / total : 0,
              results: results,
              quiz: widget.quiz && _voted,
              multiple: widget.multiple,
              picked: _picked.contains(i),
              onTap: results || _busy ? null : () => _tap(i),
            ),
          const SizedBox(height: 2),
          Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(total > 0 || results ? _votes(total) : tr('No votes yet', 'Пока нет голосов'), style: HmText.footer),
              if (!results && widget.multiple) ...[
                const SizedBox(width: 10),
                HmButton(tr('Vote', 'Голосовать'), small: true, loading: _busy, onPressed: _picked.isEmpty ? null : () => _vote(_picked.toList()..sort())),
              ],
            ],
          ),
          if (widget.quiz && _voted && widget.solution.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 6),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [
                  const Icon(Icons.lightbulb_outline, size: 14, color: HmColors.warning),
                  const SizedBox(width: 4),
                  Flexible(child: Text(widget.solution, style: HmText.small)),
                ],
              ),
            ),
        ],
      ),
    );
  }
}

/// One option of [HmPoll]: a choice before the vote, a share after it.
class _PollRow extends StatelessWidget {
  const _PollRow({
    required this.option,
    required this.share,
    required this.results,
    required this.quiz,
    required this.multiple,
    required this.picked,
    this.onTap,
  });

  final HmPollOption option;
  final double share;
  final bool results;

  /// Show a quiz's right and wrong answers.
  final bool quiz;
  final bool multiple;
  final bool picked;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final Color color = quiz && option.correct ? HmColors.ok : (quiz && option.chosen ? HmColors.error : (option.chosen ? HmColors.accent : HmColors.muted));
    final Widget mark;
    if (results) {
      final icon = quiz && option.correct ? Icons.check_circle : (quiz && option.chosen ? Icons.cancel : (option.chosen ? Icons.check_circle : null));
      mark = Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (icon != null) ...[Icon(icon, size: 12, color: color), const SizedBox(width: 3)],
          Text('${(share * 100).round()}%', style: HmText.badge.copyWith(color: option.chosen || (quiz && option.correct) ? color : HmColors.muted)),
        ],
      );
    } else {
      mark = Icon(
        multiple ? (picked ? Icons.check_box : Icons.check_box_outline_blank) : Icons.radio_button_unchecked,
        size: 16,
        color: picked ? HmColors.accent : HmColors.muted,
      );
    }
    final row = Padding(
      padding: const EdgeInsets.symmetric(vertical: 3),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              if (!results) ...[mark, const SizedBox(width: 6)],
              Expanded(child: Text(option.text, style: HmText.body)),
              if (results) ...[const SizedBox(width: 6), mark],
            ],
          ),
          if (results)
            Padding(
              padding: const EdgeInsets.only(top: 3),
              child: ClipRRect(
                borderRadius: BorderRadius.circular(2),
                child: LinearProgressIndicator(
                  value: share.clamp(0, 1),
                  minHeight: 3,
                  backgroundColor: HmColors.tint(HmColors.text, HmColors.resting),
                  valueColor: AlwaysStoppedAnimation(option.chosen || (quiz && option.correct) ? color : HmColors.tint(HmColors.muted, 0.6)),
                ),
              ),
            ),
        ],
      ),
    );
    if (onTap == null) return row;
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      child: GestureDetector(behavior: HitTestBehavior.opaque, onTap: onTap, child: row),
    );
  }
}
