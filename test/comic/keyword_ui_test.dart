// 关键词屏蔽设置页 / 隐藏原因提示的 widget 测试。
// 全部走内存 store + 内存控制器，不碰 drift / 插件 / 真实 I/O。
// ignore_for_file: deprecated_member_use

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/comic/data/comic_models.dart';
import 'package:mimao/comic/data/fixture_comic_data_source.dart';
import 'package:mimao/comic/keyword/keyword_controller.dart';
import 'package:mimao/comic/keyword/keyword_filter.dart';
import 'package:mimao/comic/keyword/keyword_rule.dart';
import 'package:mimao/comic/keyword/keyword_settings_store.dart';
import 'package:mimao/comic/pages/comic_cover.dart';
import 'package:mimao/comic/pages/comic_keyword_blocking_page.dart';
import 'package:mimao/comic/pages/comic_keyword_hidden_notice.dart';

Widget _app(Widget child) => MaterialApp(
  debugShowCheckedModeBanner: false,
  theme: ThemeData(
    useMaterial3: true,
    colorSchemeSeed: const Color(0xFF7C6BFF),
  ),
  home: child,
);

void _usePhoneSize(WidgetTester tester) {
  tester.view.physicalSize = const Size(390, 844);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
}

ComicKeywordController _controller([List<KeywordRule>? rules]) =>
    ComicKeywordController(MemoryKeywordSettingsStore(rules), autoLoad: false);

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('设置页', () {
    testWidgets('空态说明为什么空 + 下一步做什么', (tester) async {
      _usePhoneSize(tester);
      final controller = _controller();
      await controller.load();
      await tester.pumpWidget(
        _app(ComicKeywordBlockingPage(controller: controller)),
      );
      await tester.pumpAndSettle();

      expect(find.text('还没有关键词规则'), findsOneWidget);
      expect(find.textContaining('点右上角 + 开始添加'), findsOneWidget);
      expect(tester.takeException(), isNull);
    });

    testWidgets('添加规则：试匹配命中高亮并保存进列表', (tester) async {
      _usePhoneSize(tester);
      final controller = _controller();
      await controller.load();
      await tester.pumpWidget(
        _app(ComicKeywordBlockingPage(controller: controller)),
      );
      await tester.pumpAndSettle();

      await tester.tap(find.byKey(const Key('comic-keyword-add')));
      await tester.pumpAndSettle();

      await tester.enterText(find.byKey(const Key('comic-keyword-word')), 'BL');
      await tester.enterText(
        find.byKey(const Key('comic-keyword-sample')),
        '[BL] 短篇',
      );
      await tester.pumpAndSettle();

      // 1–3 个英文字母默认推荐独立词；[BL] 是独立词，应命中。
      expect(
        find.byKey(const Key('comic-keyword-preview-hidden')),
        findsOneWidget,
      );
      expect(find.text('会被这条规则隐藏'), findsOneWidget);

      await tester.tap(find.byKey(const Key('comic-keyword-save')));
      await tester.pumpAndSettle();

      expect(find.text('BL'), findsWidgets);
      expect(controller.rules.map((r) => r.keyword), <String>['BL']);
      expect(controller.rules.first.mode, KeywordMatchMode.wholeWord);
    });

    testWidgets('标签完全匹配模式编辑时显示列表不生效的限制说明', (tester) async {
      _usePhoneSize(tester);
      // 用已有 exactTag 规则打开编辑器：避开下拉菜单覆盖层的命中测试坑，
      // 断言的是同一段 UI 文案（模式为 exactTag 时必显）。
      final controller = _controller([
        const KeywordRule('BL', mode: KeywordMatchMode.exactTag),
      ]);
      await controller.load();
      await tester.pumpWidget(
        _app(ComicKeywordBlockingPage(controller: controller)),
      );
      await tester.pumpAndSettle();

      // 列表态不显示限制说明。
      expect(
        find.byKey(const Key('comic-keyword-tag-limitation')),
        findsNothing,
      );

      // 点规则进入编辑器（编辑器保留该规则的 exactTag 模式）。
      await tester.tap(find.byKey(const Key('comic-keyword-rule-BL')));
      await tester.pumpAndSettle();

      expect(
        find.byKey(const Key('comic-keyword-tag-limitation')),
        findsOneWidget,
      );
      expect(find.textContaining('搜索 / 收藏列表暂不按标签过滤'), findsOneWidget);
      expect(tester.takeException(), isNull);
    });

    testWidgets('试匹配反例：文字包含但独立词不命中', (tester) async {
      _usePhoneSize(tester);
      final controller = _controller();
      await controller.load();
      await tester.pumpWidget(
        _app(ComicKeywordBlockingPage(controller: controller)),
      );
      await tester.pumpAndSettle();

      await tester.tap(find.byKey(const Key('comic-keyword-add')));
      await tester.pumpAndSettle();
      await tester.enterText(find.byKey(const Key('comic-keyword-word')), 'bl');
      await tester.enterText(
        find.byKey(const Key('comic-keyword-sample')),
        'black and white',
      );
      await tester.pumpAndSettle();

      expect(
        find.byKey(const Key('comic-keyword-preview-visible')),
        findsOneWidget,
      );
    });

    testWidgets('删除规则：二次确认后从列表移除', (tester) async {
      _usePhoneSize(tester);
      final controller = _controller([
        const KeywordRule('校园', mode: KeywordMatchMode.contains),
      ]);
      await controller.load();
      await tester.pumpWidget(
        _app(ComicKeywordBlockingPage(controller: controller)),
      );
      await tester.pumpAndSettle();

      expect(find.text('校园'), findsOneWidget);
      await tester.tap(find.byTooltip('删除规则'));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('comic-keyword-delete-confirm')));
      await tester.pumpAndSettle();

      expect(controller.rules, isEmpty);
      expect(find.text('还没有关键词规则'), findsOneWidget);
    });

    testWidgets('编辑器里删除规则：确认后删库并退回列表', (tester) async {
      _usePhoneSize(tester);
      final controller = _controller([
        const KeywordRule('校园', mode: KeywordMatchMode.contains),
      ]);
      await controller.load();
      await tester.pumpWidget(
        _app(ComicKeywordBlockingPage(controller: controller)),
      );
      await tester.pumpAndSettle();

      // 点规则行进编辑器，编辑器 AppBar 应有删除入口。
      await tester.tap(find.byKey(const Key('comic-keyword-rule-校园')));
      await tester.pumpAndSettle();
      expect(find.text('编辑关键词规则'), findsOneWidget);

      await tester.tap(find.byKey(const Key('comic-keyword-editor-delete')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('comic-keyword-delete-confirm')));
      await tester.pumpAndSettle();

      // 已退回列表页，规则被删。
      expect(controller.rules, isEmpty);
      expect(find.text('还没有关键词规则'), findsOneWidget);
      expect(find.text('编辑关键词规则'), findsNothing);
    });

    testWidgets('编辑器里取消删除：留在编辑器继续编辑', (tester) async {
      _usePhoneSize(tester);
      final controller = _controller([
        const KeywordRule('校园', mode: KeywordMatchMode.contains),
      ]);
      await controller.load();
      await tester.pumpWidget(
        _app(ComicKeywordBlockingPage(controller: controller)),
      );
      await tester.pumpAndSettle();

      await tester.tap(find.byKey(const Key('comic-keyword-rule-校园')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('comic-keyword-editor-delete')));
      await tester.pumpAndSettle();
      // 点「取消」——不删。
      await tester.tap(find.text('取消'));
      await tester.pumpAndSettle();

      expect(controller.rules, hasLength(1));
      expect(find.text('编辑关键词规则'), findsOneWidget);
    });
  });

  group('隐藏原因提示', () {
    testWidgets('命中规则时显示计数，点击查看原因与管理入口', (tester) async {
      _usePhoneSize(tester);
      final controller = _controller([
        const KeywordRule('银河', mode: KeywordMatchMode.contains),
      ]);
      await controller.load();
      final summary = FixtureComicDataSource.xingzhou.copyWithTitle('银河漫游');
      final result = filterComicsForDisplay(
        <ComicSummary>[summary],
        controller: controller,
        personalList: false,
      );
      expect(result.hidden.length, 1);

      await tester.pumpWidget(
        _app(
          Scaffold(
            body: ComicKeywordHiddenNotice(
              hidden: result.hidden,
              controller: controller,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('关键词屏蔽隐藏了 1 部漫画'), findsOneWidget);
      await tester.tap(find.byKey(const Key('comic-keyword-hidden-notice')));
      await tester.pumpAndSettle();

      expect(find.text('关键词命中原因'), findsOneWidget);
      expect(find.textContaining('命中：银河'), findsOneWidget);
      expect(find.text('管理规则'), findsOneWidget);
    });

    testWidgets('命中弹窗展示封面与详情入口，点详情打开详情并关闭弹窗', (tester) async {
      _usePhoneSize(tester);
      final controller = _controller([
        const KeywordRule('银河', mode: KeywordMatchMode.contains),
      ]);
      await controller.load();
      final summary = FixtureComicDataSource.xingzhou.copyWithTitle('银河漫游');
      final result = filterComicsForDisplay(
        <ComicSummary>[summary],
        controller: controller,
        personalList: false,
      );

      final opened = <ComicSummary>[];
      await tester.pumpWidget(
        _app(
          Scaffold(
            body: ComicKeywordHiddenNotice(
              hidden: result.hidden,
              controller: controller,
              onOpenDetail: opened.add,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('comic-keyword-hidden-notice')));
      await tester.pumpAndSettle();

      // 弹窗里有封面占位（fixture coverUrl 为空）与详情按钮。
      expect(find.byType(ComicCover), findsOneWidget);
      expect(
        find.byKey(const Key('comic-keyword-open-detail-0')),
        findsOneWidget,
      );

      await tester.tap(find.byKey(const Key('comic-keyword-open-detail-0')));
      await tester.pumpAndSettle();

      // 弹窗已关、详情回调拿到这部漫画。
      expect(find.text('关键词命中原因'), findsNothing);
      expect(opened.map((comic) => comic.title), <String>['银河漫游']);
    });

    testWidgets('无详情回调时弹窗不显示详情入口', (tester) async {
      _usePhoneSize(tester);
      final controller = _controller([
        const KeywordRule('银河', mode: KeywordMatchMode.contains),
      ]);
      await controller.load();
      final summary = FixtureComicDataSource.xingzhou.copyWithTitle('银河漫游');
      final result = filterComicsForDisplay(
        <ComicSummary>[summary],
        controller: controller,
        personalList: false,
      );
      await tester.pumpWidget(
        _app(
          Scaffold(
            body: ComicKeywordHiddenNotice(
              hidden: result.hidden,
              controller: controller,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('comic-keyword-hidden-notice')));
      await tester.pumpAndSettle();

      expect(find.byType(ComicCover), findsOneWidget);
      expect(find.text('详情'), findsNothing);
    });
  });
}

/// 测试用的标题替换助手（ComicSummary 无 copyWith，避免为测试改数据模型）。
extension _SummaryTitleCopy on ComicSummary {
  ComicSummary copyWithTitle(String title) => ComicSummary(
    id: id,
    title: title,
    coverUrl: coverUrl,
    detailUrl: detailUrl,
    subtitle: subtitle,
    sourceName: sourceName,
  );
}
