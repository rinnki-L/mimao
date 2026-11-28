// 关键词过滤核心——纯函数、零 Flutter 依赖。
//
// 语义对齐上游 Venera Next 的 foundation/keyword_filter.dart：
// - 关键词始终按字面文字解释（不跑用户提供的正则）；
// - contains：标题/副标题/简介任意位置包含；标签必须完整相等；
// - wholeWord：文字中的独立词；标签仍按完整相等；
// - exactTag：只检查标签，且只比较完整标签或第一个冒号后的第一段。
// 不引入上游的偏好系统全局状态；规则从外部传入。

import 'keyword_rule.dart';

export 'keyword_rule.dart';

/// 过滤一条漫画信息的结果：命中规则与第一个实际命中位置。
class ComicKeywordHit {
  const ComicKeywordHit({required this.rule, required this.match});

  final KeywordRule rule;
  final KeywordMatch match;
}

/// 输入统一的小模型（避免过滤层依赖 UI 的 ComicSummary）。
class KeywordFilterSubject {
  const KeywordFilterSubject({
    required this.title,
    this.subtitle,
    this.description = '',
    this.tags = const <String>[],
  });

  final String title;
  final String? subtitle;
  final String description;
  final List<String> tags;
}

class ComicKeywordFilter {
  ComicKeywordFilter(Iterable<KeywordRule> rules)
    : rules = List.unmodifiable(rules);

  /// 只启用启用、且作用域覆盖当前场景的规则。
  factory ComicKeywordFilter.forScope(
    Iterable<KeywordRule> rules, {
    required bool personalList,
  }) => ComicKeywordFilter(
    rules.where(
      (rule) =>
          rule.enabled &&
          (!personalList || rule.scope == KeywordRuleScope.allLists),
    ),
  );

  final List<KeywordRule> rules;

  bool get isEmpty => rules.isEmpty;

  /// 是否命中（只关心布尔的场景用）。
  bool blocks(KeywordFilterSubject subject) => match(subject) != null;

  /// 只取首个命中的关键词文本（对齐上游 firstComicMatch）。
  String? firstKeyword(KeywordFilterSubject subject) =>
      match(subject)?.rule.keyword;

  /// 首个命中（含字段与偏移量），供试匹配与隐藏原因展示。
  ComicKeywordHit? match(KeywordFilterSubject subject) {
    for (final rule in rules) {
      if (rule.mode != KeywordMatchMode.exactTag) {
        final textMatch =
            _textMatch(rule, subject.title, KeywordMatchField.title) ??
            (subject.subtitle == null
                ? null
                : _textMatch(
                    rule,
                    subject.subtitle!,
                    KeywordMatchField.subtitle,
                  )) ??
            _textMatch(
              rule,
              subject.description,
              KeywordMatchField.description,
            );
        if (textMatch != null) {
          return ComicKeywordHit(rule: rule, match: textMatch);
        }
      }
      for (final tag in subject.tags) {
        final tagMatch = _tagMatch(rule, tag);
        if (tagMatch != null) {
          return ComicKeywordHit(rule: rule, match: tagMatch);
        }
      }
    }
    return null;
  }

  /// 同一条规则对所有输入的全部命中（隐藏原因列表可展示所有命中字段）。
  List<ComicKeywordHit> allMatches(KeywordFilterSubject subject) {
    final hits = <ComicKeywordHit>[];
    for (final rule in rules) {
      if (rule.mode != KeywordMatchMode.exactTag) {
        for (final (text, field) in <(String, KeywordMatchField)>[
          (subject.title, KeywordMatchField.title),
          if (subject.subtitle != null)
            (subject.subtitle!, KeywordMatchField.subtitle),
          (subject.description, KeywordMatchField.description),
        ]) {
          final found = _textMatch(rule, text, field);
          if (found != null) {
            hits.add(ComicKeywordHit(rule: rule, match: found));
          }
        }
      }
      for (final tag in subject.tags) {
        final found = _tagMatch(rule, tag);
        if (found != null) {
          hits.add(ComicKeywordHit(rule: rule, match: found));
        }
      }
    }
    return hits;
  }
}

/// 文字匹配：contains 直接用字面 indexOf；wholeWord 额外检查两侧边界。
/// 忽略大小写用 RegExp 折叠，并把偏移映射回原文（避免大小写长度变化导致偏移漂移）。
KeywordMatch? _textMatch(
  KeywordRule rule,
  String text,
  KeywordMatchField field,
) {
  if (rule.keyword.isEmpty) {
    // 空关键词：contains 可视为命中（上游 legacy 保留此语义），wholeWord 永不命中。
    return rule.mode == KeywordMatchMode.contains
        ? KeywordMatch(rule: rule, field: field, text: text, start: 0, end: 0)
        : null;
  }
  var from = 0;
  while (from <= text.length) {
    final int start;
    final int end;
    if (rule.ignoreCase) {
      final match = RegExp(
        RegExp.escape(rule.keyword),
        caseSensitive: false,
        unicode: true,
      ).firstMatch(text.substring(from));
      if (match == null) return null;
      start = from + match.start;
      end = from + match.end;
    } else {
      final index = text.indexOf(rule.keyword, from);
      if (index < 0) return null;
      start = index;
      end = index + rule.keyword.length;
    }
    if (rule.mode != KeywordMatchMode.wholeWord ||
        (!_hasWordCharacterBefore(text, start) &&
            !_hasWordCharacterAfter(text, end))) {
      return KeywordMatch(
        rule: rule,
        field: field,
        text: text,
        start: start,
        end: end,
      );
    }
    // 首个命中落在更长单词里：从下一个字符继续找重叠出现。
    from = start + 1;
  }
  return null;
}

KeywordMatch? _tagMatch(KeywordRule rule, String tag) {
  bool equal(String value) => rule.ignoreCase
      ? value.toLowerCase() == rule.keyword.toLowerCase()
      : value == rule.keyword;

  if (equal(tag)) {
    return KeywordMatch(
      rule: rule,
      field: KeywordMatchField.tag,
      text: tag,
      start: 0,
      end: tag.length,
    );
  }
  // 多冒号只取第一个冒号后的第一段：genre:BL:other 可被 BL 命中，
  // genre:other:BL 不会。
  final colon = tag.indexOf(':');
  if (colon < 0) return null;
  final nextColon = tag.indexOf(':', colon + 1);
  final end = nextColon < 0 ? tag.length : nextColon;
  if (!equal(tag.substring(colon + 1, end))) return null;
  return KeywordMatch(
    rule: rule,
    field: KeywordMatchField.tag,
    text: tag,
    start: colon + 1,
    end: end,
  );
}

final RegExp _wordCharacter = RegExp(r'[\p{L}\p{N}\p{M}]', unicode: true);

bool _hasWordCharacterBefore(String text, int offset) {
  if (offset == 0) return false;
  var start = offset - 1;
  // 退一格取完整 Unicode 码点（代理对）。
  if (start > 0 && _isLowSurrogate(text.codeUnitAt(start))) start--;
  return _wordCharacter.hasMatch(text.substring(start, offset));
}

bool _hasWordCharacterAfter(String text, int offset) {
  if (offset == text.length) return false;
  var end = offset + 1;
  if (end < text.length && _isHighSurrogate(text.codeUnitAt(offset))) end++;
  return _wordCharacter.hasMatch(text.substring(offset, end));
}

bool _isLowSurrogate(int value) => value >= 0xdc00 && value <= 0xdfff;
bool _isHighSurrogate(int value) => value >= 0xd800 && value <= 0xdbff;
