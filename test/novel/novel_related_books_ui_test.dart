// ignore_for_file: deprecated_member_use — 与小说页面同款 Flutter 3.50 说明。
// Task 6b widget 测试：详情页相关书区——有数据渲染、无规则不渲染、解析失败不崩。
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/novel/engine/explore_kinds.dart';
import 'package:mimao/novel/engine/online_engine.dart';
import 'package:mimao/novel/engine/related_books.dart';
import 'package:mimao/novel/models/novel_models.dart';
import 'package:mimao/novel/pages/novel_book_detail_page.dart';
import 'package:mimao/novel/pages/novel_widgets.dart';
import 'package:mimao/novel/source/novel_source_model.dart';
import 'package:mimao/novel/source/novel_source_store.dart';

final NovelBookSource _source = NovelBookSource(
  key: 'src1',
  name: '测试源',
  url: 'https://site.test',
  type: 0,
  enabled: true,
  raw: const <String, dynamic>{
    'bookSourceUrl': 'https://site.test',
    'ruleBookInfo': <String, dynamic>{
      'name': 'h1@text',
      'tocUrl': 'a.toc@href',
      'relatedBooks': '[{"title":"相关推荐","url":"/rec/{{key}}"}]',
    },
  },
);

final NovelBookSource _sourceNoRelated = NovelBookSource(
  key: 'src1',
  name: '测试源',
  url: 'https://site.test',
  type: 0,
  enabled: true,
  raw: const <String, dynamic>{
    'bookSourceUrl': 'https://site.test',
    'ruleBookInfo': <String, dynamic>{'name': 'h1@text'},
  },
);

final NovelBookSource _sourceBadRelated = NovelBookSource(
  key: 'src1',
  name: '测试源',
  url: 'https://site.test',
  type: 0,
  enabled: true,
  raw: const <String, dynamic>{
    'bookSourceUrl': 'https://site.test',
    'ruleBookInfo': <String, dynamic>{
      'name': 'h1@text',
      'relatedBooks': '[{"title": 这是坏 JSON,',
    },
  },
);

const NovelSummary _book = NovelSummary(
  id: 'src1::https://site.test/book/1',
  title: '当前书',
  author: '作者',
  sourceName: novelSourceName,
  sourceKey: 'src1',
  bookUrl: 'https://site.test/book/1',
);

final NovelDetail _detail = NovelDetail(
  ref: _book.ref,
  title: _book.title,
  author: _book.author,
  chapters: const <NovelChapter>[
    NovelChapter(
      id: 'https://site.test/book/1/1',
      title: '第一章',
      index: 0,
      url: 'https://site.test/book/1/1',
    ),
  ],
);

class _FakeStore implements NovelSourceStorage {
  _FakeStore(this.source);
  final NovelBookSource source;

  @override
  Future<List<NovelBookSource>> loadAll() async => <NovelBookSource>[source];

  @override
  Future<int> saveAll(Iterable<NovelBookSource> sources) async => 0;

  @override
  Future<void> setEnabled(String key, bool enabled) async {}

  @override
  Future<bool> delete(String key) async => false;
}

class _FakeEngine implements NovelOnlineEngine {
  /// 记录 exploreSource 收到的地址（验证 relatedBooks 规则真被消费）。
  final List<String> exploredUrls = <String>[];

  /// 每次 explore 返回的书（默认空）。
  List<NovelSummary> exploreResult = const <NovelSummary>[];

  @override
  void close() {}

  @override
  Future<List<NovelSummary>> searchSource(
    NovelBookSource source,
    String keyword, {
    int page = 1,
  }) async => <NovelSummary>[];

  @override
  Future<List<NovelExploreKind>> exploreKinds(NovelBookSource source) async =>
      const <NovelExploreKind>[];

  @override
  Future<List<NovelSummary>> exploreSource(
    NovelBookSource source,
    NovelExploreKind kind, {
    int page = 1,
  }) async {
    exploredUrls.add(kind.url);
    return exploreResult;
  }

