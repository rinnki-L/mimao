// ignore_for_file: deprecated_member_use — Flutter 3.50 弃用整个 material.dart，
// 与小说其他测试同款说明。

// 书签角标回归（对照 legado c6625f58 ReaderBookmarkBadge）：
// 锚点枚举回落、位置/偏移夹取、页内命中判定、阅读页翻页模式的渲染。
import 'package:drift/native.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/novel/engine/explore_kinds.dart';
import 'package:mimao/novel/engine/online_engine.dart';
import 'package:mimao/novel/models/novel_models.dart';
import 'package:mimao/novel/bookmark/novel_bookmark_models.dart';
import 'package:mimao/novel/novel_db.dart';
import 'package:mimao/novel/pages/novel_reader_page.dart';
import 'package:mimao/novel/reader/novel_bookmark_badge.dart';
import 'package:mimao/novel/reader/novel_bookmark_service.dart';
import 'package:mimao/novel/reader/novel_reader_settings.dart';
import 'package:mimao/novel/source/novel_source_model.dart';
import 'package:mimao/novel/source/novel_source_store.dart';

void main() {
  group('角标锚点', () {
    test('fromKey：旧配置缺键/坏键回落到右上', () {
      expect(
        NovelBookmarkBadgePosition.fromKey(null),
        NovelBookmarkBadgePosition.topEnd,
      );
      expect(
        NovelBookmarkBadgePosition.fromKey('broken'),
        NovelBookmarkBadgePosition.topEnd,
      );
      expect(
        NovelBookmarkBadgePosition.fromKey('topStart'),
        NovelBookmarkBadgePosition.topStart,
      );
      expect(
        NovelBookmarkBadgePosition.fromKey('custom'),
        NovelBookmarkBadgePosition.custom,
      );
    });
  });

  group('novelBookmarkBadgeOffset', () {
    const pageSize = Size(400, 600);
    const badge = Size(22, 30);

    test('右上：贴页眉下边（top=0），右侧留 6，默认值与历史位置一致', () {
      final offset = novelBookmarkBadgeOffset(
        position: NovelBookmarkBadgePosition.topEnd,
        pageSize: pageSize,
        badgeSize: badge,
        offsetXDp: 0,
        offsetYDp: 0,
      );
      expect(offset.dy, 0);
      expect(offset.dx, 400 - 6 - 22);
    });

    test('左上：对称的 6 留白', () {
      final offset = novelBookmarkBadgeOffset(
        position: NovelBookmarkBadgePosition.topStart,
        pageSize: pageSize,
        badgeSize: badge,
        offsetXDp: 0,
        offsetYDp: 0,
      );
      expect(offset, const Offset(6, 0));
    });

    test('自定义：偏移即坐标', () {
      final offset = novelBookmarkBadgeOffset(
        position: NovelBookmarkBadgePosition.custom,
        pageSize: pageSize,
        badgeSize: badge,
        offsetXDp: 100,
        offsetYDp: 50,
      );
      expect(offset, const Offset(100, 50));
    });

    test('自定义越界：夹取在页面范围内，不会把角标裁掉', () {
      final offset = novelBookmarkBadgeOffset(
        position: NovelBookmarkBadgePosition.custom,
        pageSize: pageSize,
        badgeSize: badge,
        offsetXDp: 5000,
        offsetYDp: -3,
      );
      expect(offset.dx, 400 - 22);
      expect(offset.dy, 0);
    });

    test('页面比角标还小：夹到 0，不出负坐标', () {
      final offset = novelBookmarkBadgeOffset(
        position: NovelBookmarkBadgePosition.topEnd,
        pageSize: const Size(10, 10),
        badgeSize: badge,
        offsetXDp: 0,
        offsetYDp: 0,
      );
      expect(offset, Offset.zero);
    });
  });

  group('novelPageHasBookmark', () {
    const slices = <({int paragraph, int start, int end})>[
      (paragraph: 0, start: 0, end: 40),
      (paragraph: 1, start: 0, end: 30),
    ];

    test('偏移落在切片区间内即命中', () {
      expect(
        novelPageHasBookmark(
          slices: slices,
          bookmarks: const <({int paragraph, int? offset})>[
            (paragraph: 1, offset: 10),
          ],
        ),
        isTrue,
      );
      // 段在页上，但偏移越出了这一页切片（跨页长段的后半）→ 不命中。
      expect(
        novelPageHasBookmark(
          slices: slices,
          bookmarks: const <({int paragraph, int? offset})>[
            (paragraph: 1, offset: 40),
          ],
        ),
        isFalse,
      );
    });

    test('整段书签（偏移 null）按段落命中', () {
      expect(
        novelPageHasBookmark(
          slices: slices,
          bookmarks: const <({int paragraph, int? offset})>[
            (paragraph: 0, offset: null),
          ],
        ),
        isTrue,
      );
      expect(
        novelPageHasBookmark(
          slices: slices,
          bookmarks: const <({int paragraph, int? offset})>[
            (paragraph: 9, offset: null),
          ],
        ),
        isFalse,
      );
    });
  });

  group('设置往返', () {
    test('角标位置与偏移 JSON 往返；坏键回落右上', () {
      const settings = NovelReaderSettings();
      expect(settings.bookmarkBadgePosition, NovelBookmarkBadgePosition.topEnd);
      final saved = settings.copyWith(
        bookmarkBadgePosition: NovelBookmarkBadgePosition.custom,
        bookmarkBadgeOffsetX: 120,
        bookmarkBadgeOffsetY: 60,
      );
      final decoded = NovelReaderSettings.fromJson(saved.toJson());
      expect(decoded.bookmarkBadgePosition, NovelBookmarkBadgePosition.custom);
      expect(decoded.bookmarkBadgeOffsetX, 120);
      expect(decoded.bookmarkBadgeOffsetY, 60);
      // 老 JSON 没有这些键 → 右上 / 0，观感不变。
      final legacy = NovelReaderSettings.fromJson(const <String, Object?>{});
      expect(legacy.bookmarkBadgePosition, NovelBookmarkBadgePosition.topEnd);
      expect(legacy.bookmarkBadgeOffsetX, 0);
      expect(legacy.bookmarkBadgeOffsetY, 0);
      // 偏移被 clamp 在合法区间。
      expect(
        settings.copyWith(bookmarkBadgeOffsetX: 9999).bookmarkBadgeOffsetX,
        NovelReaderSettings.maxBookmarkBadgeOffset,
      );
    });
  });

  group('阅读页角标渲染', () {
    Widget reader(NovelReaderSettings settings, NovelBookmarkApi? bookmarks) =>
        MaterialApp(
          home: NovelReaderPage(
            bookId: 'book1',
            title: '长书',
            sourceKey: 'src1',
            bookUrl: 'https://site.test/book/1',
            chapterIndex: 0,
            chapters: chapters,
            onlineEngine: _BadgeEngine(),
            sourceStore: _FixedStore(),
            settingsStore: MemoryNovelReaderSettingsStore(settings),
            bookmarks: bookmarks,
          ),
        );

    testWidgets('翻页模式：本章有书签的页出现角标', (tester) async {
      final (db, service) = await _bookmarkedReader();
      addTearDown(db.close);
      await tester.pumpWidget(
        reader(
          const NovelReaderSettings(pageMode: NovelPageMode.page),
          service,
        ),
      );
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('novel-reader-bookmark-badge')), findsOne);
    });

    testWidgets('滚动模式不出现角标（没有「页」，无处锚定）', (tester) async {
      final (db, service) = await _bookmarkedReader();
      addTearDown(db.close);
      await tester.pumpWidget(
        reader(
          const NovelReaderSettings(pageMode: NovelPageMode.scroll),
          service,
        ),
      );
      await tester.pumpAndSettle();
      expect(
        find.byKey(const Key('novel-reader-bookmark-badge')),
        findsNothing,
      );
    });

    testWidgets('左上锚点：角标贴近左侧留白处（对照上游 topStart）', (tester) async {
      final (db, service) = await _bookmarkedReader(paragraph: 0);
      addTearDown(db.close);

      await tester.pumpWidget(
        reader(
          const NovelReaderSettings(
            pageMode: NovelPageMode.page,
            bookmarkBadgePosition: NovelBookmarkBadgePosition.topStart,
          ),
          service,
        ),
      );
      await tester.pumpAndSettle();
      final positioned = tester.widget<Positioned>(
        find.byKey(const Key('novel-reader-bookmark-badge')),
      );
      expect(positioned.left, 6);
    });
  });
}

