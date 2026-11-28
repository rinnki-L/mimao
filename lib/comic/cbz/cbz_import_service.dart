// CBZ 合集导入：把用户选的 .cbz / .zip 落成本地漫画（复用 comic_local 通路）。
//
// 落盘结构与下载器一致（见 local_download_service.dart）：
// ```
// <root>/<cbz-id>/cover.<ext>
// <root>/<cbz-id>/001-第1话/0001.jpg
// ```
// 本地 id 由文件名主干稳定哈希得到（`cbz-` 前缀），同名文件重复导入是幂等
// 刷新——先清目录再重解包，不产生第二个条目。元数据写 `comic_local`
// （payload = LocalComicManifest），标题/简介优先取 ComicInfo.xml。
library;

import 'dart:io';
import 'dart:typed_data';

import 'package:mimao/comic/cbz/cbz_archive.dart';
import 'package:mimao/comic/cbz/cbz_file_gate.dart';
import 'package:mimao/comic/comic_models.dart';
import 'package:mimao/comic/local_comic_manifest.dart';
import 'package:mimao/comic/local_comic_service.dart';
import 'package:mimao/comic/local_download_service.dart'
    show chapterDirectoryName;
import 'package:mimao/comic/reader/reader_cache.dart' show cacheKey;
import 'package:path/path.dart' as p;

/// 一次批量导入的结果（页面直接拼提示）。
class CbzImportOutcome {
  const CbzImportOutcome({
    required this.imported,
    required this.titles,
    required this.failures,
  });

  final int imported;
  final List<String> titles;
  final List<String> failures;

  bool get isEmpty => imported == 0 && failures.isEmpty;

  String get summary {
    if (failures.isEmpty) return '导入 $imported 部';
    if (imported == 0) return '导入失败：${failures.first}';
    return '导入 $imported 部，失败 ${failures.length} 个：${failures.first}';
  }
}

/// CBZ 导入失败（结构坏 / 落盘失败）。消息直接给用户看。
class CbzImportException implements Exception {
  const CbzImportException(this.message);

  final String message;

  @override
  String toString() => message;
}

/// 本地漫画的稳定目录 id（同名 CBZ 永远同目录，重复导入幂等）。
String cbzComicId(String fileStem) => 'cbz-${cacheKey('cbz|$fileStem')}';

/// CBZ 导入服务。
class ComicCbzImportService {
  ComicCbzImportService({
    required this.local,
    required this.rootDirectory,
    required this.gate,
    DateTime Function()? now,
  }) : _now = now ?? DateTime.now;

  final ComicLocalService local;

  /// 导入根目录（生产为应用支持目录下 `comic_downloads/`，与下载共用）。
  final Future<Directory> Function() rootDirectory;

  final ComicCbzFileGate gate;

  final DateTime Function() _now;

  /// 让用户选文件并批量导入。单个失败不影响其它文件。
  Future<CbzImportOutcome> importPicked() async {
    final files = await gate.pick();
    return importFiles(files);
  }

  /// 导入给定文件列表（测试直接注入，不走选择器）。
  Future<CbzImportOutcome> importFiles(List<CbzPickedFile> files) async {
    final titles = <String>[];
    final failures = <String>[];
    for (final file in files) {
      try {
        final entry = await importFile(file.name, file.bytes);
        titles.add(entry.title);
      } on Object catch (error) {
        failures.add('${file.name}: $error');
      }
    }
    return CbzImportOutcome(
      imported: titles.length,
      titles: titles,
      failures: failures,
    );
  }

  /// 导入一个 CBZ 文件。失败抛 [CbzImportException] / [CbzFormatException]。
  Future<ComicLocalEntry> importFile(String fileName, Uint8List bytes) async {
    final stem = p.basenameWithoutExtension(fileName).trim();
    if (stem.isEmpty) {
      throw const CbzImportException('文件名是空的，没法起标题');
    }
    final inspection = inspectCbzArchive(bytes, fallbackTitle: stem);
    if (inspection.chapters.isEmpty) {
      throw const CbzFormatException('CBZ 里没有找到任何图片。');
    }

    final id = cbzComicId(stem);
    final root = await rootDirectory();
    final comicDir = Directory(p.join(root.path, id));
    // 幂等重导：先清旧目录再重解包，避免旧版本残留章节挤占磁盘。
    if (await comicDir.exists()) {
      await comicDir.delete(recursive: true);
    }
    await comicDir.create(recursive: true);

    final info = inspection.comicInfo;
    final title = (info?.series.isNotEmpty ?? false)
        ? info!.series
        : (info?.title.isNotEmpty ?? false)
        ? info!.title
        : stem;
    final description = info?.summary ?? '';

    // 章节：按检查顺序重新编号落盘（001-、002-…），页文件名 0001.、0002.…。
    final chapterInfos = <LocalComicChapterInfo>[];
    for (var i = 0; i < inspection.chapters.length; i++) {
      final plan = inspection.chapters[i];
      final dirName = chapterDirectoryName(i + 1, plan.title);
      final dir = Directory(p.join(comicDir.path, dirName));
      await dir.create(recursive: true);
      for (var j = 0; j < plan.pages.length; j++) {
        final page = plan.pages[j];
        final file = File(
          p.join(
            dir.path,
            '${(j + 1).toString().padLeft(4, '0')}${page.extension}',
          ),
        );
        await file.writeAsBytes(page.bytes, flush: true);
      }
      chapterInfos.add(
        LocalComicChapterInfo(
          id: dirName,
          title: plan.title,
          dir: dirName,
          pages: plan.pages.length,
        ),
      );
    }

    // 封面：cover.* / 根散图 / 第一章第一页，复制成根目录 cover.<ext>。
    final cover = inspection.cover;
    String? coverPath;
    if (cover != null && cover.bytes.isNotEmpty) {
      final coverFile = File(p.join(comicDir.path, 'cover${cover.extension}'));
      await coverFile.writeAsBytes(cover.bytes, flush: true);
      coverPath = coverFile.path;
    }

    final manifest = LocalComicManifest(
      sourceTitle: title,
      description: description,
      cover: coverPath == null ? '' : p.basename(coverPath),
      chapters: chapterInfos,
      downloadedAt: _now(),
    );
    return local.import(
      ref: ComicRef.local(id),
      title: title,
      folderPath: comicDir.path,
      coverPath: coverPath,
      pageCount: manifest.pageCount,
      payload: manifest.encode(),
    );
  }
}
