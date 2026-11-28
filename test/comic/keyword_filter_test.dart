// 关键词屏蔽纯逻辑层单测：三模式语义、ignoreCase、中文独立词、标签冒号、JSON 往返。

import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/comic/keyword/keyword_filter.dart';

KeywordFilterSubject subject({
  String title = '',
  String? subtitle,
  String description = '',
  List<String> tags = const <String>[],
}) => KeywordFilterSubject(
  title: title,
  subtitle: subtitle,
  description: description,
  tags: tags,
);

void main() {
  group('contains 包含文字', () {
    test('正例：标题任意位置命中，偏移指原文', () {
      final filter = ComicKeywordFilter([
        const KeywordRule('银河', mode: KeywordMatchMode.contains),
      ]);
      final hit = filter.match(subject(title: '星舟银河漫游'));
      expect(hit, isNotNull);
      expect(hit!.match.field, KeywordMatchField.title);
      expect(hit.match.snippet, '银河');
      expect(hit.match.start, 2);
    });

    test('反例：标签只按完整相等，不做包含', () {
      final filter = ComicKeywordFilter([
        const KeywordRule('BL', ignoreCase: true),
      ]);
      expect(filter.blocks(subject(tags: const ['BL 漫画'])), isFalse);
      expect(filter.blocks(subject(tags: const ['genre:BL'])), isTrue);
    });

    test('元字符按字面解释，不解释成正则', () {
      final filter = ComicKeywordFilter([
        const KeywordRule('a.b', ignoreCase: true),
      ]);
      expect(filter.blocks(subject(title: 'a.b 短篇')), isTrue);
      expect(filter.blocks(subject(title: 'axxb 短篇')), isFalse);
    });
  });

  group('wholeWord 独立词', () {
    test('正例：空格 / 标点 / 下划线 / 点号分隔', () {
      final filter = ComicKeywordFilter([
        const KeywordRule('bl', mode: KeywordMatchMode.wholeWord),
      ]);
      for (final title in <String>[
        '[BL] 短篇',
        'artist.bl.part01',
        'BL_stories',
        'BL,漫画',
      ]) {
        expect(filter.blocks(subject(title: title)), isTrue, reason: title);
      }
    });

    test('反例：长单词内部不命中', () {
      final filter = ComicKeywordFilter([
        const KeywordRule('bl', mode: KeywordMatchMode.wholeWord),
      ]);
      expect(filter.blocks(subject(title: 'black and white')), isFalse);
      expect(filter.blocks(subject(title: 'blessing')), isFalse);
    });

    test('相邻 Unicode 字母数字不分隔：中文不拆词', () {
      final filter = ComicKeywordFilter([
        const KeywordRule(
          '校园',
          mode: KeywordMatchMode.wholeWord,
          ignoreCase: true,
        ),
      ]);
      // 中文彼此相邻，属于"单词字符"，所以独立词不会命中中文短语内部。
      expect(filter.blocks(subject(title: '校园恋爱故事')), isFalse);
      expect(filter.blocks(subject(title: '校园 恋爱')), isTrue);
    });

    test('重叠出现：首个命中在长词里时继续找后面的边界', () {
      final filter = ComicKeywordFilter([
        const KeywordRule('bl', mode: KeywordMatchMode.wholeWord),
      ]);
      expect(filter.blocks(subject(title: 'black BL')), isTrue);
    });
  });

  group('exactTag 标签完全匹配', () {
    test('只匹配完整标签，不查标题', () {
      final filter = ComicKeywordFilter([
        const KeywordRule('bl', mode: KeywordMatchMode.exactTag),
      ]);
      expect(filter.blocks(subject(title: 'BL 漫画')), isFalse);
      expect(filter.blocks(subject(tags: const ['BL'])), isTrue);
      expect(filter.blocks(subject(tags: const ['genre:BL'])), isTrue);
      expect(filter.blocks(subject(tags: const ['black'])), isFalse);
      expect(filter.blocks(subject(tags: const ['BL stories'])), isFalse);
    });

    test('多冒号只取第一段：genre:BL:other 命中，genre:other:BL 不命中', () {
      final filter = ComicKeywordFilter([
        const KeywordRule('bl', mode: KeywordMatchMode.exactTag),
      ]);
      expect(filter.blocks(subject(tags: const ['genre:BL:other'])), isTrue);
      expect(filter.blocks(subject(tags: const ['genre:other:BL'])), isFalse);
    });

    test('ignoreCase 开关按大小写折叠标签', () {
      final sensitive = ComicKeywordFilter([
        const KeywordRule(
          'BL',
          mode: KeywordMatchMode.exactTag,
          ignoreCase: false,
        ),
      ]);
      expect(sensitive.blocks(subject(tags: const ['BL'])), isTrue);
      expect(sensitive.blocks(subject(tags: const ['bl'])), isFalse);
    });
  });

  group('ignoreCase 与作用域', () {
    test('忽略大小写命中，偏移仍对应原文', () {
      final filter = ComicKeywordFilter([
        const KeywordRule('abc', ignoreCase: true),
      ]);
      final hit = filter.match(subject(title: 'XX AbC YY'));
      expect(hit, isNotNull);
      expect(hit!.match.snippet, 'AbC');
      expect(hit.match.start, 3);
    });

    test('个人列表只应用 allLists 规则，禁用规则永不应用', () {
      const browseRule = KeywordRule('校园');
      const personalRule = KeywordRule('校园', scope: KeywordRuleScope.allLists);
      const disabled = KeywordRule('校园', enabled: false);
      final browse = ComicKeywordFilter.forScope(const [
        browseRule,
        personalRule,
        disabled,
      ], personalList: false);
      final personal = ComicKeywordFilter.forScope(const [
        browseRule,
        personalRule,
        disabled,
      ], personalList: true);
      expect(browse.rules, [browseRule, personalRule]);
      expect(personal.rules, [personalRule]);
    });
  });

  group('JSON 往返与旧格式兼容', () {
    test('五种字段完整往返', () {
      const rule = KeywordRule(
        'bl',
        mode: KeywordMatchMode.wholeWord,
        ignoreCase: false,
        enabled: false,
        scope: KeywordRuleScope.allLists,
      );
      final decoded = KeywordRule.fromJson(rule.toJson());
      expect(decoded, rule);
      final encoded = decoded.toJson();
      expect(encoded['mode'], 'wholeWord');
      expect(encoded['scope'], 'allLists');
    });

    test('上游 options 格式与 legacy 词兼容', () {
      final parsed = KeywordRule.read('bl', 'wholeWord:insensitive');
      expect(parsed.mode, KeywordMatchMode.wholeWord);
      expect(parsed.ignoreCase, isTrue);
      expect(KeywordRule.read('bl', null).ignoreCase, isFalse);
      expect(
        KeywordRule.read('bl', 'not-a-mode:x').mode,
        KeywordMatchMode.contains,
      );
      expect(KeywordRule.fromJson('旧词').ignoreCase, isFalse);
    });

    test('存储 options 与上游语义互认', () {
      const rule = KeywordRule('bl', mode: KeywordMatchMode.exactTag);
      expect(rule.storageOptions, 'exactTag:insensitive');
      final read = KeywordRule.read('bl', rule.storageOptions);
      expect(read.mode, KeywordMatchMode.exactTag);
      expect(read.ignoreCase, isTrue);
    });
  });
}
