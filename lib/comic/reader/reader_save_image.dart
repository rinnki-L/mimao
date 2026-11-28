// 阅读器存图的纯命名逻辑——零 Flutter / IO 依赖。
//
// 存图命名按「章节 + 页码」：同一章的存图落在同一前缀下，页码补零保证
// 文件管理器里按名排序就是阅读顺序。默认目录开启时再按漫画标题分一层
// 子目录，多部漫画存进同一个默认目录也不互相踩。
library;

/// 跨平台安全的文件名片段（与下载器/导出的清洗规则同款）：
/// Windows 保留字符与控制符换成 `_`，压缩空白，去掉结尾点与空格。
String sanitizeReaderFileName(String value) {
  var result = value.replaceAll(RegExp(r'[\\/:*?"<>|\x00-\x1f]'), '_');
  result = result.replaceAll(RegExp(r'\s+'), ' ').trim();
  result = result.replaceAll(RegExp(r'[. ]+$'), '');
  return result;
}

/// 存图文件名：`<章名>_<页码3位>.<扩展名>`，如 `第3话_007.jpg`。
/// 章名清洗后为空时退回 `chapter`；扩展名不带点时补点。
String readerSaveImageFileName({
  required String chapterTitle,
  required int page,
  required String extension,
}) {
  final safeChapter = sanitizeReaderFileName(chapterTitle);
  final base = safeChapter.isEmpty ? 'chapter' : safeChapter;
  var ext = extension.toLowerCase();
  if (ext.isEmpty) {
    ext = '.jpg';
  } else if (!ext.startsWith('.')) {
    ext = '.$ext';
  }
  return '${base}_${page.toString().padLeft(3, '0')}$ext';
}

/// 默认目录下的落盘相对层级：`<saveDir>/<漫画标题>/<文件名>`。
/// 漫画标题清洗后为空时退回 `comic`。返回逐段路径，调用方自行 join /
/// 显示（避免这里依赖 path 包，纯函数保持零依赖）。
List<String> readerSaveImagePathSegments({
  required String saveDir,
  required String comicTitle,
  required String fileName,
}) {
  final safeComic = sanitizeReaderFileName(comicTitle);
  return <String>[saveDir, safeComic.isEmpty ? 'comic' : safeComic, fileName];
}
