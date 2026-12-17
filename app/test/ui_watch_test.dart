import 'package:flutter_test/flutter_test.dart';
import 'package:parley/core/desktop/ui_watch.dart';

Duration ms(int n) => Duration(milliseconds: n);

/// Runs the watchdog's 250 ms ticks from [from] to [to]; the UI beats too
/// when [beats], and pings and pongs the platform at once.
List<UiLogLine> run(StallDetector d, int from, int to, {bool beats = true}) {
  final out = <UiLogLine>[];
  for (var t = from; t <= to; t += 250) {
    if (beats) out.addAll(d.beat(ms(t)));
    out.addAll(d.tick(ms(t)));
  }
  return out;
}

void main() {
  test('a steady UI logs nothing', () {
    final d = StallDetector();
    expect(run(d, 0, 30000), isEmpty);
  });

  test('a short stall is logged when the UI is back, with the context', () {
    final d = StallDetector()
      ..set('section', 'chats')
      ..set('chat', 'telegram [a1]');
    run(d, 0, 1000);
    d.event(ms(900), 'MESSAGE_NEW');
    d.event(ms(950), 'MESSAGE_NEW');
    d.event(ms(980), 'CHAT');
    expect(run(d, 1250, 2500, beats: false), isEmpty);
    final lines = run(d, 2750, 3000);
    expect(lines, hasLength(1));
    expect(lines.single.level, 'warn');
    expect(lines.single.message, 'UI thread blocked for 1.8 s; section chats, chat telegram [a1], events in 10 s: MESSAGE_NEW×2, CHAT×1');
  });

  test('a hang is logged while it lasts, then when it ends', () {
    final d = StallDetector()..set('section', 'mail');
    run(d, 0, 1000);
    final during = run(d, 1250, 22000, beats: false);
    expect(during.map((l) => l.message), [
      'UI thread not responding for 5.0 s; section mail, events in 10 s: none',
      'UI thread still not responding after 10.0 s',
      'UI thread still not responding after 20.0 s',
    ]);
    expect(during.every((l) => l.level == 'error'), isTrue);
    expect(run(d, 22250, 23000).single.message, 'UI thread responding again after 21.3 s');
  });

  test('a suspended process is not a hang', () {
    final d = StallDetector();
    run(d, 0, 1000);
    // Nothing ran for an hour; the queued beat may come before the tick.
    expect(d.beat(ms(3601000)), isEmpty);
    expect(run(d, 3601000, 3640000), isEmpty);
  });

  test('a frame the raster thread does not draw is logged; frames waiting for a stuck UI are not', () {
    final d = StallDetector()..set('window', 'focused');
    for (var t = 0; t <= 1000; t += 250) {
      d.beat(ms(t), built: t ~/ 250, drawn: t ~/ 250);
      d.tick(ms(t));
    }
    // Frame 5 is built at 1250 and not drawn; the UI keeps beating.
    final lines = <UiLogLine>[];
    for (var t = 1250; t <= 7000; t += 250) {
      lines
        ..addAll(d.beat(ms(t), built: 5, drawn: 4))
        ..addAll(d.tick(ms(t)));
    }
    expect(lines.single.message, 'a built frame not drawn for 5.0 s (raster thread); window focused, events in 10 s: none');
    expect(lines.single.level, 'error');
    expect(d.beat(ms(7250), built: 6, drawn: 6).single.message, 'drawing again after 6.0 s');

    // A frame dropped unreported leaves built ahead of drawn for good:
    // idle after that is not a stuck frame.
    final idle = <UiLogLine>[];
    for (var t = 7250; t <= 7500; t += 250) {
      idle.addAll(d.beat(ms(t), built: 8, drawn: 7));
    }
    for (var t = 7750; t <= 20000; t += 250) {
      idle
        ..addAll(d.beat(ms(t), built: 8, drawn: 7))
        ..addAll(d.tick(ms(t)));
    }
    expect(idle, isEmpty);

    // The UI hangs with a frame out: only the UI is blamed.
    d.beat(ms(20250), built: 9, drawn: 7);
    final hang = run(d, 20500, 27000, beats: false);
    expect(hang.map((l) => l.message), [startsWith('UI thread not responding')]);
  });

  test('slow frames are summed up once per window', () {
    final d = StallDetector();
    run(d, 0, 1000);
    d.frame(ms(1000), ms(100), ms(50), ms(50));
    d.frame(ms(1100), ms(400), ms(50), ms(340));
    d.frame(ms(1200), ms(900), ms(800), ms(90));
    final lines = run(d, 1250, 12000);
    expect(lines.single.message, '2 slow frames in 10.2 s, worst 900 ms (build 800 ms, raster 90 ms); events in 10 s: none');
  });
}
