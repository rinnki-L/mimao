/// Legado（阅读）书源的领域镜像与两个纯函数：书源 JSON 解析、`yuedu://` 导入链接解析。
///
/// 本站的「一键导入」按钮本质是 `yuedu://booksource/importonline?src=<书源文件地址>`，
/// 书源文件是一个 JSON 数组（.json / .txt 扩展名都有，内容同为 JSON）。这里只做
/// 与平台/IO 无关的解析与建模，抓取与落盘分别在 import / store 两个文件。
library;

import 'dart:convert';

import 'package:mimao/novel/analyzer/rule_models.dart';

import 'novel_rule_model.dart';

/// 书源网站地址（应用内 WebView 打开它，点页面里的「一键导入」即可回灌本应用）。
const String novelSourceSiteUrl = 'https://yuedu.miaogongzi.net/gx.html';

/// 未分组书源的展示名（分组筛选、选源面板共用同一个字面量）。
const String novelUngroupedLabel = '未分组';

/// 书源规则字段的稳定视图：把 `ruleSearch/ruleExplore/ruleBookInfo/ruleToc/
/// ruleContent` 里的字符串规则取出来。书源里缺字段时返回空串，调用方按空规则
/// 走降级路径（与 legado 的 nullable 规则同义）。
class NovelSourceRules {
  const NovelSourceRules(this.raw);

  final Map<String, dynamic> raw;

  String _get(String group, String key) {
    final rules = raw[group];
    if (rules is! Map) return '';
    final value = rules[key];
    return value == null ? '' : '$value';
  }

  String get searchBookList => _get('ruleSearch', 'bookList');
  String get searchName => _get('ruleSearch', 'name');
  String get searchAuthor => _get('ruleSearch', 'author');
  String get searchIntro => _get('ruleSearch', 'intro');
  String get searchKind => _get('ruleSearch', 'kind');
  String get searchLastChapter => _get('ruleSearch', 'lastChapter');
  String get searchWordCount => _get('ruleSearch', 'wordCount');
  String get searchUpdateTime => _get('ruleSearch', 'updateTime');
  String get searchBookUrl => _get('ruleSearch', 'bookUrl');
  String get searchCoverUrl => _get('ruleSearch', 'coverUrl');
  String get checkKeyword => _get('ruleSearch', 'checkKeyWord');

  String get exploreBookList => _get('ruleExplore', 'bookList');
  String get exploreName => _get('ruleExplore', 'name');
  String get exploreAuthor => _get('ruleExplore', 'author');
  String get exploreIntro => _get('ruleExplore', 'intro');
  String get exploreKind => _get('ruleExplore', 'kind');
  String get exploreLastChapter => _get('ruleExplore', 'lastChapter');
  String get exploreWordCount => _get('ruleExplore', 'wordCount');
  String get exploreUpdateTime => _get('ruleExplore', 'updateTime');
  String get exploreBookUrl => _get('ruleExplore', 'bookUrl');
  String get exploreCoverUrl => _get('ruleExplore', 'coverUrl');
  String get explorePageParam => _get('ruleExplore', 'pageParam');

  String get infoInit => _get('ruleBookInfo', 'init');
  String get infoName => _get('ruleBookInfo', 'name');
  String get infoAuthor => _get('ruleBookInfo', 'author');
  String get infoIntro => _get('ruleBookInfo', 'intro');
  String get infoKind => _get('ruleBookInfo', 'kind');
  String get infoLastChapter => _get('ruleBookInfo', 'lastChapter');
  String get infoUpdateTime => _get('ruleBookInfo', 'updateTime');
  String get infoCoverUrl => _get('ruleBookInfo', 'coverUrl');
  String get infoTocUrl => _get('ruleBookInfo', 'tocUrl');
  String get infoWordCount => _get('ruleBookInfo', 'wordCount');
  String get infoCanRename => _get('ruleBookInfo', 'canReName');

  /// 详情页相关书模块定义（legado `ruleBookInfo.relatedBooks`，JSON 数组字符串）。
  ///
  /// 权威形态仍是书源原始 JSON；这里只把规则串取出来，解析在
  /// `engine/related_books.dart`。空串表示书源没配相关书。
  String get infoRelatedBooks => _get('ruleBookInfo', 'relatedBooks');

  String get tocPreUpdateJs => _get('ruleToc', 'preUpdateJs');
  String get tocChapterList => _get('ruleToc', 'chapterList');
  String get tocChapterName => _get('ruleToc', 'chapterName');
  String get tocChapterUrl => _get('ruleToc', 'chapterUrl');
  String get tocFormatJs => _get('ruleToc', 'formatJs');
  String get tocIsVolume => _get('ruleToc', 'isVolume');
  String get tocIsVip => _get('ruleToc', 'isVip');
  String get tocIsPay => _get('ruleToc', 'isPay');
  String get tocUpdateTime => _get('ruleToc', 'updateTime');
  String get tocNextUrl => _get('ruleToc', 'nextTocUrl');

