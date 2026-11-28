// Task 4 端到端回归：真实 LegadoNovelEngine 上 search 阶段写入 java.put('bid')
// 后 detail/toc 阶段读到它——复现书旗小说等源「目录取不到」的根因。
//
// native 就绪探测与 CI 严格门统一走 js_native_guard.dart。
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/novel/engine/legado_engine.dart';
import 'package:mimao/novel/engine/novel_http_client.dart';
import 'package:mimao/novel/models/novel_models.dart';
import 'package:mimao/novel/source/novel_source_model.dart';

import 'js_native_guard.dart';

/// 假传输：/search 返回一本书，其 bookUrl 指向一个 @js: 地址（从 java.get 读 bid），
/// 详情/目录页按 bid 分派正文。
class _VariableTransport implements NovelHttpTransport {
  final List<String> requested = <String>[];

  @override
  Future<NovelHttpResponse> send(NovelHttpRequest request) async {
    requested.add(request.url);
    final url = request.url;
    if (url.contains('/search')) {
      return NovelHttpResponse(
        url: url,
        statusCode: 200,
        body: '''
<html><body><ul class="result"><li>
<a href="/book/1">书名一</a><span class="author">作者一</span>
</li></ul></body></html>
''',
      );
    }
    if (url.contains('/book/1')) {
      // 目录页把 bid 拼进标题，验证 toc 阶段 java.get 读到 search 写入的值。
      return NovelHttpResponse(
        url: url,
        statusCode: 200,
        body: '''
<html><body>
<h1>书名一</h1><a class="toc" href="/book/1/toc">目录</a>
<ul class="chapters"><li><a href="/book/1/1">第一章</a></li></ul>
</body></html>
''',
      );
    }
    return NovelHttpResponse(url: url, statusCode: 200, body: '<html></html>');
  }

  @override
  void close() {}
}

NovelBookSource _source() => NovelBookSource(
  key: 'src-var',
  name: '变量源',
  url: 'https://site.test',
  type: 0,
  enabled: true,
  raw: <String, dynamic>{
    'bookSourceUrl': 'https://site.test',
    // searchUrl 的 @js: 在 URL 解析阶段执行 java.put('bid','X')。
    'searchUrl':
        '@js:java.put("bid","X"); "https://site.test/search?q={{key}}"',
    'ruleSearch': <String, dynamic>{
      'bookList': 'class.result@li',
      'name': 'a@text',
      'author': 'class.author@text',
      'bookUrl': 'a@href',
    },
    'ruleBookInfo': <String, dynamic>{
      'name': 'h1@text',
      'tocUrl': 'a.toc@href',
    },
    'ruleToc': <String, dynamic>{
      'chapterList': 'class.chapters@li',
      'chapterName': 'a@text',
      'chapterUrl': 'a@href',
      // 目录规则从源级变量读 bid 拼进章名；读到 X 才说明跨阶段持久化生效。
      'formatJs': 'title + "-" + java.get("bid")',
    },
  },
);

void main() {
  if (!hasNativeQuickJs()) {
    if (requireNativeQuickJs) {
      test('CI 缺少 QuickJS native 库——源级变量端到端必须真跑，不允许 skip', () {
        fail(missingNativeMessage);
      });
      return;
    }
    test('skip：缺少 native QuickJS 库', () {}, skip: skipReason());
    return;
  }

  test('真实引擎：search 写入 bid，toc 阶段 formatJs 读到 X', () async {
    final transport = _VariableTransport();
    final engine = LegadoNovelEngine(transport: transport);
    addTearDown(engine.close);

    final books = await engine.searchSource(_source(), '关键词');
    expect(books, hasLength(1));
    expect(engine.sourceVariables.get('src-var', 'bid'), 'X');

    final detail = await engine.bookDetail(
      _source(),
      NovelRef(
        id: books.first.id,
        sourceName: books.first.sourceName,
        sourceKey: 'src-var',
        bookUrl: books.first.bookUrl,
      ),
    );
    expect(detail.chapters, hasLength(1));
    expect(detail.chapters.single.title, '第一章-X');
  });
}
