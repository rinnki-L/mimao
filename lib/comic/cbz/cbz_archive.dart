// CBZ（Comic Book ZIP）档案的纯逻辑：解包检查 + 打包导出，零 Flutter 依赖。
//
// 结构识别（导入）：
// - 图片全在 zip 根 → 单章漫画（章名 = 漫画标题）；
// - 图片在子目录 → 每个顶层子目录一章（目录名自然排序）；
// - 子目录 + 根目录散图并存 → 散图只作封面候选，不算章节（「封面在根 +
//   章节在目录」是社区打包的常见形态）；
// - 子目录里再嵌套目录 → 递归收进同一章，按相对路径自然排序。
// `ComicInfo.xml`（ComicRack 标准）只取 series / title / summary 作标题与
// 简介候选；`cover.*` 与 `__MACOSX/`、点开头文件不算页。
library;

import 'dart:convert';
import 'dart:typed_data';

import 'package:archive/archive.dart';
import 'package:html/parser.dart' as html_parser;
import 'package:mimao/comic/local_comic_content.dart' show compareNatural;
import 'package:path/path.dart' as p;

/// 坏 CBZ：zip 解不开或里面没有图片。消息直接给用户看。
class CbzFormatException implements Exception {
  const CbzFormatException(this.message);

  final String message;

  @override
  String toString() => message;
}

/// 一章的页条目。
class CbzPageEntry {
  const CbzPageEntry({required this.entryName, required this.bytes});

  /// zip 内完整路径（`/` 分隔）。
  final String entryName;
  final Uint8List bytes;

  /// 小写带点扩展名；识别不出按 jpg。
  String get extension {
    final ext = p.extension(entryName).toLowerCase();
    return CbzImages.allowed.contains(ext) ? ext : '.jpg';
  }
}

/// 检查出的一章。
class CbzChapterPlan {
  const CbzChapterPlan({required this.title, required this.pages});

  final String title;
  final List<CbzPageEntry> pages;
}

/// ComicInfo.xml 的最小集（导入作标题/简介候选，导出写回）。
class CbzComicInfo {
  const CbzComicInfo({this.series = '', this.title = '', this.summary = ''});

  final String series;
  final String title;
  final String summary;

  static CbzComicInfo? tryParse(Uint8List bytes) {
    if (bytes.isEmpty) return null;
    try {
      final doc = html_parser.parse(_decodeText(bytes));
      String? text(String tag) =>
          doc.querySelector(tag)?.text.trim().replaceAll(RegExp(r'\s+'), ' ');
      final series = text('series') ?? '';
      final title = text('title') ?? '';
      final summary = text('summary') ?? '';
      if (series.isEmpty && title.isEmpty && summary.isEmpty) return null;
      return CbzComicInfo(series: series, title: title, summary: summary);
    } on Object {
      return null;
    }
  }

  /// 导出写回的 XML（ComicRack 最小集）。
  String toXml() =>
      '<?xml version="1.0" encoding="utf-8"?>\n'
      '<ComicInfo>\n'
      '  <Series>${_escape(series)}</Series>\n'
      '  <Title>${_escape(title)}</Title>\n'
      '  <Summary>${_escape(summary)}</Summary>\n'
      '</ComicInfo>\n';

  static String _escape(String value) => value
      .replaceAll('&', '&amp;')
      .replaceAll('<', '&lt;')
      .replaceAll('>', '&gt;');
}

String _decodeText(Uint8List bytes) {
  if (bytes.length >= 3 &&
      bytes[0] == 0xEF &&
      bytes[1] == 0xBB &&
      bytes[2] == 0xBF) {
    return _utf8(bytes.sublist(3));
  }
  if (bytes.length >= 2 && bytes[0] == 0xFF && bytes[1] == 0xFE) {
    return _utf16(bytes.sublist(2), littleEndian: true);
  }
  if (bytes.length >= 2 && bytes[0] == 0xFE && bytes[1] == 0xFF) {
    return _utf16(bytes.sublist(2), littleEndian: false);
  }
  return _utf8(bytes);
}

String _utf8(Uint8List bytes) =>
    const Utf8Decoder(allowMalformed: true).convert(bytes);

String _utf16(Uint8List bytes, {required bool littleEndian}) {
  final buffer = StringBuffer();
  for (var i = 0; i + 1 < bytes.length; i += 2) {
    final unit = littleEndian
        ? bytes[i] | (bytes[i + 1] << 8)
        : (bytes[i] << 8) | bytes[i + 1];
    buffer.writeCharCode(unit);
  }
  return buffer.toString();
}

/// 一次解包检查的结果。
class CbzInspection {
  const CbzInspection({
    required this.chapters,
    required this.coverCandidates,
    required this.comicInfo,
  });

  /// 章节列表（自然排序；空列表 = zip 里没有图片）。
  final List<CbzChapterPlan> chapters;

  /// `cover.*` 文件（任何位置）；只作封面候选，不算页。
  final List<CbzPageEntry> coverCandidates;

  final CbzComicInfo? comicInfo;

  int get pageCount => chapters.fold(0, (sum, c) => sum + c.pages.length);

  /// 封面条目：cover.* 优先，否则第一章第一页；都没有为 null。
  CbzPageEntry? get cover {
    if (coverCandidates.isNotEmpty) return coverCandidates.first;
    for (final chapter in chapters) {
      if (chapter.pages.isNotEmpty) return chapter.pages.first;
    }
    return null;
  }
}

