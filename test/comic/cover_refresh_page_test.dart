// 详情页的封面刷新触发：详情加载完成后回调一次，回调抛错不影响详情页。
//
// 用 FixtureComicDataSource 离线取详情；不碰真网络。

// ignore_for_file: deprecated_member_use — 见 lib/comic/pages/ 文件头同款说明。

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/comic/data/comic_models.dart';
import 'package:mimao/comic/data/fixture_comic_data_source.dart';
import 'package:mimao/comic/pages/comic_detail_page.dart';

void main() {
  testWidgets('详情加载完成后触发封面刷新，回传最新 detail', (tester) async {
    final details = <ComicDetail>[];
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: ComicDetailPage(
            dataSource: const FixtureComicDataSource(),
            summary: FixtureComicDataSource.xingzhou,
            onCoverRefresh: (detail) async => details.add(detail),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(details, hasLength(1));
    expect(details.single.coverUrl, FixtureComicDataSource.xingzhou.coverUrl);
    expect(details.single.title, FixtureComicDataSource.xingzhou.title);
  });

  testWidgets('封面刷新回调抛错：详情页照常渲染，不崩', (tester) async {
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: ComicDetailPage(
            dataSource: const FixtureComicDataSource(),
            summary: FixtureComicDataSource.xingzhou,
            onCoverRefresh: (detail) async => throw StateError('刷新失败'),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    // 详情内容照常展示（标题在页面上），异常被静默吞掉。
    expect(
      find.textContaining(FixtureComicDataSource.xingzhou.title),
      findsWidgets,
    );
  });

  testWidgets('未注入 onCoverRefresh：什么都不发生', (tester) async {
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
    // 无回调无副作用：页面正常完成加载即视为通过。
    expect(
      find.textContaining(FixtureComicDataSource.xingzhou.title),
      findsWidgets,
    );
  });
}
