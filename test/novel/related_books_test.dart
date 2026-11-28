// Task 6b 纯逻辑：relatedBooks 配置解析 + 列表页取书 + 当前书过滤。
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/novel/engine/related_books.dart';
import 'package:mimao/novel/models/novel_models.dart';
import 'package:mimao/novel/source/novel_source_model.dart';

NovelBookSource _source() => NovelBookSource(
  key: 'src1',
  name: '测试源',
  url: 'https://site.test',
  type: 0,
  enabled: true,
  raw: <String, dynamic>{'bookSourceUrl': 'https://site.test'},
);

const String _listHtml = '''
<html><body><ul class="result">
<li><a href="/book/1">当前书</a><span class="author">作者一</span></li>
<li><a href="/book/2">相关书二</a><span class="author">作者二</span>
    <img src="/cover/2.jpg"></li>
</ul></body></html>
''';

void main() {
  group('parseRelatedBookModules', () {
    test('正常数组：解析 key/title/url，缺字段留空', () {
      final defs = parseRelatedBookModules(
        '[{"key":"a","title":"同作者","url":"/list?a={{key}}"},'
        '{"title":"同系列","url":"/series"}]',
      );
      expect(defs, hasLength(2));
      expect(defs[0].key, 'a');
      expect(defs[0].title, '同作者');
      expect(defs[0].url, '/list?a={{key}}');
      expect(defs[1].key, '');
      expect(defs[1].title, '同系列');
    });

    test('空/坏配置返回空：null、空串、非数组、缺 url 的元素', () {
      expect(parseRelatedBookModules(null), isEmpty);
      expect(parseRelatedBookModules(''), isEmpty);
      expect(parseRelatedBookModules('  '), isEmpty);
      expect(parseRelatedBookModules('{"key":"a"}'), isEmpty);
      expect(parseRelatedBookModules('[{"title":"无地址"}]'), isEmpty);
      expect(
        parseRelatedBookModules('[1, "x", null, {"url":"/ok"}]'),
        hasLength(1),
      );
      expect(hasRelatedBooks(null), isFalse);
      expect(hasRelatedBooks('[{"url":"/ok"}]'), isTrue);
    });

    test('宽松 JSON：单引号与尾逗号也能解析', () {
      final defs = parseRelatedBookModules("[{'title':'推荐','url':'/rec',}]");
      expect(defs, hasLength(1));
      expect(defs.single.title, '推荐');
    });
  });

  test('expandRelatedBookUrl 替换 {{key}}', () {
    expect(expandRelatedBookUrl('/list?q={{key}}', '书名'), '/list?q=书名');
  });

  test('parseRelatedBookItems 按发现规则取书并补全相对链接', () {
    final rules = NovelSourceRules(<String, dynamic>{
      'ruleExplore': <String, dynamic>{
        'bookList': 'class.result@li',
        'name': 'a@text',
        'author': 'class.author@text',
        'bookUrl': 'a@href',
        'coverUrl': 'img@src',
      },
    });
    final books = parseRelatedBookItems(
      body: _listHtml,
      baseUrl: 'https://site.test/list',
      rules: rules,
      source: _source(),
    );
    expect(books, hasLength(2));
    expect(books[0].title, '当前书');
    expect(books[0].bookUrl, 'https://site.test/book/1');
    expect(books[1].title, '相关书二');
    expect(books[1].author, '作者二');
    expect(books[1].coverUrl, 'https://site.test/cover/2.jpg');
    expect(books[1].sourceKey, 'src1');
    expect(books[1].sourceName, '测试源');
  });

  test('parseRelatedBookItems 空规则/空页面返回空', () {
    final rules = NovelSourceRules(<String, dynamic>{
      'ruleExplore': <String, dynamic>{'bookList': 'class.result@li'},
    });
    expect(
      parseRelatedBookItems(
        body: '',
        baseUrl: 'https://site.test',
        rules: rules,
        source: _source(),
      ),
      isEmpty,
    );
    expect(
      parseRelatedBookItems(
        body: '<html></html>',
        baseUrl: 'https://site.test',
        rules: NovelSourceRules(<String, dynamic>{}),
        source: _source(),
      ),
      isEmpty,
    );
  });

  test('filterCurrentBook 过滤当前书（同地址）', () {
    final current = NovelSummary(
      id: 'https://site.test/book/1',
      title: '当前书',
      bookUrl: 'https://site.test/book/1',
      sourceKey: 'src1',
    );
    final other = NovelSummary(
      id: 'https://site.test/book/2',
      title: '相关书二',
      bookUrl: 'https://site.test/book/2',
      sourceKey: 'src1',
    );
    expect(
      filterCurrentBook(<NovelSummary>[current, other], current),
      <NovelSummary>[other],
    );
  });
}