/// 解开并检查一个 CBZ。坏 zip / 没有图片抛 [CbzFormatException]。
CbzInspection inspectCbzArchive(Uint8List bytes, {String fallbackTitle = ''}) {
  if (bytes.isEmpty) {
    throw const CbzFormatException('文件是空的，不是有效的 CBZ。');
  }
  final Archive archive;
  try {
    archive = ZipDecoder().decodeBytes(bytes);
  } on Object catch (error) {
    throw CbzFormatException('不是有效的 CBZ（zip 解不开）：$error');
  }

  final rootPages = <CbzPageEntry>[];
  final folders = <String, List<(String, CbzPageEntry)>>{};
  final coverCandidates = <CbzPageEntry>[];
  CbzComicInfo? comicInfo;

  for (final file in archive.files) {
    if (!file.isFile) continue;
    // zip 里没有目录分隔符规范：有些打包器写 `\`，统一成 `/` 再判。
    final name = file.name.replaceAll('\\', '/');
    final base = p.basename(name);
    if (base.isEmpty || base.startsWith('.')) continue;
    final lowered = name.toLowerCase();
    if (lowered.startsWith('__macosx/')) continue;
    if (base.toLowerCase() == 'comicinfo.xml') {
      comicInfo ??= CbzComicInfo.tryParse(file.readBytes() ?? Uint8List(0));
      continue;
    }
    final ext = p.extension(base).toLowerCase();
    if (!CbzImages.allowed.contains(ext)) continue;

    final page = CbzPageEntry(
      entryName: name,
      bytes: file.readBytes() ?? Uint8List(0),
    );
    // 封面文件与本地漫画扫描同语义：永远不算页，只作封面候选。
    if (_isCoverName(base)) {
      coverCandidates.add(page);
      continue;
    }
    final slash = name.indexOf('/');
    if (slash < 0) {
      rootPages.add(page);
    } else {
      folders.putIfAbsent(name.substring(0, slash), () => []).add((name, page));
    }
  }

  final chapters = <CbzChapterPlan>[];
  if (folders.isEmpty) {
    // 全平铺：整个 zip 是一章。
    if (rootPages.isNotEmpty) {
      chapters.add(
        CbzChapterPlan(
          title: _chapterTitle(fallbackTitle, comicInfo),
          pages: _sortedPages(rootPages.map((page) => (page.entryName, page))),
        ),
      );
    }
  } else {
    final names = folders.keys.toList()..sort((a, b) => compareNatural(a, b));
    for (final name in names) {
      final pages = _sortedPages(folders[name]!);
      if (pages.isEmpty) continue;
      chapters.add(CbzChapterPlan(title: name, pages: pages));
    }
  }
  if (chapters.isEmpty && rootPages.isEmpty) {
    throw const CbzFormatException('CBZ 里没有找到任何图片。');
  }

  return CbzInspection(
    chapters: chapters,
    coverCandidates: coverCandidates,
    comicInfo: comicInfo,
  );
}

String _chapterTitle(String fallbackTitle, CbzComicInfo? comicInfo) {
  if (fallbackTitle.isNotEmpty) return fallbackTitle;
  final series = comicInfo?.series ?? '';
  if (series.isNotEmpty) return series;
  return comicInfo?.title ?? '';
}

List<CbzPageEntry> _sortedPages(Iterable<(String, CbzPageEntry)> entries) {
  final sorted = entries.toList()..sort((a, b) => compareNatural(a.$1, b.$1));
  return [for (final (_, page) in sorted) page];
}

bool _isCoverName(String name) =>
    p.basenameWithoutExtension(name).toLowerCase() == 'cover';

/// 打包导出的章节描述。
class CbzBuildChapter {
  const CbzBuildChapter({
    required this.dirName,
    required this.fileName,
    required this.bytes,
  });

  /// zip 内目录名；空串 = 图片平铺在根（单章）。
  final String dirName;

  /// 页文件名（不含目录）。
  final String fileName;
  final Uint8List bytes;
}

/// 打一个 CBZ zip。[coverExtension]（如 `.png`）与 [coverBytes] 写出根目录
/// `cover.<ext>`；[info] 非空时写 ComicInfo.xml。返回 zip 字节。
Uint8List buildCbzArchive({
  required List<CbzBuildChapter> chapters,
  CbzComicInfo? info,
  String coverExtension = '',
  Uint8List? coverBytes,
}) {
  final archive = Archive();
  if (info != null) {
    archive.add(ArchiveFile.string('ComicInfo.xml', info.toXml()));
  }
  final cover = coverBytes;
  if (coverExtension.isNotEmpty && cover != null && cover.isNotEmpty) {
    archive.add(ArchiveFile.bytes('cover$coverExtension', cover));
  }
  for (final chapter in chapters) {
    final name = chapter.dirName.isEmpty
        ? chapter.fileName
        : '${chapter.dirName}/${chapter.fileName}';
    archive.add(ArchiveFile.bytes(name, chapter.bytes));
  }
  final encoded = ZipEncoder().encode(archive);
  if (encoded.isEmpty) {
    throw const CbzFormatException('打包 CBZ 失败（编码器没有产出数据）。');
  }
  return Uint8List.fromList(encoded);
}

/// 页文件的合法扩展名（与本地漫画扫描同一集合，见 [ComicLocalContent]）。
abstract final class CbzImages {
  static const Set<String> allowed = <String>{
    '.jpg',
    '.jpeg',
    '.png',
    '.webp',
    '.gif',
    '.bmp',
    '.avif',
  };
}
