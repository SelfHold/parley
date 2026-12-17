import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import 'package:fixnum/fixnum.dart';
import 'package:flutter/foundation.dart';
import 'package:grpc/grpc.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'local_files.dart';
import 'rpc/gen/parley.pbgrpc.dart' as pb;

/// How far a [MediaDownload] is.
@immutable
class MediaProgress {
  const MediaProgress(this.done, this.total);

  final int done;

  /// 0: unknown.
  final int total;

  /// 0..1; null while the size is unknown.
  double? get fraction => total > 0 ? (done / total).clamp(0.0, 1.0) : null;
}

/// A file the user downloads, with its progress ([value]); one per media
/// ref at a time, shared by everything that shows or wants that file.
class MediaDownload extends ValueNotifier<MediaProgress> {
  MediaDownload._(int size) : super(MediaProgress(0, size));

  final _result = Completer<Uint8List>();
  void Function()? _cancel;
  bool _cancelled = false;

  /// The content. Throws [MediaTooLarge], [MediaCancelled], or
  /// [MediaFailed] when it cannot be had.
  Future<Uint8List> get result => _result.future;

  bool get cancelled => _cancelled;

  /// Stops the download; [result] throws [MediaCancelled].
  void cancel() {
    if (_result.isCompleted) return;
    _cancelled = true;
    _cancel?.call();
    _result.completeError(MediaCancelled());
  }
}

/// Avatars, previews and files of messages, fetched from the core (which
/// keeps its own encrypted cache) and held in memory while the app runs.
/// Nothing is written to disk except a file the user opens, downloads or
/// saves; downloads stay in the app's temporary folder until the vault is
/// locked or the app starts again.
///
/// Listeners hear when a download starts or ends ([downloading],
/// [downloaded]); each [MediaDownload] tells its own progress.
class MediaStore extends ChangeNotifier {
  MediaStore(this._api) {
    // What an earlier run opened or downloaded (it may not have locked).
    unawaited(_removeFiles());
  }

  final pb.ParleyClient Function() _api;

  /// Memory kept for recently shown pictures.
  static const _cap = 96 << 20;

  final _cache = <String, Uint8List>{}; // insertion order: least recently used first
  int _bytes = 0;
  final _pending = <String, Future<Uint8List?>>{};
  // A ref that failed is not asked again for a while (an avatar in a long
  // list would otherwise be retried on every scroll).
  final _failed = <String, DateTime>{};

  static String _key(String account, String ref) => '$account\u0000$ref';

  /// The content if it is in memory already (no flicker on rebuilds).
  Uint8List? peek(String account, String ref) {
    final k = _key(account, ref);
    final v = _cache.remove(k);
    if (v != null) _cache[k] = v; // most recently used last
    return v;
  }

  /// The content of a media ref; null when it cannot be had (offline,
  /// unsupported, deleted, cancelled). Larger than [maxBytes] throws
  /// [MediaTooLarge]. With [track] it downloads with progress
  /// ([download]), for a file the user waits for.
  Future<Uint8List?> load(String account, String ref, {int maxBytes = 0, bool keep = true, bool track = false}) {
    if (ref.isEmpty) return Future.value();
    final hit = peek(account, ref);
    if (hit != null) return Future.value(hit);
    final k = _key(account, ref);
    final failed = _failed[k];
    if (failed != null && DateTime.now().difference(failed) < const Duration(minutes: 2)) return Future.value();
    // The action must not return the removed future: whenComplete would
    // wait for it, that is for itself.
    return _pending[k] ??= (track ? _tracked(account, ref, maxBytes, keep) : _fetch(account, ref, maxBytes, keep)).whenComplete(() {
      _pending.remove(k);
    });
  }

  Future<Uint8List?> _tracked(String account, String ref, int maxBytes, bool keep) async {
    final k = _key(account, ref);
    try {
      final data = await download(account, ref, maxBytes: maxBytes > 0 ? maxBytes : 32 << 20).result;
      if (keep && data.length < _cap ~/ 8) _put(k, data);
      return data;
    } on MediaTooLarge {
      rethrow;
    } on MediaCancelled {
      return null; // may be asked again at once
    } catch (_) {
      _failed[k] = DateTime.now();
      return null;
    }
  }

