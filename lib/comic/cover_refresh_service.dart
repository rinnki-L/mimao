import 'dart:ui' as ui;

import 'package:drift/drift.dart';
import 'package:mimao/core/library.dart';

import 'comic_db.dart';
import 'comic_models.dart';
import 'comic_projection.dart';
import 'reader/reader_cache.dart' show ImageByteLoader, defaultImageByteLoader;

/// 封面自动校验刷新（对照 Venera-Next 5e7d0069「确认新封面可解码并写入缓存
/// 后再更新收藏和历史，校验失败时继续使用已有封面」的 mimao 版）。
///
/// 触发时机：详情页拿到最新 detail（封面地址可能已被源站更换）后调用
/// [refresh]。服务只对**已在内部库登记**的作品（收藏 / 历史 / 稍后阅读任一
/// 有行）取网：三处皆无行时跳过，不给「点开看一眼」的未跟踪作品发请求。
/// 校验（真解码一帧）不过或取字节失败都保留旧封面——坏封面不能顶掉好封面。
enum ComicCoverRefreshOutcome {
  /// 校验通过，收藏/历史/稍后阅读行的封面已回写并投影。
  updated,

  /// 已登记行的封面都已是目标地址，不重复取网。
  unchanged,

  /// 无行 / 空地址 / 本地漫画——不需要取网。
  skipped,

  /// 取到字节但解码校验失败，保留旧封面。
  rejected,

  /// 取字节失败（网络/地址无效），保留旧封面。
  failed,
}

/// 生产校验器：真解码一帧才算数——只过编码头不够，半截文件也得挡住。
Future<void> defaultCoverValidate(Uint8List bytes) async {
  final codec = await ui.instantiateImageCodec(bytes);
  try {
    await codec.getNextFrame();
  } finally {
    codec.dispose();
  }
}

/// 封面刷新服务：取字节 → 校验 → 回写三行 → 投影。
///
/// 回写范围是 mimao 自己的三张封面列表（收藏 / 历史 / 稍后阅读都存
/// `coverUrl` 列并直接展示）；core 投影的封面列优先级收藏→历史不变，由
/// [syncComicProjection] 从内部权威行重算。稍后阅读不投影，只同步内部行。
class ComicCoverRefreshService {
  ComicCoverRefreshService({
    required this.db,
    required this.library,
    this.fetch = defaultImageByteLoader,
    Future<void> Function(Uint8List bytes)? validate,
  }) : validate = validate ?? defaultCoverValidate;

  final ComicDb db;
  final LibraryRepository library;

  /// 取封面字节。生产用阅读器的默认加载器（本地路径 / http(s) 直取）；
  /// 测试注入假实现，不碰网络。
  final ImageByteLoader fetch;

  /// 解码校验。抛异常即判为坏封面，保留旧值。
  final Future<void> Function(Uint8List bytes) validate;

  Future<ComicCoverRefreshOutcome> refresh(
    ComicRef ref, {
    required String coverUrl,
  }) async {
    // 本地封面是磁盘文件（coverPath），不进公共列，也不走网络刷新。
    if (ref.sourceName == ComicRef.localSource) {
      return ComicCoverRefreshOutcome.skipped;
    }
    final target = coverUrl.trim();
    if (target.isEmpty) return ComicCoverRefreshOutcome.skipped;

    final collect = await db.collectRow(ref);
    final history = await db.historyRow(ref);
    final readLater =
        await (db.select(db.comicReadLaterEntries)..where(
              (t) => t.id.equals(ref.id) & t.sourceName.equals(ref.sourceName),
            ))
            .getSingleOrNull();
    if (collect == null && history == null && readLater == null) {
      // 未跟踪的作品没有可刷新的行；不为它发请求。
      return ComicCoverRefreshOutcome.skipped;
    }
    final sameOnAllRows =
        (collect?.coverUrl ?? target) == target &&
        (history?.coverUrl ?? target) == target &&
        (readLater?.coverUrl ?? target) == target;
    if (sameOnAllRows) return ComicCoverRefreshOutcome.unchanged;

    final Uint8List bytes;
    try {
      bytes = await fetch(target);
    } on Object {
      return ComicCoverRefreshOutcome.failed;
    }
    if (bytes.isEmpty) return ComicCoverRefreshOutcome.failed;
    try {
      await validate(bytes);
    } on Object {
      return ComicCoverRefreshOutcome.rejected;
    }

    if (collect != null) {
      await (db.update(db.comicCollectEntries)..where(
            (t) => t.id.equals(ref.id) & t.sourceName.equals(ref.sourceName),
          ))
          .write(ComicCollectEntriesCompanion(coverUrl: Value(target)));
    }
    if (history != null) {
      await (db.update(db.comicHistoryEntries)..where(
            (t) => t.id.equals(ref.id) & t.sourceName.equals(ref.sourceName),
          ))
          .write(ComicHistoryEntriesCompanion(coverUrl: Value(target)));
    }
    if (readLater != null) {
      await (db.update(db.comicReadLaterEntries)..where(
            (t) => t.id.equals(ref.id) & t.sourceName.equals(ref.sourceName),
          ))
          .write(ComicReadLaterEntriesCompanion(coverUrl: Value(target)));
    }
    await syncComicProjection(db: db, library: library, ref: ref);
    return ComicCoverRefreshOutcome.updated;
  }
}
