/// 详情页「相关书」模块的纯逻辑：把书源 `ruleBookInfo.relatedBooks` 的 JSON
/// 模块定义解析成可加载的模块，并提供从列表页 HTML 取书的纯解析（最简 grid/list）。
///
/// 对齐上游 `RelatedBooks.kt`：每个模块是 `{key,title,url}`，分别对 `url` 跑
/// 一次发现列表解析；单个模块失败不影响其它模块。页面侧用引擎已有的
/// [NovelOnlineEngine.exploreSource]（同发现规则）抓每个模块，本文件只负责
/// 「配置解析 + 结果过滤」，不引入第二套列表 DSL、不联网。
library;

import 'package:mimao/novel/analyzer/jsoup_analyzer.dart';
import 'package:mimao/novel/engine/lenient_json.dart';
import 'package:mimao/novel/models/novel_models.dart';
import 'package:mimao/novel/source/novel_source_model.dart';

/// 一个相关书模块定义（书源 JSON 里的 `{key,title,url}`）。
class NovelRelatedBookDef {
  const NovelRelatedBookDef({
    required this.key,
    required this.title,
    required this.url,
  });

  final String key;
  final String title;
  final String url;
}

/// 一组已抓到的相关书（标题 + 书列表），供页面直接渲染。
class NovelRelatedBookGroup {
  const NovelRelatedBookGroup({required this.title, required this.books});

  final String title;
  final List<NovelSummary> books;
}

/// 解析 `relatedBooks` 规则串；失败、空串、或无有效模块时返回空列表。
///
/// 单个元素缺 `url` 或不是对象会被跳过；整段不是数组也返回空（页面据此
/// 整块不渲染，不显示空壳）。
List<NovelRelatedBookDef> parseRelatedBookModules(String? rulesJson) {
  if (rulesJson == null || rulesJson.trim().isEmpty) {
    return const <NovelRelatedBookDef>[];
  }
  final decoded = lenientJsonDecode(rulesJson);
  if (decoded is! List) return const <NovelRelatedBookDef>[];
  final result = <NovelRelatedBookDef>[];
  for (final item in decoded) {
    if (item is! Map) continue;
    final url = item['url']?.toString().trim() ?? '';
    if (url.isEmpty) continue;
    result.add(
      NovelRelatedBookDef(
        key: item['key']?.toString() ?? '',
        title: item['title']?.toString() ?? '',
        url: url,
      ),
    );
  }
  return result;
}

/// 书源是否配置了相关书（页面据此决定是否尝试加载/渲染）。
bool hasRelatedBooks(String? rulesJson) =>
    parseRelatedBookModules(rulesJson).isNotEmpty;

/// 把模块地址里的 `{{key}}` 换成当前关键词（与发现地址同款插值）。
String expandRelatedBookUrl(String url, String key) =>
    url.replaceAll('{{key}}', key);

/// 过滤掉「当前这本书」：相关书里自指没有意义。
List<NovelSummary> filterCurrentBook(
  Iterable<NovelSummary> books,
  NovelSummary current,
) => books
    .where(
      (book) =>
          book.bookUrl != current.bookUrl ||
          (book.bookUrl.isEmpty && book.title != current.title),
    )
    .toList();

/// 从已抓到的列表页 HTML 按发现规则取书（最简 grid/list 结构）。
///
/// [rules] 用书源的 `ruleExplore`（与发现页同款），不引入第二套列表 DSL；
/// [baseUrl] 用于相对链接补全。纯逻辑，测试不需要联网。
List<NovelSummary> parseRelatedBookItems({
  required String body,
  required String baseUrl,
  required NovelSourceRules rules,
  required NovelBookSource source,
}) {
  if (body.trim().isEmpty || rules.exploreBookList.isEmpty) {
    return const <NovelSummary>[];
  }
  final elements = JsoupAnalyzer(body).getElements(rules.exploreBookList);
  if (elements.isEmpty) return const <NovelSummary>[];

  final books = <NovelSummary>[];
  for (final element in elements) {
    final item = JsoupAnalyzer(element);
    final title = item.getString0(rules.exploreName).trim();
    if (title.isEmpty) continue;
    final rawUrl = item.getString0(rules.exploreBookUrl).trim();
    final bookUrl = _absolute(baseUrl, rawUrl);
    books.add(
      NovelSummary(
        id: bookUrl.isEmpty ? '${source.key}::$title' : bookUrl,
        title: title,
        author: item.getString0(rules.exploreAuthor).trim(),
        coverUrl: _absolute(baseUrl, item.getString0(rules.exploreCoverUrl)),
        sourceName: source.name,
        sourceKey: source.key,
        bookUrl: bookUrl,
      ),
    );
  }
  return books;
}

/// 相对地址补全（与 engine AnalyzeUrl 同款简化版）。
String _absolute(String base, String url) {
  final trimmed = url.trim();
  if (trimmed.isEmpty) return '';
  final parsed = Uri.tryParse(trimmed);
  if (parsed != null && parsed.hasScheme) return trimmed;
  final baseUri = Uri.tryParse(base);
  if (baseUri == null) return trimmed;
  return baseUri.resolve(trimmed).toString();
}
