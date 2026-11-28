// 详情页轻动作：顶栏「复制」菜单的三项与剪贴板写入。
//
// 用 fake SystemChannels.platform 捕获 Clipboard.setData 调用（不碰真实
// 剪贴板、不依赖平台实现）。菜单文案、项顺序与复制内容都在这里锁定。

// ignore_for_file: deprecated_member_use — 见 lib/comic/pages/ 文件头同款说明。

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/comic/data/fixture_comic_data_source.dart';
import 'package:mimao/comic/pages/comic_detail_page.dart';

void main() {
  late List<MethodCall> calls;

  setUp(() {
    calls = <MethodCall>[];
    TestWidgetsFlutterBinding.ensureInitialized();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(SystemChannels.platform, (call) async {
          if (call.method == 'Clipboard.setData') calls.add(call);
          return null;
        });
  });

  tearDown(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(SystemChannels.platform, null);
  });

  Future<void> pumpDetail(WidgetTester tester) async {
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: ComicDetailPage(
            dataSource: const FixtureComicDataSource(),
            summary: FixtureComicDataSource.xingzhou,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
  }

  Future<void> openMenu(WidgetTester tester) async {
    await tester.tap(find.byKey(const Key('comic-detail-copy-menu')));
    await tester.pumpAndSettle();
  }

  /// 点菜单项并等 Clipboard.setData 的异步落盘。
  Future<void> pick(WidgetTester tester, String label) async {
    await tester.tap(find.text(label).last);
    await tester.pumpAndSettle();
  }

  String? copiedText() {
    if (calls.isEmpty) return null;
    final args = calls.last.arguments as Map<String, dynamic>;
    return args['text'] as String?;
  }

  testWidgets('菜单弹出且三项文案齐全', (tester) async {
    await pumpDetail(tester);
    await openMenu(tester);

    expect(find.text('复制标题'), findsOneWidget);
    expect(find.text('复制 ID'), findsOneWidget);
    expect(find.text('复制详情链接'), findsOneWidget);
  });

  testWidgets('复制标题：写入当前作品标题并给反馈', (tester) async {
    await pumpDetail(tester);
    await openMenu(tester);
    await pick(tester, '复制标题');

    expect(calls, hasLength(1));
    expect(copiedText(), '星舟漫游');
    expect(find.textContaining('已复制标题'), findsOneWidget);
  });

  testWidgets('复制 ID：写入 summary.id', (tester) async {
    await pumpDetail(tester);
    await openMenu(tester);
    await pick(tester, '复制 ID');

    expect(copiedText(), 'xingzhou');
    expect(find.textContaining('已复制ID'), findsOneWidget);
  });

  testWidgets('复制详情链接：写入已加载详情的地址', (tester) async {
    await pumpDetail(tester);
    await openMenu(tester);
    await pick(tester, '复制详情链接');

    expect(copiedText(), 'https://example.com/comic/xingzhou');
  });
}
