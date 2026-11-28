// 关键词屏蔽规则模型——纯 Dart，零 Flutter 依赖。
//
// 语义对照上游 Venera Next 的 foundation/keyword_rule.dart，但按本仓需要
// 增加了 enabled / 作用域，并把「不区分大小写」统一表达为 ignoreCase。
// 用户输入的关键词永远是字面文字，不解释成正则。

/// 匹配方式。
enum KeywordMatchMode {
  /// 标题 / 副标题 / 简介中包含这段文字；标签按完整标签比较。
  contains,

  /// 独立词：空格、标点、点号、下划线分隔；相邻 Unicode 字母 / 数字 / 组合标记不分隔。
  wholeWord,

  /// 只匹配完整标签或命名空间后的名称，不检查标题 / 简介。
  exactTag,
}

/// 命中字段（隐藏原因展示用）。
enum KeywordMatchField { title, subtitle, description, tag }

/// 规则作用域：浏览页默认生效；个人列表需显式打开。
enum KeywordRuleScope { browseOnly, allLists }

/// 一条关键词规则。
class KeywordRule {
  const KeywordRule(
    this.keyword, {
    this.mode = KeywordMatchMode.contains,
    this.ignoreCase = true,
    this.enabled = true,
    this.scope = KeywordRuleScope.browseOnly,
  });

  /// 旧版纯词列表升级来的规则：区分大小写 + 包含文字。
  const KeywordRule.legacy(this.keyword, {this.ignoreCase = false})
    : mode = KeywordMatchMode.contains,
      enabled = true,
      scope = KeywordRuleScope.browseOnly;

  final String keyword;
  final KeywordMatchMode mode;
  final bool ignoreCase;
  final bool enabled;
  final KeywordRuleScope scope;

  /// 新规则默认忽略大小写；1–3 个英文字母建议独立词。
  factory KeywordRule.suggested(String keyword, {bool tag = false}) {
    final word = tag ? keyword : keyword.trim();
    final short = RegExp(r'^[a-zA-Z]{1,3}$').hasMatch(word);
    return KeywordRule(
      keyword,
      mode: tag
          ? KeywordMatchMode.exactTag
          : short
          ? KeywordMatchMode.wholeWord
          : KeywordMatchMode.contains,
    );
  }

  /// 兼容上游 `blockedWordRules` 的 `mode:sensitive|insensitive` 字符串。
  /// 解析不了时退回旧规则语义（区分大小写 + 包含文字）。
  factory KeywordRule.read(String keyword, String? options) {
    final parts = options?.split(':');
    if (parts != null && parts.length == 2 && keyword.trim().isNotEmpty) {
      final mode = switch (parts[0]) {
        'contains' => KeywordMatchMode.contains,
        'wholeWord' => KeywordMatchMode.wholeWord,
        'exactTag' => KeywordMatchMode.exactTag,
        _ => null,
      };
      final ignoreCase = switch (parts[1]) {
        'insensitive' => true,
        'sensitive' => false,
        _ => null,
      };
      if (mode != null && ignoreCase != null) {
        return KeywordRule(keyword, mode: mode, ignoreCase: ignoreCase);
      }
    }
    return KeywordRule.legacy(keyword);
  }

  /// 与上游词选项互通的紧凑格式（null = 旧词，无选项）。
  String? get storageOptions =>
      '${mode.name}:${ignoreCase ? 'insensitive' : 'sensitive'}';

  Map<String, Object?> toJson() => <String, Object?>{
    'keyword': keyword,
    'mode': mode.name,
    'ignoreCase': ignoreCase,
    'enabled': enabled,
    'scope': scope.name,
  };

  /// 兼容三种历史形态：纯字符串（旧词列表）、Map（新规则）、`options` 字符串。
  factory KeywordRule.fromJson(Object? json) {
    if (json is String) return KeywordRule.legacy(json);
    if (json is! Map) return const KeywordRule.legacy('');
    final keyword = (json['keyword'] ?? '').toString();
    final options = json['options'] as String?;
    if (options != null) return KeywordRule.read(keyword, options);
    final mode = _enumByName(
      KeywordMatchMode.values,
      json['mode'],
      KeywordMatchMode.contains,
    );
    final scope = _enumByName(
      KeywordRuleScope.values,
      json['scope'],
      KeywordRuleScope.browseOnly,
    );
    final bool ignoreCase;
    if (json.containsKey('ignoreCase')) {
      ignoreCase = json['ignoreCase'] == true;
    } else {
      // 上游旧字段是 caseSensitive（语义相反）。
      ignoreCase = json['caseSensitive'] != true;
    }
    return KeywordRule(
      keyword,
      mode: mode,
      ignoreCase: ignoreCase,
      enabled: json['enabled'] != false,
      scope: scope,
    );
  }

  KeywordRule copyWith({
    String? keyword,
    KeywordMatchMode? mode,
    bool? ignoreCase,
    bool? enabled,
    KeywordRuleScope? scope,
  }) => KeywordRule(
    keyword ?? this.keyword,
    mode: mode ?? this.mode,
    ignoreCase: ignoreCase ?? this.ignoreCase,
    enabled: enabled ?? this.enabled,
    scope: scope ?? this.scope,
  );

  @override
  bool operator ==(Object other) =>
      other is KeywordRule &&
      keyword == other.keyword &&
      mode == other.mode &&
      ignoreCase == other.ignoreCase &&
      enabled == other.enabled &&
      scope == other.scope;

  @override
  int get hashCode => Object.hash(keyword, mode, ignoreCase, enabled, scope);
}

/// 一次命中：偏移量指原文（含忽略大小写匹配），供试匹配与隐藏原因共用。
class KeywordMatch {
  const KeywordMatch({
    required this.rule,
    required this.field,
    required this.text,
    required this.start,
    required this.end,
  });

  final KeywordRule rule;
  final KeywordMatchField field;
  final String text;
  final int start;
  final int end;

  /// 命中的原文片段。
  String get snippet => text.substring(start, end);
}

T _enumByName<T extends Enum>(List<T> values, Object? raw, T fallback) {
  if (raw is! String) return fallback;
  for (final value in values) {
    if (value.name == raw) return value;
  }
  return fallback;
}