const List<NovelChapter> chapters = <NovelChapter>[
  NovelChapter(
    id: 'https://site.test/book/1/1',
    title: '第一章',
    index: 0,
    url: 'https://site.test/book/1/1',
  ),
  NovelChapter(
    id: 'https://site.test/book/1/2',
    title: '第二章',
    index: 1,
    url: 'https://site.test/book/1/2',
  ),
];

/// 内存库里的书签服务 + 一条挂在第一章的书签。
Future<(NovelDb, NovelBookmarkService)> _bookmarkedReader({
  int paragraph = 1,
}) async {
  final db = NovelDb.forTesting(NativeDatabase.memory());
  final service = NovelBookmarkService(db);
  await service.addBookmark(
    anchor: NovelTextAnchor(
      bookId: 'book1',
      sourceKey: 'src1',
      chapterIndex: 0,
      paragraph: paragraph,
      charOffset: 0,
    ),
    chapterName: '第一章',
  );
  return (db, service);
}

/// 短正文：一屏放得下，前几段都在第一页。
class _BadgeEngine implements NovelOnlineEngine {
  @override
  void close() {}

  @override
  Future<List<NovelSummary>> searchSource(
    NovelBookSource source,
    String keyword, {
    int page = 1,
  }) async => const <NovelSummary>[];

  @override
  Future<List<NovelExploreKind>> exploreKinds(NovelBookSource source) async =>
      const <NovelExploreKind>[];

  @override
  Future<List<NovelSummary>> exploreSource(
    NovelBookSource source,
    NovelExploreKind kind, {
    int page = 1,
  }) async => const <NovelSummary>[];

  @override
  Future<NovelDetail> bookDetail(
    NovelBookSource source,
    NovelRef ref, {
    String? titleHint,
    String? authorHint,
  }) async =>
      NovelDetail(ref: ref, title: '长书', author: '作者', chapters: chapters);

  @override
  Future<NovelContent> contentFor(
    NovelBookSource source,
    NovelRef ref,
    NovelChapter chapter,
  ) async => NovelContent(
    chapterId: chapter.id,
    title: chapter.title,
    paragraphs: <String>['第一段', '第二段', '第三段'],
  );
}

class _FixedStore implements NovelSourceStorage {
  @override
  Future<List<NovelBookSource>> loadAll() async => <NovelBookSource>[
    const NovelBookSource(
      key: 'src1',
      name: '测试源',
      url: 'https://site.test',
      type: 0,
      enabled: true,
      raw: <String, dynamic>{},
    ),
  ];

  @override
  Future<int> saveAll(Iterable<NovelBookSource> sources) async => 0;

  @override
  Future<void> setEnabled(String key, bool enabled) async {}

  @override
  Future<bool> delete(String key) async => false;
}
