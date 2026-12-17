import 'dart:async';
import 'dart:collection';
import 'dart:io';
import 'dart:isolate';

import 'package:flutter/scheduler.dart';
import 'package:flutter/widgets.dart';

import '../../data/rpc/native_core.dart';

/// Finds out where the desktop app freezes and writes it to parley.log
/// (through the core, source "ui"):
///
/// - the UI thread (Dart; on Linux and macOS also the GTK / Cocoa main
///   loop): it sends a beat every 250 ms to a watchdog isolate, which
///   notices when the beats stop;
/// - the raster thread: frames built but not drawn for seconds;
/// - frames that took long to build or to rasterize.
///
/// Each line says what the app was doing: section, open chat, top route,
/// window focus, and the core's events of the last seconds.
class UiWatch {
  UiWatch._(this._port);

  final SendPort _port;
  final _state = <String, String?>{};

  static UiWatch? _instance;

  static const _beatEvery = Duration(milliseconds: 250);

  /// Starts watching (Linux and macOS, where the core runs in the process).
  static Future<void> start() async {
    if (_instance != null || !(Platform.isLinux || Platform.isMacOS)) return;
    final reply = ReceivePort();
    await Isolate.spawn(_watchdog, reply.sendPort, debugName: 'ui-watchdog', errorsAreFatal: false);
    final port = await reply.first as SendPort;
    final w = _instance = UiWatch._(port);
    Timer.periodic(_beatEvery, (_) => port.send(_Beat(w._built, w._drawn)));
    SchedulerBinding.instance
      ..addPersistentFrameCallback((_) => w._built++)
      ..addTimingsCallback(w._frames);
  }

  // Frames built on the UI thread, and those the raster thread finished.
  int _built = 0, _drawn = 0;

  /// What the app shows now, under [key]; null removes it.
  static void set(String key, String? value) {
    final w = _instance;
    if (w == null || w._state[key] == value) return;
    w._state[key] = value;
    w._port.send(_Set(key, value));
  }

  /// Counts the core's events (by kind) for the context of a freeze.
  static StreamSubscription<Object> watchEvents<T extends Object>(Stream<T> events, String Function(T) kind) =>
      events.listen((e) => _instance?._port.send(_Event(kind(e))));

  /// Keeps the top route in the context; one per navigator.
  static NavigatorObserver routeObserver() => _Routes();

  void _frames(List<FrameTiming> timings) {
    _drawn += timings.length;
    for (final t in timings) {
      if (t.totalSpan < StallDetector.slowFrame) continue;
      _port.send(_Frame(t.totalSpan, t.buildDuration, t.rasterDuration));
    }
  }
}

class _Routes extends NavigatorObserver {
  final _stack = <Route<dynamic>>[];

  void _changed() {
    final top = _stack.lastOrNull;
    UiWatch.set('route', top == null ? null : '${top.settings.name ?? top.runtimeType} (depth ${_stack.length})');
  }

  @override
  void didPush(Route<dynamic> route, Route<dynamic>? previousRoute) {
    _stack.add(route);
    _changed();
  }

  @override
  void didPop(Route<dynamic> route, Route<dynamic>? previousRoute) {
    _stack.remove(route);
    _changed();
  }

  @override
  void didRemove(Route<dynamic> route, Route<dynamic>? previousRoute) {
    _stack.remove(route);
    _changed();
  }

  @override
  void didReplace({Route<dynamic>? newRoute, Route<dynamic>? oldRoute}) {
    final i = oldRoute == null ? -1 : _stack.indexOf(oldRoute);
    if (newRoute != null) i < 0 ? _stack.add(newRoute) : _stack[i] = newRoute;
    _changed();
  }
}

// Messages from the UI isolate to the watchdog.
class _Beat {
  const _Beat(this.built, this.drawn);
  final int built, drawn;
}

class _Set {
  const _Set(this.key, this.value);
  final String key;
  final String? value;
}

class _Event {
  const _Event(this.kind);
  final String kind;
}

class _Frame {
  const _Frame(this.total, this.build, this.raster);
  final Duration total, build, raster;
}

void _watchdog(SendPort reply) {
  final port = ReceivePort();
  reply.send(port.sendPort);
  final clock = Stopwatch()..start();
  final log = NativeCore.logger();
  final d = StallDetector();
  void out(List<UiLogLine> lines) {
    for (final l in lines) {
      log(l.level, 'ui', l.message);
    }
  }

  port.listen((m) {
    final now = clock.elapsed;
    switch (m) {
      case _Beat(:final built, :final drawn):
        out(d.beat(now, built: built, drawn: drawn));
      case _Set(:final key, :final value):
        d.set(key, value);
      case _Event(:final kind):
        d.event(now, kind);
      case _Frame(:final total, :final build, :final raster):
        d.frame(now, total, build, raster);
    }
  });
  Timer.periodic(const Duration(milliseconds: 250), (_) => out(d.tick(clock.elapsed)));
}

typedef UiLogLine = ({String level, String message});

/// The watchdog's bookkeeping, on a clock passed in (tests drive it).
/// [tick] runs every 250 ms in the watchdog; a gap of more than [paused]
/// between ticks means the whole process stood still (suspend, debugger),
/// which is not the UI's fault and is not reported.
class StallDetector {
  /// The UI thread did not beat this long: logged when it does.
  static const blocked = Duration(seconds: 1);

