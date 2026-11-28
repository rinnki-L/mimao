// Task 4 回归：java.put/get 源级变量跨阶段（search → detail → toc）持久化。
//
// native 就绪探测与 CI 严格门统一走 js_native_guard.dart：无 native 库默认
// skip，CI 置 MIMAO_REQUIRE_NATIVE_JS=1 后拿不到库直接 fail，杜绝假绿。
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/novel/analyzer/legado_rule_analyzer.dart';
import 'package:mimao/novel/engine/novel_http_client.dart';
import 'package:mimao/novel/engine/source_variables.dart';
import 'package:mimao/novel/js/legado_js_host.dart';
import 'package:mimao/novel/source/novel_source_model.dart';

import 'js_native_guard.dart';

NovelBookSource _source(String key) => NovelBookSource(
  key: key,
  name: '测试源-$key',
  url: 'https://example.com',
  type: 0,
  enabled: true,
  raw: <String, dynamic>{'bookSourceUrl': 'https://example.com'},
);

class _NoopTransport implements NovelHttpTransport {
  @override
  Future<NovelHttpResponse> send(NovelHttpRequest request) async =>
      NovelHttpResponse(url: request.url, statusCode: 200, body: 'ok');

  @override
  void close() {}
}

/// 按引擎的真实装配方式建一个 analyzer + host（共享同一张源级表）。
({LegadoJsHost host, LegadoRuleAnalyzer analyzer, NovelSourceVariables store})
_wired(String sourceKey) {
  final store = NovelSourceVariables();
  final host = LegadoJsHost(
    transport: _NoopTransport(),
    source: _source(sourceKey),
    sourceVariables: store,
    sourceKey: sourceKey,
  );
  final analyzer = LegadoRuleAnalyzer(
    content: '',
    baseUrl: 'https://example.com',
    jsRunner: host.evaluate,
    sourceVariables: store,
    sourceKey: sourceKey,
  );
  return (host: host, analyzer: analyzer, store: store);
}

RuleJsContext _context(LegadoRuleAnalyzer analyzer) => RuleJsContext(
  callbacks: analyzer,
  result: '',
  baseUrl: 'https://example.com',
);

void main() {
  if (!hasNativeQuickJs()) {
    if (requireNativeQuickJs) {
      test('CI 缺少 QuickJS native 库——源级变量回归必须真跑，不允许 skip', () {
        fail(missingNativeMessage);
      });
      return;
    }
    test('skip：缺少 native QuickJS 库', () {}, skip: skipReason());
    return;
  }

  test('search 阶段 java.put 后 detail/toc 阶段 java.get 读到同一张表', () async {
    final wired = _wired('srcA');
    addTearDown(wired.host.dispose);
    final context = _context(wired.analyzer);

    // 模拟 search 阶段写入 bid。
    await wired.host.evaluate('java.put("bid", "X"); "ok"', context);
    expect(wired.store.get('srcA', 'bid'), 'X');

    // 新建 analyzer（模拟 detail 阶段的新实例），注入同一张源级表。
    final detailAnalyzer = LegadoRuleAnalyzer(
      content: '',
      jsRunner: wired.host.evaluate,
      sourceVariables: wired.store,
      sourceKey: 'srcA',
    );
    final detailContext = _context(detailAnalyzer);
    expect(await wired.host.evaluate('java.get("bid")', detailContext), 'X');

    // toc 阶段同样可读；走 URL 规则执行链（AnalyzeUrl 内部新建 analyzer）。
    final tocAnalyzer = LegadoRuleAnalyzer(
      content: '',
      jsRunner: wired.host.evaluate,
      sourceVariables: wired.store,
      sourceKey: 'srcA',
    );
    expect(
      await wired.host.evaluate('java.get("bid")', _context(tocAnalyzer)),
      'X',
    );
  });

  test('不同 sourceKey 变量互不串', () async {
    final a = _wired('srcA');
    final b = _wired('srcB');
    addTearDown(a.host.dispose);
    addTearDown(b.host.dispose);

    await a.host.evaluate('java.put("bid", "A"); "ok"', _context(a.analyzer));
    await b.host.evaluate('java.put("bid", "B"); "ok"', _context(b.analyzer));

    expect(a.store.get('srcA', 'bid'), 'A');
    expect(a.store.get('srcB', 'bid'), '');
    expect(b.store.get('srcB', 'bid'), 'B');
    expect(b.store.get('srcA', 'bid'), '');
    expect(await a.host.evaluate('java.get("bid")', _context(a.analyzer)), 'A');
    expect(await b.host.evaluate('java.get("bid")', _context(b.analyzer)), 'B');
  });

  test('整段重放：java.put 同值幂等，不产生副作用双写', () async {
    final wired = _wired('srcA');
    addTearDown(wired.host.dispose);
    final context = _context(wired.analyzer);

    // 网络调用前 put，预取重放整段脚本；持久表里的值仍是单一值。
    await wired.host.evaluate(
      'java.put("bid", "X"); '
      'var b = java.ajax("https://example.com/page"); '
      'java.get("bid")',
      context,
    );
    // 快照只有一份；没有因重放写出额外的变量条目。
    expect(wired.store.snapshot('srcA'), <String, String>{'bid': 'X'});
  });

  test('gInt/index 是局部计数器，不写进源级持久表', () async {
    final wired = _wired('srcA');
    addTearDown(wired.host.dispose);
    final analyzer = LegadoRuleAnalyzer(
      content: '',
      jsRunner: wired.host.evaluate,
      sourceVariables: wired.store,
      sourceKey: 'srcA',
    );
    await wired.host.evaluate(
      'java.put("gInt", "1"); java.put("index", "3"); "ok"',
      _context(analyzer),
    );
    expect(wired.store.snapshot('srcA'), isEmpty);
  });
}