  String get contentRule => _get('ruleContent', 'content');
  String get contentSubContent => _get('ruleContent', 'subContent');
  String get contentTitle => _get('ruleContent', 'title');
  String get contentNextUrl => _get('ruleContent', 'nextContentUrl');
  String get contentWebJs => _get('ruleContent', 'webJs');
  String get contentSourceRegex => _get('ruleContent', 'sourceRegex');
  String get contentReplaceRegex => _get('ruleContent', 'replaceRegex');
  String get contentImageStyle => _get('ruleContent', 'imageStyle');
  String get contentPayAction => _get('ruleContent', 'payAction');
}

/// 一条已导入的 Legado 书源。
///
/// [raw] 保留书源完整 JSON 对象，后续书源引擎切片直接消费它，不需要二次抓网页。
class NovelBookSource implements BookSource {
  const NovelBookSource({
    required this.key,
    required this.name,
    required this.url,
    required this.type,
    required this.enabled,
    required this.raw,
  });

  /// 稳定文件主键：源地址（大小写不敏感）的 base64url，天然规避路径分隔符。
  final String key;

  @override
  final String name;

  final String url;
  final int type;
  final bool enabled;
  final Map<String, dynamic> raw;

  @override
  String get id => key;

  @override
  String get baseUrl => url;

  @override
  Map<String, Rule> get rules => const <String, Rule>{};

  static String keyFor(String url) =>
      base64Url.encode(utf8.encode(url.trim().toLowerCase()));

  Map<String, Object?> toJson() => <String, Object?>{
    'key': key,
    'name': name,
    'url': url,
    'type': type,
    'enabled': enabled,
    'raw': raw,
  };

  factory NovelBookSource.fromJson(Map<String, Object?> json) =>
      NovelBookSource(
        key: '${json['key'] ?? ''}',
        name: '${json['name'] ?? ''}',
        url: '${json['url'] ?? ''}',
        type: json['type'] is num ? (json['type']! as num).toInt() : 0,
        enabled: json['enabled'] is bool ? json['enabled'] as bool : true,
        raw: Map<String, dynamic>.from(
          json['raw'] as Map? ?? const <String, Object?>{},
        ),
      );

  /// 从 Legado 书源 JSON 的一条原始对象建模。
  factory NovelBookSource.fromLegado(Map<String, dynamic> json) {
    final url = '${json['bookSourceUrl'] ?? ''}'.trim();
    final name = '${json['bookSourceName'] ?? ''}'.trim();
    return NovelBookSource(
      key: keyFor(url),
      name: name.isEmpty ? url : name,
      url: url,
      type: json['bookSourceType'] is num
          ? (json['bookSourceType']! as num).toInt()
          : 0,
      enabled: json['enabled'] is bool ? json['enabled'] as bool : true,
      raw: json,
    );
  }

  NovelBookSource copyWith({bool? enabled}) => NovelBookSource(
    key: key,
    name: name,
    url: url,
    type: type,
    enabled: enabled ?? this.enabled,
    raw: raw,
  );

  /// Legado 书源分组名：`bookSourceGroup` 是逗号分隔串，个别源用中文顿号/分号。
  /// 去空白、去重、保序；无分组返回空列表。
  List<String> get groups {
    final value = raw['bookSourceGroup'];
    if (value is! String || value.trim().isEmpty) return const <String>[];
    final seen = <String>{};
    final result = <String>[];
    for (final part in value.split(RegExp(r'[,，、;；]'))) {
      final name = part.trim();
      if (name.isEmpty || !seen.add(name)) continue;
      result.add(name);
    }
    return result;
  }

  /// 分组展示文案（无分组时给"未分组"，用于筛选面板）。
  String get groupLabel =>
      groups.isEmpty ? novelUngroupedLabel : groups.join(' · ');

  /// 书源类型文案（Legado `bookSourceType`：0 文本 / 1 音频 / 2 图片 / 3 文件）。
  String get typeLabel => switch (type) {
    0 => '文本',
    1 => '音频',
    2 => '图片',
    3 => '文件',
    _ => '其他',
  };

  /// 规则视图（空串代表规则缺失）。
  NovelSourceRules get ruleSet => NovelSourceRules(raw);

