// 关键词屏蔽控制器测试：filterFor 的个人列表保留语义（默认开关关=不过滤、
// 开=只应用「全部列表」规则）与过滤器缓存。
// 全部走内存 store，不碰插件 / 文件。

import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/comic/keyword/keyword_controller.dart';
import 'package:mimao/comic/keyword/keyword_filter.dart';
import 'package:mimao/comic/keyword/keyword_settings_store.dart';

KeywordFilterSubject subject(String title) => KeywordFilterSubject(title: title);

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  const browseRule = KeywordRule('银河');
  const allListsRule = KeywordRule('校园', scope: KeywordRuleScope.allLists);

  group('filterFor 个人列表保留语义', () {
    test('默认（总开关关）：个人列表不应用任何规则，个人列表漫画被保留', () async {
      final controller = ComicKeywordController(
        MemoryKeywordSettingsStore([browseRule, allListsRule]),
        autoLoad: false,
      );
      await controller.load();
      expect(controller.filterPersonal, isFalse);

      final personal = controller.filterFor(personalList: true);
      expect(personal.isEmpty, isTrue);
      expect(personal.blocks(subject('银河漫游')), isFalse);
      expect(personal.blocks(subject('校园恋爱')), isFalse);
    });

    test('总开关开：个人列表只应用作用域为「全部列表」的规则', () async {
      final controller = ComicKeywordController(
        MemoryKeywordSettingsStore([browseRule, allListsRule], true),
        autoLoad: false,
      );
      await controller.load();

      final personal = controller.filterFor(personalList: true);
      expect(
        personal.rules.map((rule) => rule.keyword),
        <String>['校园'],
      );
      expect(personal.blocks(subject('银河漫游')), isFalse);
      expect(personal.blocks(subject('校园恋爱')), isTrue);
    });

    test('浏览页（搜索 / 发现 / 分类）恒应用全部启用规则，与开关无关', () async {
      final controller = ComicKeywordController(
        MemoryKeywordSettingsStore([browseRule, allListsRule]),
        autoLoad: false,
      );
      await controller.load();
      final browse = controller.filterFor(personalList: false);
      expect(
        browse.rules.map((rule) => rule.keyword),
        <String>['银河', '校园'],
      );
      expect(browse.blocks(subject('星舟银河漫游')), isTrue);
    });

    test('开关切换后语义跟着变（allLists 规则需总开关放行才进个人列表）', () async {
      final controller = ComicKeywordController(
        MemoryKeywordSettingsStore([allListsRule]),
        autoLoad: false,
      );
      await controller.load();
      expect(controller.filterFor(personalList: true).isEmpty, isTrue);

      await controller.setFilterPersonal(true);
      expect(
        controller.filterFor(personalList: true).rules,
        <KeywordRule>[allListsRule],
      );

      await controller.setFilterPersonal(false);
      expect(controller.filterFor(personalList: true).isEmpty, isTrue);
    });

    test('规则变更后过滤器随 load() 重建（缓存不串旧数据）', () async {
      final controller = ComicKeywordController(
        MemoryKeywordSettingsStore([browseRule]),
        autoLoad: false,
      );
      await controller.load();
      final first = controller.filterFor(personalList: false);
      expect(first.blocks(subject('银河漫游')), isTrue);

      await controller.remove('银河');
      final second = controller.filterFor(personalList: false);
      expect(second.isEmpty, isTrue);
      expect(identical(first, second), isFalse);
    });

    test('同一份规则下 filterFor 复用同一过滤器实例（不重复编译）', () async {
      final controller = ComicKeywordController(
        MemoryKeywordSettingsStore([browseRule, allListsRule]),
        autoLoad: false,
      );
      await controller.load();
      final a = controller.filterFor(personalList: false);
      final b = controller.filterFor(personalList: false);
      expect(identical(a, b), isTrue);
    });
  });
}
