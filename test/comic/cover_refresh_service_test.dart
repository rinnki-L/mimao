// 封面自动校验刷新：取字节 → 解码校验 → 回写收藏/历史/稍后阅读行 → 投影。
//
// 校验失败/取字节失败都保留旧封面；未跟踪的作品不取网（不发请求）。
// fetch/validate 全部注入假实现，不碰网络。

import 'package:drift/drift.dart' hide isNotNull;
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/comic/comic_models.dart';
import 'package:mimao/comic/cover_refresh_service.dart';
import 'package:mimao/comic/read_later_service.dart';
import 'package:mimao/core/contract.dart';
import 'package:mimao/core/library.dart';

import 'comic_test_env.dart';

Future<MediaEntryView?> _projectionOf(ComicTestEnv env, ComicRef ref) async {
  final rows = await env.library.timeline(type: MediaType.comic, limit: 100);
  for (final row in rows) {
    if (row.id == ref.id && row.sourceName == ref.sourceName) return row;
  }
  return null;
}

void main() {
  late ComicTestEnv env;
  late List<String> fetched;
  late Future<Uint8List> Function(String url) fetchBytes;
  late Set<String> rejectUrls;

  setUp(() {
    env = ComicTestEnv.create();
    fetched = <String>[];
    rejectUrls = <String>{};
    fetchBytes = (url) async {
      fetched.add(url);
      if (rejectUrls.contains(url)) throw StateError('坏图');
      return Uint8List.fromList(<int>[1, 2, 3, 4]);
    };
  });

  tearDown(() => env.close());

  ComicCoverRefreshService service({bool brokenDecode = false}) =>
      ComicCoverRefreshService(
        db: env.comicDb,
        library: env.library,
        fetch: fetchBytes,
        validate: (bytes) async {
          if (brokenDecode) throw StateError('解码失败');
        },
      );

  Future<void> addReadLater(ComicRef ref, {String? coverUrl}) async {
    await ComicReadLaterService(env.comicDb).add(
      ref,
      title: '稍后阅读的漫画',
      coverUrl: coverUrl,
      addedAt: DateTime(2026, 11, 29, 9),
    );
  }

  Future<String?> readLaterCover(ComicRef ref) async {
    final row =
        await (env.comicDb.select(env.comicDb.comicReadLaterEntries)..where(
              (t) => t.id.equals(ref.id) & t.sourceName.equals(ref.sourceName),
            ))
            .getSingleOrNull();
    return row?.coverUrl;
  }

  test('无行不取网：未跟踪的作品直接 skipped', () async {
    const ref = ComicRef(id: 'a:1', sourceName: '源A');
    final outcome = await service().refresh(ref, coverUrl: 'https://x/new.jpg');
    expect(outcome, ComicCoverRefreshOutcome.skipped);
    expect(fetched, isEmpty);
  });

  test('空地址与本地漫画 skipped', () async {
    const ref = ComicRef(id: 'a:2', sourceName: '源A');
    await env.comicCollect.collect(ref, title: '已收藏');
    final service1 = service();
    expect(
      await service1.refresh(ref, coverUrl: '   '),
      ComicCoverRefreshOutcome.skipped,
    );
    const local = ComicRef(id: 'whatever', sourceName: ComicRef.localSource);
    expect(
      await service1.refresh(local, coverUrl: 'https://x/new.jpg'),
      ComicCoverRefreshOutcome.skipped,
    );
    expect(fetched, isEmpty);
  });

  test('三行封面都已是目标地址时 unchanged，不重复取网', () async {
    const ref = ComicRef(id: 'a:3', sourceName: '源A');
    const cover = 'https://x/new.jpg';
    await env.comicCollect.collect(ref, title: '已收藏', coverUrl: cover);
    await env.comicHistory.saveProgress(
      ref,
      title: '已收藏',
      coverUrl: cover,
      page: 3,
    );
    await addReadLater(ref, coverUrl: cover);
    final outcome = await service().refresh(ref, coverUrl: cover);
    expect(outcome, ComicCoverRefreshOutcome.unchanged);
    expect(fetched, isEmpty);
  });

  test('校验通过：收藏/历史/稍后阅读三行回写，投影封面跟着更新', () async {
    const ref = ComicRef(id: 'a:4', sourceName: '源A');
    await env.comicCollect.collect(
      ref,
      title: '已收藏',
      coverUrl: 'https://x/old.jpg',
      collectedAt: DateTime(2026, 11, 1),
    );
    await env.comicHistory.saveProgress(
      ref,
      title: '已收藏',
      coverUrl: 'https://x/old.jpg',
      page: 2,
      openedAt: DateTime(2026, 11, 2),
    );
    await addReadLater(ref, coverUrl: 'https://x/old.jpg');

    final outcome = await service().refresh(ref, coverUrl: 'https://x/new.jpg');
    expect(outcome, ComicCoverRefreshOutcome.updated);
    expect(fetched, <String>['https://x/new.jpg']);

    expect((await env.comicDb.collectRow(ref))!.coverUrl, 'https://x/new.jpg');
    expect((await env.comicDb.historyRow(ref))!.coverUrl, 'https://x/new.jpg');
    expect(await readLaterCover(ref), 'https://x/new.jpg');

    // 双记账：投影从内部权威行重算，封面列 = 收藏行的新封面。
    final entry = await _projectionOf(env, ref);
    expect(entry, isNotNull);
    expect(entry!.coverUrl, 'https://x/new.jpg');
    expect(entry.title, '已收藏');
    expect(entry.starred, isTrue);
  });

  test('只有历史行也刷新：历史行回写并投影', () async {
    const ref = ComicRef(id: 'a:5', sourceName: '源A');
    await env.comicHistory.saveProgress(
      ref,
      title: '读过没收藏',
      coverUrl: 'https://x/old.jpg',
      page: 1,
    );
    final outcome = await service().refresh(ref, coverUrl: 'https://x/new.jpg');
    expect(outcome, ComicCoverRefreshOutcome.updated);
    expect((await env.comicDb.historyRow(ref))!.coverUrl, 'https://x/new.jpg');
    // 没有收藏行：历史行继续作为投影元数据权威。
    final entry = await _projectionOf(env, ref);
    expect(entry!.coverUrl, 'https://x/new.jpg');
    expect(entry.starred, isFalse);
  });

  test('解码校验失败 rejected：三行都保留旧封面', () async {
    const ref = ComicRef(id: 'a:6', sourceName: '源A');
    await env.comicCollect.collect(
      ref,
      title: '已收藏',
      coverUrl: 'https://x/old.jpg',
    );
    await env.comicHistory.saveProgress(
      ref,
      title: '已收藏',
      coverUrl: 'https://x/old.jpg',
      page: 1,
    );
    await addReadLater(ref, coverUrl: 'https://x/old.jpg');

    final outcome = await service(
      brokenDecode: true,
    ).refresh(ref, coverUrl: 'https://x/bad.jpg');
    expect(outcome, ComicCoverRefreshOutcome.rejected);
    expect((await env.comicDb.collectRow(ref))!.coverUrl, 'https://x/old.jpg');
    expect((await env.comicDb.historyRow(ref))!.coverUrl, 'https://x/old.jpg');
    expect(await readLaterCover(ref), 'https://x/old.jpg');
  });

  test('取字节失败 failed：保留旧封面，不写库', () async {
    const ref = ComicRef(id: 'a:7', sourceName: '源A');
    await env.comicCollect.collect(
      ref,
      title: '已收藏',
      coverUrl: 'https://x/old.jpg',
    );
    rejectUrls.add('https://x/net.jpg'); // 假 fetch 对该地址抛网络错误
    final outcome = await service().refresh(ref, coverUrl: 'https://x/net.jpg');
    expect(outcome, ComicCoverRefreshOutcome.failed);
    expect((await env.comicDb.collectRow(ref))!.coverUrl, 'https://x/old.jpg');
  });

  test('生产校验器：真 PNG 过，垃圾字节被拒', () async {
    // 1x1 白色 PNG（RFC 2083 示例图的最简形态），保证测试不联网。
    const png = <int>[
      0x89,
      0x50,
      0x4E,
      0x47,
      0x0D,
      0x0A,
      0x1A,
      0x0A,
      0x00,
      0x00,
      0x00,
      0x0D,
      0x49,
      0x48,
      0x44,
      0x52,
      0x00,
      0x00,
      0x00,
      0x01,
      0x00,
      0x00,
      0x00,
      0x01,
      0x08,
      0x06,
      0x00,
      0x00,
      0x00,
      0x1F,
      0x15,
      0xC4,
      0x89,
      0x00,
      0x00,
      0x00,
      0x0A,
      0x49,
      0x44,
      0x41,
      0x54,
      0x78,
      0x9C,
      0x63,
      0x00,
      0x01,
      0x00,
      0x00,
      0x05,
      0x00,
      0x01,
      0x0D,
      0x0A,
      0x2D,
      0xB4,
      0x00,
      0x00,
      0x00,
      0x00,
      0x49,
      0x45,
      0x4E,
      0x44,
      0xAE,
      0x42,
      0x60,
      0x82,
    ];
    await defaultCoverValidate(Uint8List.fromList(png));
    await expectLater(
      defaultCoverValidate(Uint8List.fromList(<int>[0, 1, 2, 3])),
      throwsA(anything),
    );
  });
}