  Future<Uint8List?> _fetch(String account, String ref, int maxBytes, bool keep) async {
    final k = _key(account, ref);
    try {
      final r = await _api().media(pb.MediaRequest(accountId: account, ref: ref, maxBytes: Int64(maxBytes)));
      final data = Uint8List.fromList(r.data);
      _failed.remove(k);
      if (keep && data.length < _cap ~/ 8) _put(k, data);
      return data;
    } on GrpcError catch (e) {
      if (e.code == StatusCode.resourceExhausted) throw MediaTooLarge();
      _failed[k] = DateTime.now();
      return null;
    } catch (_) {
      _failed[k] = DateTime.now();
      return null;
    }
  }

  /// Downloads running now and files downloaded in this run, by
  /// account + ref.
  final _downloads = <String, MediaDownload>{};
  final _files = <String, File>{};

  bool _notifying = false;

  // Later, not now: a download may start while widgets build.
  void _changed() {
    if (_notifying) return;
    _notifying = true;
    scheduleMicrotask(() {
      _notifying = false;
      notifyListeners();
    });
  }

  /// The download of a ref running now, if any.
  MediaDownload? downloading(String account, String ref) => _downloads[_key(account, ref)];

  /// The file of a ref downloaded in this run, if it is still there.
  File? downloaded(String account, String ref) => _files[_key(account, ref)];

  /// Downloads a ref with progress, or joins the download of it that runs
  /// already. [size] is its size when known (0: unknown) until the core
  /// tells. The content is not kept in memory.
  MediaDownload download(String account, String ref, {int size = 0, int maxBytes = 512 << 20}) {
    final k = _key(account, ref);
    final running = _downloads[k];
    if (running != null) return running;
    final d = MediaDownload._(size);
    _downloads[k] = d;
    _changed();
    final hit = peek(account, ref);
    if (hit != null) {
      d.value = MediaProgress(hit.length, hit.length);
      d._result.complete(hit);
    } else {
      _stream(d, account, ref, maxBytes);
    }
    d.result.then((_) {}, onError: (_) {}).whenComplete(() {
      if (_downloads[k] == d) _downloads.remove(k);
      _changed();
    });
    return d;
  }

  void _stream(MediaDownload d, String account, String ref, int maxBytes) {
    final call = _api().mediaDownload(pb.MediaRequest(accountId: account, ref: ref, maxBytes: Int64(maxBytes)));
    d._cancel = call.cancel;
    final parts = BytesBuilder(copy: false);
    call.listen(
      (c) {
        if (d.cancelled) return;
        final total = c.total.toInt() > 0 ? c.total.toInt() : d.value.total;
        d.value = MediaProgress(c.done.toInt(), total);
        if (c.data.isNotEmpty) parts.add(c.data);
        if (c.last && !d._result.isCompleted) d._result.complete(parts.takeBytes());
      },
      onError: (Object e) {
        if (d._result.isCompleted) return;
        if (e is GrpcError && e.code == StatusCode.resourceExhausted) {
          d._result.completeError(MediaTooLarge());
        } else {
          d._result.completeError(MediaFailed());
        }
      },
      onDone: () {
        if (!d._result.isCompleted) d._result.completeError(MediaFailed());
      },
      cancelOnError: true,
    );
  }

  /// Media the core caches (larger ones are fetched each time, so they
  /// are not worth fetching ahead).
  static const prefetchMax = 8 << 20;

  final _prefetched = <String>{};

  /// Has the core fetch a media ref into its own cache, so that playing or
  /// opening it later needs no download; nothing comes to the app. [size]
  /// is the file's size when known (0: unknown).
  void prefetch(String account, String ref, {int size = 0}) {
    if (ref.isEmpty || size > prefetchMax) return;
    final k = _key(account, ref);
    if (_cache.containsKey(k) || !_prefetched.add(k)) return;
    _api()
        .media(pb.MediaRequest(accountId: account, ref: ref, maxBytes: Int64(prefetchMax), prefetch: true))
        .then((_) {}, onError: (_) => _prefetched.remove(k));
  }

