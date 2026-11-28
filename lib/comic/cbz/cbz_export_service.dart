// CBZ 导回：把一部本地漫画（下载或导入的）打包成 .cbz 写给用户。
//
// 结构与导入端互认：单章 → 图片平铺 zip 根；多章 → `001-章名/0001.jpg`
// （复用 chapterDirectoryName 编号）；根目录写 `cover.<ext>` 与
// ComicInfo.xml（series=标题，summary=简介）。缺失页的章节跳过；
// 全空报错，不产出空包。
library;

import 'dart:io';
import 'dart:typed_data';

import 'package:mimao/comic/cbz/cbz_archive.dart';
import 'package:mimao/comic/cbz/cbz_file_gate.dart';
import 'package:mimao/comic/comic_models.dart';
import 'package:mimao/comic/data/comic_models.dart';
import 'package:mimao/comic/local_comic_content.dart';
import 'package:mimao/comic/local_download_service.dart'
    show chapterDirectoryName;
import 'package:path/path.dart' as p;

/// CBZ 导出失败。消息直接给用户看。
class CbzExportException implements Exception {
  const CbzExportException(this.message);

  final String message;

  @override
  String toString() => message;
}

/// CBZ 导出服务。
class ComicCbzExportService {
  ComicCbzExportService({
    required this.localContent,
    required this.gate,
    this.loadBytes,
  });

  /// 本地内容读取（章节清单 + 页文件枚举）。
  final ComicLocalContent localContent;

  final ComicCbzFileGate gate;

  /// 读一个本地文件字节；默认直读磁盘，测试可换成内存实现。
  final Future<Uint8List> Function(String path)? loadBytes;

  /// 导出一部本地漫画：弹保存对话框，返回保存路径；取消返回 null。
  Future<String?> export(ComicLocalEntry entry) async {
    final bytes = await buildFor(entry);
    final safeTitle = sanitizeCbzFileName(entry.title);
    final ok = await gate.save('$safeTitle.cbz', bytes);
    return ok;
  }

  /// 页面入口：按列表摘要导出；找不到本地行时抛错。
  Future<String?> exportFor(ComicSummary item) async {
    final sourceName = (item.sourceName ?? '').trim().isEmpty
        ? ComicRef.localSource
        : item.sourceName!.trim();
    final ref = ComicRef(id: item.id, sourceName: sourceName);
    final entry = await localContent.localService.find(ref);
    if (entry == null) {
      throw const CbzExportException('找不到这部本地漫画的元数据。');
    }
    return export(entry);
  }

  /// 打包本地漫画为 CBZ 字节（测试不弹对话框直接断言内容）。
  Future<Uint8List> buildFor(ComicLocalEntry entry) async {
    final detail = await localContent.detail(entry);
    final chapters = await localContent.readerChapters(entry);

    final built = <CbzBuildChapter>[];
    String coverExtension = '';
    Uint8List coverBytes = Uint8List(0);
    final coverPath = entry.coverPath;
    if (coverPath != null && coverPath.isNotEmpty) {
      final read = await _readFile(coverPath);
      if (read != null && read.isNotEmpty) {
        coverExtension = p.extension(coverPath).toLowerCase();
        if (!CbzImages.allowed.contains(coverExtension)) {
          coverExtension = '.jpg';
        }
        coverBytes = read;
      }
    }

    final single = chapters.length <= 1;
    for (var i = 0; i < chapters.length; i++) {
      final chapter = chapters[i];
      final dirName = single ? '' : chapterDirectoryName(i + 1, chapter.title);
      for (var j = 0; j < chapter.imageUrls.length; j++) {
        final url = chapter.imageUrls[j];
        final path = _pathOf(url);
        final bytes = await _readFile(path);
        if (bytes == null || bytes.isEmpty) continue; // 缺失页跳过
        final fileName =
            '${(j + 1).toString().padLeft(4, '0')}${_extensionOf(url)}';
        built.add(
          CbzBuildChapter(dirName: dirName, fileName: fileName, bytes: bytes),
        );
      }
    }
    if (built.isEmpty) {
      throw const CbzExportException('这部漫画的本地文件都不在了，没有可导出的图片。');
    }

    final info = CbzComicInfo(series: entry.title, summary: detail.description);
    return buildCbzArchive(
      chapters: built,
      info: info,
      coverExtension: coverExtension,
      coverBytes: coverBytes,
    );
  }

  Future<Uint8List?> _readFile(String path) async {
    try {
      final loader = loadBytes;
      if (loader != null) return await loader(path);
      final file = File(path);
      if (!await file.exists()) return null;
      return await file.readAsBytes();
    } on Object {
      return null;
    }
  }

  /// `file://` URI 或绝对路径 → 本地路径；都认不出时原样返回。
  String _pathOf(String url) {
    final uri = Uri.tryParse(url);
    if (uri != null && uri.scheme == 'file') return uri.toFilePath();
    return url;
  }

  String _extensionOf(String url) {
    final ext = p.extension(_pathOf(url)).toLowerCase();
    return CbzImages.allowed.contains(ext) ? ext : '.jpg';
  }
}

/// 跨平台安全的文件名主干（与下载器 `_sanitize` 同规则）。
String sanitizeCbzFileName(String value) {
  var result = value.replaceAll(RegExp(r'[\\/:*?"<>|\x00-\x1f]'), '_');
  result = result.replaceAll(RegExp(r'\s+'), ' ').trim();
  result = result.replaceAll(RegExp(r'[. ]+$'), '');
  return result.isEmpty ? 'comic' : result;
}
