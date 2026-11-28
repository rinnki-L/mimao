// 阅读器快捷收藏手势：双击 / 划动触发收藏回调（假回调计数，不碰 DB）。
//
// 直接把 ReaderViewport 放进有限框测试，避免走 ImmersiveReaderPage 的收藏
// 服务；只验证视口把手势正确翻译成 onQuickCollect 回调，且默认 off 不破坏
// 双击缩放（缩放仍由图片槽的 InteractiveViewer 处理）。

// ignore_for_file: deprecated_member_use — 见 lib/main.dart 文件头同款说明。

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/comic/reader/reader_chapter_source.dart';
import 'package:mimao/comic/reader/reader_immersive_controller.dart';
import 'package:mimao/comic/reader/reader_immersive_viewport.dart';
import 'package:mimao/comic/reader/reader_settings.dart';
import 'package:mimao/comic/reader/reader_view_mode.dart';
import 'package:mimao/comic/reader/reader_waterfall_controller.dart';

import 'reader_test_env.dart';

/// 两章、每章六图的假源。纵向/横向模式各取一章。
class _Source implements ReaderChapterSource {
  const _Source();

  @override
  int get chapterCount => 2;

  @override
  String chapterId(int chapter) => 'ep-$chapter';

  @override
  Future<List<String>> load(int chapter, ReaderLoadScope scope) async => [
    for (var i = 1; i <= 6; i++) 'c$chapter-p$i.png',
  ];
}

void main() {
  late ReaderTestEnv env;

  setUp(() => env = ReaderTestEnv.create());
  tearDown(() => env.close());

  Future<void> pumpViewport(
    WidgetTester tester, {
    required ReaderSettings settings,
    required VoidCallback? onQuickCollect,
  }) async {
    final waterfall = ReaderWaterfallController(
      source: const _Source(),
      initialChapter: 1,
      initialChapterId: 'ep-1',
    );
    final reading = ImmersiveReaderController(
      waterfall: waterfall,
      chapterTitles: const <String>['第 1 章', '第 2 章'],
    )..updateSettings(settings);
    addTearDown(() {
      reading.dispose();
      waterfall.dispose();
    });

    // 视口自身不监听 waterfall 的 ChangeNotifier（由页面层 AnimatedBuilder
    // 负责重建），所以先加载好章节再 pump，首帧就能拿到图片。
    await waterfall.start();
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SizedBox(
            width: 800,
            height: 600,
            child: ReaderViewport(
              settings: settings,
              reading: reading,
              waterfall: waterfall,
              cache: env.cache,
              onTapCenter: () {},
              onQuickCollect: onQuickCollect,
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
  }

  /// flutter_test 没有 doubleTap，手动点两次（间隔 50ms 落在双击窗口内）。
  Future<void> doubleTapImage(WidgetTester tester) async {
    final finder = find.byKey(const Key('immersive-image-1'));
    await tester.tap(finder);
    await tester.pump(const Duration(milliseconds: 50));
    await tester.tap(finder);
    await tester.pumpAndSettle();
    await tester.pump(const Duration(milliseconds: 50));
  }

  testWidgets('双击档：双击触发收藏回调，不走过 lazy 缩放', (tester) async {
    var collected = 0;
    await pumpViewport(
      tester,
      settings: const ReaderSettings(
        mode: ReaderViewMode.galleryLeftToRight,
        quickCollectImage: QuickCollectImage.doubleTap,
      ),
      onQuickCollect: () => collected++,
    );

    await doubleTapImage(tester);

    expect(collected, 1);
    // 图片槽的 InteractiveViewer 未放大（双击档接管）。
    final transform = tester
        .widget<InteractiveViewer>(find.byType(InteractiveViewer).first)
        .transformationController;
    expect(transform?.value.getMaxScaleOnAxis(), 1.0);
  });

  testWidgets('默认 off：双击不触发收藏，仍是缩放', (tester) async {
    var collected = 0;
    await pumpViewport(
      tester,
      settings: const ReaderSettings(mode: ReaderViewMode.galleryLeftToRight),
      onQuickCollect: () => collected++,
    );

    await doubleTapImage(tester);

    expect(collected, 0);
    final transform = tester
        .widget<InteractiveViewer>(find.byType(InteractiveViewer).first)
        .transformationController;
    expect(transform?.value.getMaxScaleOnAxis(), greaterThan(1.0));
  });

  testWidgets('划动档：纵向模式横向划过阈值触发收藏，未达标不触发', (tester) async {
    var collected = 0;
    await pumpViewport(
      tester,
      settings: const ReaderSettings(
        mode: ReaderViewMode.continuousTopToBottom,
        quickCollectImage: QuickCollectImage.swipe,
      ),
      onQuickCollect: () => collected++,
    );

    // 未达阈值：纵向阅读横向划 40px，不应收藏。
    await tester.drag(
      find.byKey(const Key('immersive-scroll')),
      const Offset(40, 0),
    );
    await tester.pumpAndSettle();
    expect(collected, 0);

    // 超过阈值：横向划 200px。
    await tester.drag(
      find.byKey(const Key('immersive-scroll')),
      const Offset(200, 0),
    );
    await tester.pumpAndSettle();
    expect(collected, 1);
  });

  testWidgets('划动档：横向模式垂直划过阈值触发收藏', (tester) async {
    var collected = 0;
    await pumpViewport(
      tester,
      settings: const ReaderSettings(
        mode: ReaderViewMode.galleryLeftToRight,
        quickCollectImage: QuickCollectImage.swipe,
      ),
      onQuickCollect: () => collected++,
    );

    await tester.drag(
      find.byKey(const Key('immersive-gallery')),
      const Offset(0, -200),
    );
    await tester.pumpAndSettle();

    expect(collected, 1);
  });

  testWidgets('无收藏服务：回调为空时任何档位都不报错', (tester) async {
    await pumpViewport(
      tester,
      settings: const ReaderSettings(
        mode: ReaderViewMode.galleryLeftToRight,
        quickCollectImage: QuickCollectImage.doubleTap,
      ),
      onQuickCollect: null,
    );

    await doubleTapImage(tester);
    expect(tester.takeException(), isNull);
  });
}