  String get searchUrl => '${raw['searchUrl'] ?? ''}';
  String get exploreUrl => '${raw['exploreUrl'] ?? ''}';
  String get headerRaw => '${raw['header'] ?? ''}';
  String get jsLib => '${raw['jsLib'] ?? ''}';
  String get loginUrl => '${raw['loginUrl'] ?? ''}';
  String get loginCheckJs => '${raw['loginCheckJs'] ?? ''}';
  String get coverDecodeJs => '${raw['coverDecodeJs'] ?? ''}';
  String get bookUrlPattern => '${raw['bookUrlPattern'] ?? ''}';
  int get customOrder =>
      raw['customOrder'] is num ? (raw['customOrder']! as num).toInt() : 0;
  int get weight => raw['weight'] is num ? (raw['weight']! as num).toInt() : 0;
  bool get enabledExplore =>
      raw['enabledExplore'] is bool ? raw['enabledExplore'] as bool : true;
  bool get enabledCookieJar =>
      raw['enabledCookieJar'] is bool ? raw['enabledCookieJar'] as bool : true;

  @override
  String toString() => 'NovelBookSource($name: $url)';
}

/// 解析书源文件正文：既接受 JSON 数组，也接受单条对象；键名沿用 Legado 的
/// `bookSourceUrl`。非法正文抛 [FormatException]，由上层收敛成可读错误。
List<Map<String, dynamic>> parseLegadoSources(String text) {
  // BOM（UTF-8 签名）会让 jsonDecode 直接抛，先剥掉。
  final body = text.startsWith('\uFEFF') ? text.substring(1) : text;
  final decoded = jsonDecode(body);
  final iterable = <Object?>[if (decoded is List) ...decoded else decoded];
  final result = <Map<String, dynamic>>[];
  for (final item in iterable) {
    if (item is Map) {
      result.add(Map<String, dynamic>.from(item));
    }
  }
  return result;
}

/// 解析得到的规则导入链接：文件地址 + 深链给出的类型（普通 http 地址为 null）。
class NovelRuleLink {
  const NovelRuleLink({required this.url, required this.kind});

  final String url;

  /// 深链 host 指明的类型；无法从链接判断时为 null（交给文件内容识别）。
  final NovelRuleKind? kind;
}

/// 解析 `yuedu://` 规则导入深链。
///
/// 支持两种写法：
/// - `yuedu://booksource/importonline?src=…`（host 即类型）
/// - `yuedu://import/rsssource/importonline?src=…`（host=import，首段即类型）
///
/// 不是 `yuedu://…importonline` 形式、类型不认识或缺少 src 时返回 null。
NovelRuleLink? parseNovelRuleLink(String link) {
  final uri = Uri.tryParse(link);
  if (uri == null) return null;
  if (uri.scheme.toLowerCase() != 'yuedu') return null;

  final host = uri.host.toLowerCase();
  NovelRuleKind? kind = NovelRuleKind.fromDeepLinkHost(host);
  if (kind != null) {
    if (!uri.path.toLowerCase().endsWith('/importonline')) return null;
  } else if (host == 'import') {
    if (uri.pathSegments.isEmpty) return null;
    kind = NovelRuleKind.fromDeepLinkHost(uri.pathSegments.first);
    if (kind == null) return null;
  } else {
    return null;
  }

  final src = _extractSrc(link, uri);
  if (src == null) return null;
  return NovelRuleLink(url: src, kind: kind);
}

/// 从 `yuedu://booksource/importonline?src=...` 中提取书源文件地址。
///
/// 不是该协议/路径或缺少 src 时返回 null（调用方据此决定"没拦到深链"）。
String? parseImportSourceUrl(String link) {
  final parsed = parseNovelRuleLink(link);
  if (parsed == null || parsed.kind != NovelRuleKind.bookSource) return null;
  return parsed.url;
}

String? _extractSrc(String link, Uri uri) {
  var src = uri.queryParameters['src'];
  if (src == null || src.isEmpty) {
    // uri 解析对未转义的中文/特殊字符可能失真，退回原文截取兜底。
    const marker = 'src=';
    final index = link.indexOf(marker);
    if (index < 0) return null;
    src = link.substring(index + marker.length);
    final ampersand = src.indexOf('&');
    if (ampersand >= 0) src = src.substring(0, ampersand);
  }
  final fragment = src.indexOf('#');
  if (fragment >= 0) src = src.substring(0, fragment);
  src = src.trim();
  return src.isEmpty ? null : src;
}

/// 是否是可抓取的 http(s) 书源地址（深链 src 或手动粘贴都过这道门）。
bool isFetchableSourceUrl(String url) {
  final uri = Uri.tryParse(url);
  return uri != null &&
      uri.isAbsolute &&
      (uri.scheme == 'http' || uri.scheme == 'https');
}