  /// Still stuck after this long: logged at once, again at 2x, 4x ...
  static const hung = Duration(seconds: 5);

  static const paused = Duration(seconds: 2);

  /// Frames at least this long are counted ...
  static const slowFrame = Duration(milliseconds: 250);

  /// ... and logged together once per this window.
  static const frameWindow = Duration(seconds: 10);

  /// The context lists the core's events of this long before a freeze.
  static const eventWindow = Duration(seconds: 10);

  Duration? _tick;

  // The UI thread.
  Duration? _beat;
  Duration _uiNext = hung;
  bool _uiHung = false;

  // The raster thread: a frame built after the last one drawn waits since.
  // Counts, not their difference: the engine drops some frames unreported
  // (a resize), so built and drawn need not meet again.
  int _built = 0, _drawn = 0;
  Duration? _waiting;
  Duration _drawNext = hung;
  bool _drawHung = false;

  final _state = <String, String>{};
  final _events = Queue<(Duration, String)>();

  int _slow = 0;
  Duration? _slowSince;
  (Duration, Duration, Duration)? _worst;

  /// A beat of the UI thread, with its counts of frames [built] and [drawn].
  List<UiLogLine> beat(Duration now, {int built = 0, int drawn = 0}) {
    final out = <UiLogLine>[];
    final last = _beat;
    _beat = now;
    if (last == null || _wasPaused(now)) {
      _forgive(now);
    } else {
      final gap = now - last;
      if (_uiHung) {
        out.add((level: 'warn', message: 'UI thread responding again after ${_secs(gap)}'));
      } else if (gap >= blocked) {
        out.add((level: 'warn', message: 'UI thread blocked for ${_secs(gap)}; ${context(last)}'));
      }
      _uiHung = false;
      _uiNext = hung;
    }
    final newBuild = built != _built, newDraw = drawn != _drawn;
    _built = built;
    _drawn = drawn;
    if (newDraw) {
      if (_drawHung) out.add((level: 'warn', message: 'drawing again after ${_secs(now - _waiting!)}'));
      _waiting = null;
      _drawHung = false;
      _drawNext = hung;
    } else if (newBuild) {
      _waiting ??= now;
    }
    return out;
  }

  List<UiLogLine> tick(Duration now) {
    final last = _tick;
    _tick = now;
    if (last != null && now - last > paused) {
      _forgive(now);
      return const [];
    }
    final out = <UiLogLine>[];
    final b = _beat;
    if (b != null && now - b >= _uiNext) {
      out.add(
        _uiHung
            ? (level: 'error', message: 'UI thread still not responding after ${_secs(now - b)}')
            : (level: 'error', message: 'UI thread not responding for ${_secs(now - b)}; ${context(b)}'),
      );
      _uiHung = true;
      _uiNext *= 2;
    }
    // Only a live UI tells it is the raster thread that is stuck.
    final w = _waiting;
    if (w != null && b != null && now - b < blocked && now - w >= _drawNext) {
      out.add(
        _drawHung
            ? (level: 'error', message: 'still no frame drawn after ${_secs(now - w)}')
            : (level: 'error', message: 'a built frame not drawn for ${_secs(now - w)} (raster thread); ${context(w)}'),
      );
      _drawHung = true;
      _drawNext *= 2;
    }
    final since = _slowSince;
    if (since != null && now - since >= frameWindow) {
      final (total, build, raster) = _worst!;
      out.add((
        level: 'warn',
        message:
            '$_slow slow frame${_slow == 1 ? '' : 's'} in ${_secs(now - since)}, worst ${total.inMilliseconds} ms '
            '(build ${build.inMilliseconds} ms, raster ${raster.inMilliseconds} ms); ${context(since)}',
      ));
      _slow = 0;
      _slowSince = null;
      _worst = null;
    }
    return out;
  }

  void set(String key, String? value) => value == null ? _state.remove(key) : _state[key] = value;

  void event(Duration now, String kind) {
    _events.add((now, kind));
    while (_events.length > 5000 || now - _events.first.$1 > eventWindow * 2) {
      _events.removeFirst();
    }
  }

  void frame(Duration now, Duration total, Duration build, Duration raster) {
    if (total < slowFrame) return;
    _slow++;
    _slowSince ??= now;
    if (_worst == null || total > _worst!.$1) _worst = (total, build, raster);
  }

  /// What the app was doing at [at]: the state and the events before it.
  String context(Duration at) {
    final counts = <String, int>{};
    for (final (t, kind) in _events) {
      if (t <= at && at - t <= eventWindow) counts[kind] = (counts[kind] ?? 0) + 1;
    }
    final kinds = counts.entries.toList()..sort((a, b) => b.value.compareTo(a.value));
    final events = kinds.isEmpty ? 'none' : kinds.map((e) => '${e.key}×${e.value}').join(', ');
    return [for (final e in _state.entries) '${e.key} ${e.value}', 'events in ${eventWindow.inSeconds} s: $events'].join(', ');
  }

  bool _wasPaused(Duration now) => _tick != null && now - _tick! > paused;

  void _forgive(Duration now) {
    if (_beat != null) _beat = now;
    if (_waiting != null) _waiting = now;
    _uiHung = _drawHung = false;
    _uiNext = _drawNext = hung;
  }

  static String _secs(Duration d) => '${(d.inMilliseconds / 1000).toStringAsFixed(1)} s';
}