  void _put(String k, Uint8List v) {
    _cache[k] = v;
    _bytes += v.length;
    while (_bytes > _cap && _cache.isNotEmpty) {
      final first = _cache.keys.first;
      _bytes -= _cache.remove(first)!.length;
    }
  }

  /// Writes a file to open it with another app: a temporary folder of
  /// the app, removed by [clear] and on the next start.
  /// It downloads with progress ([download]) and is kept for the rest of
  /// the run ([downloaded]). Throws [MediaCancelled] when the user
  /// cancelled the download; null when it failed.
  Future<File?> toFile(String account, String ref, String name, {int size = 0, int maxBytes = 512 << 20}) async {
    final k = _key(account, ref);
    final have = _files[k];
    if (have != null) {
      if (await have.exists()) return have;
      _files.remove(k);
    }
    final Uint8List data;
    try {
      data = await download(account, ref, size: size, maxBytes: maxBytes).result;
    } on MediaFailed {
      return null;
    }
    final again = _files[k]; // another caller wrote it meanwhile
    if (again != null) return again;
    final dir = Directory(p.join((await getTemporaryDirectory()).path, 'parley-open', '${k.hashCode.toUnsigned(32)}'));
    await dir.create(recursive: true);
    final f = File(p.join(dir.path, _safeName(name)));
    await f.writeAsBytes(data, flush: true);
    _files[k] = f;
    _changed();
    return f;
  }

  /// Saves a file to [path], or without one to the Downloads folder (the
  /// shared Downloads on Android), under a name not taken yet. Returns
  /// where it went.
  Future<String?> save(String account, String ref, String name, {String? path, String mime = '', int size = 0, int maxBytes = 512 << 20}) async {
    final here = await toFile(account, ref, name, size: size, maxBytes: maxBytes);
    if (here == null) return null;
    final data = await here.readAsBytes();
    if (path != null) {
      await File(path).writeAsBytes(data, flush: true);
      return path;
    }
    if (Platform.isAndroid) return saveToAndroidDownloads(_safeName(name), mime, data);
    Directory? dir;
    try {
      dir = await getDownloadsDirectory();
    } catch (_) {}
    dir ??= await getApplicationDocumentsDirectory();
    await dir.create(recursive: true);
    var f = File(p.join(dir.path, _safeName(name)));
    for (var i = 1; await f.exists(); i++) {
      final base = p.basenameWithoutExtension(name), ext = p.extension(name);
      f = File(p.join(dir.path, _safeName('$base ($i)$ext')));
    }
    await f.writeAsBytes(data, flush: true);
    return f.path;
  }

  /// Where downloads go by default (desktops), to start a "Save as" there.
  static Future<String?> downloadsDir() async {
    try {
      return (await getDownloadsDirectory())?.path;
    } catch (_) {
      return null;
    }
  }

  static String _safeName(String name) {
    final n = name.replaceAll(RegExp(r'[\\/:*?"<>|\x00-\x1f]'), '_').trim();
    return n.isEmpty ? 'file' : n;
  }

  /// Forgets everything (the vault was locked).
  Future<void> clear() async {
    for (final d in _downloads.values.toList()) {
      d.cancel();
    }
    _downloads.clear();
    _files.clear();
    _changed();
    _cache.clear();
    _bytes = 0;
    _failed.clear();
    _prefetched.clear();
    await _removeFiles();
  }

  static Future<void> _removeFiles() async {
    try {
      final dir = Directory(p.join((await getTemporaryDirectory()).path, 'parley-open'));
      if (await dir.exists()) await dir.delete(recursive: true);
    } catch (_) {}
  }
}

class MediaTooLarge implements Exception {
  @override
  String toString() => 'file is too large';
}

/// The user cancelled the download.
class MediaCancelled implements Exception {
  @override
  String toString() => 'download cancelled';
}

/// The download failed (offline, gone, refused).
class MediaFailed implements Exception {
  @override
  String toString() => 'download failed';
}
