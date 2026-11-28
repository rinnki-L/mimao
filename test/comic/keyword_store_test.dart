// 关键词规则存储测试：内存实现 CRUD + kv 实现 JSON 往返（用内存 AppDb）。

import 'package:drift/native.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/comic/keyword/keyword_rule.dart';
import 'package:mimao/comic/keyword/keyword_settings_store.dart';
import 'package:mimao/core/db.dart';
import 'package:mimao/core/settings.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('内存 store', () {
    test('CRUD：upsert / 重复拒绝 / 替换 / remove', () async {
      final store = MemoryKeywordSettingsStore();
      await store.upsert(const KeywordRule('银河'));
      await store.upsert(const KeywordRule('校园'));

      expect(await store.contains('银河'), isTrue);
      expect(await store.upsert(const KeywordRule('银河')), isFalse);
      expect(await store.upsert(const KeywordRule('星海')), isTrue);

      await store.upsert(
        const KeywordRule('银河', mode: KeywordMatchMode.wholeWord),
        replacing: const KeywordRule('银河'),
      );
      final rules = await store.loadRules();
      expect(
        rules.firstWhere((r) => r.keyword == '银河').mode,
        KeywordMatchMode.wholeWord,
      );

      await store.remove('校园');
      expect(await store.contains('校园'), isFalse);
    });

    test('个人列表开关持久化', () async {
      final store = MemoryKeywordSettingsStore();
      expect(await store.loadFilterPersonal(), isFalse);
      await store.saveFilterPersonal(true);
      expect(await store.loadFilterPersonal(), isTrue);
    });
  });

  group('kv store', () {
    test('JSON 往返与坏数据回退', () async {
      final db = AppDb.forTesting(NativeDatabase.memory());
      addTearDown(db.close);
      final store = KvKeywordSettingsStore(SettingsRepository(db));

      expect(await store.loadRules(), isEmpty);
      await store.saveRules(<KeywordRule>[
        const KeywordRule(
          'bl',
          mode: KeywordMatchMode.wholeWord,
          ignoreCase: false,
          enabled: false,
          scope: KeywordRuleScope.allLists,
        ),
      ]);
      await store.saveFilterPersonal(true);

      final rules = await store.loadRules();
      expect(
        rules.single,
        const KeywordRule(
          'bl',
          mode: KeywordMatchMode.wholeWord,
          ignoreCase: false,
          enabled: false,
          scope: KeywordRuleScope.allLists,
        ),
      );
      expect(await store.loadFilterPersonal(), isTrue);

      // 坏数据回退空列表，不抛异常。
      await SettingsRepository(db).set(KeywordSettingKeys.rules, '{ broken');
      expect(await store.loadRules(), isEmpty);
    });
  });
}
