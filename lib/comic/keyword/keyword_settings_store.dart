// 关键词规则存储：用 core 的 SettingsRepository kv 落盘，不新增 drift 表。
//
// 抽象一个窄端口 [KeywordSettingsStore]：生产用 [KvKeywordSettingsStore]
// （注入 SettingsRepository），测试用 [MemoryKeywordSettingsStore]（注入
// 初始规则），不碰插件、不碰文件系统。

import 'dart:convert';

import 'package:mimao/core/settings.dart';

import 'keyword_rule.dart';

/// 规则存储端口。快照读写 + 幂等写；UI / 过滤层只认这个接口。
abstract interface class KeywordSettingsStore {
  Future<List<KeywordRule>> loadRules();

  /// 写整份规则快照。返回写入后的规则（顺序稳定）。
  Future<List<KeywordRule>> saveRules(List<KeywordRule> rules);

  /// 个人列表（收藏 / 历史 / 本地）是否也应用规则；默认 false。
  Future<bool> loadFilterPersonal();

  Future<void> saveFilterPersonal(bool value);

  /// 字符串值变化通知（可选）：生产 kv 无监听器，UI 自己刷新。
}

/// kv 键集中在库外可见的常量，便于测试与后续迁移核对。
abstract final class KeywordSettingKeys {
  static const rules = 'comic.keyword.rules';
  static const filterPersonal = 'comic.keyword.filterPersonal';
}

/// 生产实现：规则的增删改在内存中算好后整份写回 kv，读时逐条解析。
/// JSON 坏数据回退空列表——不让坏设置把设置页打不开。
class KvKeywordSettingsStore implements KeywordSettingsStore {
  KvKeywordSettingsStore(this._settings);

  final SettingsRepository _settings;

  @override
  Future<List<KeywordRule>> loadRules() async {
    final raw = await _settings.get(KeywordSettingKeys.rules);
    if (raw == null || raw.isEmpty) return const <KeywordRule>[];
    try {
      final decoded = jsonDecode(raw);
      if (decoded is! List) return const <KeywordRule>[];
      return [
        for (final item in decoded)
          if (item is Map || item is String) KeywordRule.fromJson(item),
      ];
    } on Object {
      return const <KeywordRule>[];
    }
  }

  @override
  Future<List<KeywordRule>> saveRules(List<KeywordRule> rules) async {
    final snapshot = List<KeywordRule>.unmodifiable(rules);
    await _settings.set(
      KeywordSettingKeys.rules,
      jsonEncode([for (final rule in snapshot) rule.toJson()]),
    );
    return snapshot;
  }

  @override
  Future<bool> loadFilterPersonal() =>
      _settings.getBool(KeywordSettingKeys.filterPersonal, fallback: false);

  @override
  Future<void> saveFilterPersonal(bool value) =>
      _settings.setBool(KeywordSettingKeys.filterPersonal, value);
}

/// 内存实现（测试注入 + 无持久化场景回退）。
class MemoryKeywordSettingsStore implements KeywordSettingsStore {
  MemoryKeywordSettingsStore([
    List<KeywordRule>? rules,
    this.filterPersonal = false,
  ]) : _rules = List<KeywordRule>.from(rules ?? const <KeywordRule>[]);

  List<KeywordRule> _rules;
  bool filterPersonal;

  @override
  Future<List<KeywordRule>> loadRules() async =>
      List<KeywordRule>.unmodifiable(_rules);

  @override
  Future<List<KeywordRule>> saveRules(List<KeywordRule> rules) async {
    _rules = List<KeywordRule>.from(rules);
    return List<KeywordRule>.unmodifiable(_rules);
  }

  @override
  Future<bool> loadFilterPersonal() async => filterPersonal;

  @override
  Future<void> saveFilterPersonal(bool value) async => filterPersonal = value;
}

/// CRUD 助手：所有变更都走一次快照写，天然避免并发批量写互相覆盖。
extension KeywordStoreCrud on KeywordSettingsStore {
  Future<bool> contains(String keyword) async {
    final rules = await loadRules();
    return rules.any((rule) => rule.keyword == keyword);
  }

  /// 新增或按关键词替换（关键词本身变化视为新规则，原规则被删除）。
  /// 重复关键词返回 false，调用方据此给「已存在」提示。
  Future<bool> upsert(KeywordRule rule, {KeywordRule? replacing}) async {
    if (rule.keyword.trim().isEmpty) return false;
    final rules = await loadRules();
    if (rules.any(
      (item) =>
          item.keyword == rule.keyword && item.keyword != replacing?.keyword,
    )) {
      return false;
    }
    final updated = <KeywordRule>[];
    for (final item in rules) {
      if (replacing != null && item.keyword == replacing.keyword) {
        updated.add(rule);
      } else if (item.keyword != rule.keyword) {
        updated.add(item);
      }
    }
    if (!updated.any((item) => item.keyword == rule.keyword)) {
      updated.add(rule);
    }
    await saveRules(updated);
    return true;
  }

  Future<void> remove(String keyword) async {
    final rules = await loadRules();
    await saveRules(rules.where((rule) => rule.keyword != keyword).toList());
  }
}