  @override
  Future<NovelDetail> bookDetail(
    NovelBookSource source,
    NovelRef ref, {
    String? titleHint,
    String? authorHint,
  }) async => _detail;

  @override
  Future<NovelContent> contentFor(
    NovelBookSource source,
    NovelRef ref,
    NovelChapter chapter,
  ) async => NovelContent(
    chapterId: chapter.id,
    title: chapter.title,
    paragraphs: const <String>['正文'],
  );
}

Future<void> _pumpDetail(
  WidgetTester tester, {
  required NovelBookSource source,
  _FakeEngine? engine,
  Future<List<NovelRelatedBookGroup>> Function(
    NovelBookSource,
    List<NovelRelatedBookDef>,
  )?
  loader,
}) async {
  await tester.pumpWidget(
    MaterialApp(
      home: NovelBookDetailPage(
        bookId: _book.id,
        titleHint: _book.title,
        sourceKey: 'src1',
        bookUrl: _book.bookUrl,
        onlineEngine: engine ?? _FakeEngine(),
        sourceStore: _FakeStore(source),
        relatedBooksLoader: loader,
      ),
    ),
  );
  await tester.pump();
  await tester.pump(const Duration(seconds: 1));
  await tester.pumpAndSettle();
}

void main() {
  testWidgets('有相关书时渲染卡片，复用共用件', (tester) async {
    await _pumpDetail(
      tester,
      source: _source,
      loader: (source, defs) async => <NovelRelatedBookGroup>[
        NovelRelatedBookGroup(
          title: '相关推荐',
          books: <NovelSummary>[
            NovelSummary(
              id: 'src1::https://site.test/book/2',
              title: '相关书二',
              sourceKey: 'src1',
              bookUrl: 'https://site.test/book/2',
            ),
          ],
        ),
      ],
    );
    expect(find.text('相关推荐', skipOffstage: false), findsOneWidget);
    expect(find.text('相关书二', skipOffstage: false), findsOneWidget);
    // 横向书条复用 NovelCoverStrip（不是自造 ListView）。
    expect(find.byType(NovelCoverStrip, skipOffstage: false), findsWidgets);
  });

  testWidgets('书源没配 relatedBooks 时整块不渲染', (tester) async {
    await _pumpDetail(tester, source: _sourceNoRelated);
    expect(find.text('相关推荐', skipOffstage: false), findsNothing);
  });

  testWidgets('relatedBooks 规则解析失败不崩溃，也不渲染空壳', (tester) async {
    await _pumpDetail(tester, source: _sourceBadRelated);
    expect(find.text('相关推荐', skipOffstage: false), findsNothing);
    expect(find.text('当前书'), findsWidgets);
  });

  testWidgets('加载器抛错时详情仍正常渲染', (tester) async {
    await _pumpDetail(
      tester,
      source: _source,
      loader: (source, defs) async => throw StateError('相关书接口挂了'),
    );
    expect(find.text('相关推荐', skipOffstage: false), findsNothing);
    expect(find.text('当前书'), findsWidgets);
  });

  testWidgets('无注入加载器时走生产路径：relatedBooks 地址真被 exploreSource 消费', (
    tester,
  ) async {
    final engine = _FakeEngine()
      ..exploreResult = <NovelSummary>[
        NovelSummary(
          id: 'src1::https://site.test/book/3',
          title: '引擎抓到的相关书',
          sourceKey: 'src1',
          bookUrl: 'https://site.test/book/3',
        ),
      ];
    await _pumpDetail(tester, source: _source, engine: engine);

    // /rec/{{key}} 用当前书名展开；「解析了必须真被消费」。
    expect(engine.exploredUrls, <String>['/rec/当前书']);
    expect(find.text('引擎抓到的相关书', skipOffstage: false), findsOneWidget);
  });
}
