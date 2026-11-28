// 关键词屏蔽接入搜索列表：规则命中后卡片隐藏 + 隐藏计数提示。
// ignore_for_file: deprecated_member_use

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/comic/data/fixture_comic_data_source.dart';
import 'package:mimao/comic/keyword/keyword_controller.dart';
import 'package:mimao/comic/keyword/keyword_rule.dart';
import 'package:mimao/comic/keyword/keyword_settings_store.dart';
import 'package:mimao/comic/pages/comic_search_page.dart';

Widget _app(Widget child) => MaterialApp(
  debugShowCheckedModeBanner: false,
  theme: ThemeData(
    useMaterial3: true,
    colorSchemeSeed: const Color(0xFF7C6BFF),
  ),
  home: child,
);

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('搜索结果按关键词规则隐藏条目并显示计数', (tester) async {
    final controller = ComicKeywordController(
      MemoryKeywordSettingsStore([
        const KeywordRule('星舟', mode: KeywordMatchMode.contains),
      ]),
      autoLoad: false,
    );
    await controller.load();
    await tester.pumpWidget(
      _app(
        ComicSearchPage(
          dataSource: const FixtureComicDataSource(),
          keywordController: controller,
        ),
      ),
    );
    await tester.pumpAndSettle();

    // fixture 原有 4 部：星舟漫游被隐藏，剩 3 部。
    expect(find.text('共 3 部'), findsOneWidget);
    expect(
      find.byKey(const ValueKey<String>('search-result-xingzhou')),
      findsNothing,
    );
    expect(
      find.byKey(const ValueKey<String>('search-result-yeyu')),
      findsOneWidget,
    );
    expect(find.text('关键词屏蔽隐藏了 1 部漫画'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('无控制器时搜索结果保持原样（回归保护）', (tester) async {
    await tester.pumpWidget(
      _app(const ComicSearchPage(dataSource: FixtureComicDataSource())),
    );
    await tester.pumpAndSettle();

    expect(find.text('共 4 部'), findsOneWidget);
    expect(
      find.byKey(const ValueKey<String>('search-result-xingzhou')),
      findsOneWidget,
    );
    expect(find.byKey(const Key('comic-keyword-hidden-notice')), findsNothing);
  });
}
