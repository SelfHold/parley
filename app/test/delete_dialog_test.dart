import 'package:flutter/material.dart';
import 'package:flutter_bloc/flutter_bloc.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:grpc/grpc.dart';
import 'package:parley/core/i18n.dart';
import 'package:parley/core/theme/app_theme.dart';
import 'package:parley/data/rpc/gen/parley.pbgrpc.dart' as pb;
import 'package:parley/presentation/chats/messages.dart';
import 'package:parley/presentation/core/core_cubit.dart';

class _Api extends Fake implements pb.ParleyClient {
  final sent = <pb.DeleteRequest>[];

  @override
  ResponseFuture<pb.Empty> delete(pb.DeleteRequest r, {CallOptions? options}) {
    sent.add(r);
    return _Done();
  }
}

class _Done extends Fake implements ResponseFuture<pb.Empty> {
  @override
  Future<R> then<R>(dynamic Function(pb.Empty) onValue, {Function? onError}) async => await onValue(pb.Empty()) as R;
}

class _Core extends Cubit<CoreState> implements CoreCubit {
  _Core(this.api) : super(const CoreState());

  @override
  final _Api api;

  @override
  dynamic noSuchMethod(Invocation i) => super.noSuchMethod(i);
}

void main() {
  final account = pb.Account(capabilities: [pb.Capability.CAPABILITY_DELETE, pb.Capability.CAPABILITY_DELETE_FOR_ME]);
  final own = pb.Message(id: '1', accountId: 'a', chatId: 'c', outgoing: true);
  final other = pb.Message(id: '2', accountId: 'a', chatId: 'c');

  Future<(_Api, Future<bool>)> open(WidgetTester t, List<pb.Message> msgs, {Size size = const Size(800, 600)}) async {
    t.view.devicePixelRatio = 1;
    t.view.physicalSize = size;
    addTearDown(t.view.reset);
    lang.value = Lang.ru;
    addTearDown(() => lang.value = Lang.en);
    final api = _Api();
    late Future<bool> done;
    await t.pumpWidget(
      BlocProvider<CoreCubit>(
        create: (_) => _Core(api),
        child: MaterialApp(
          theme: AppTheme.dark,
          home: Scaffold(
            body: Builder(
              builder: (c) => TextButton(onPressed: () => done = deleteMessages(c, account, pb.Chat(), msgs), child: const Text('go')),
            ),
          ),
        ),
      ),
    );
    await t.tap(find.text('go'));
    await t.pumpAndSettle();
    return (api, done);
  }

  for (final size in const [Size(800, 600), Size(360, 700)]) {
    testWidgets('asks how to delete, at ${size.width}', (t) async {
      final (api, done) = await open(t, [own], size: size);
      expect(t.takeException(), isNull); // nothing overflows
      expect(find.text('У всех'), findsOneWidget);
      await t.tap(find.text('Только у себя'));
      await t.pumpAndSettle();
      expect(await done, isTrue);
      expect(api.sent.single.forAll, isFalse);
      expect(api.sent.single.messageIds, ['1']);
    });
  }

  testWidgets('several, with others\' ones: only for me', (t) async {
    final (api, done) = await open(t, [own, other]);
    expect(find.text('Удалить сообщения?'), findsOneWidget);
    expect(find.text('У всех'), findsNothing);
    await t.tap(find.text('Отмена'));
    await t.pumpAndSettle();
    expect(await done, isFalse);
    expect(api.sent, isEmpty);
  });
}
