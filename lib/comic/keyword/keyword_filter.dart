// 关键词过滤核心——纯函数、零 Flutter 依赖。
//
// 语义对齐上游 Venera Next 的 foundation/keyword_filter.dart：
// - 关键词始终按字面文字解释（不跑用户提供的正则）；
// - contains：标题/副标题/简介任意位置包含；标签必须完整相等；
// - wholeWord：文字中的独立词；标签仍按完整相等；
// - exactTag：只检查标签，且只比较完整标签或第一个冒号后的第一段。
// 不引入上游的偏好系统全局状态；规则从外部传入。
//
// 大规则集性能：过滤器构造时按规则预编译匹配材料（忽略大小写的正则只编译
// 一次、小写关键词复用），逐条扫描走原生 indexOf / 懒惰 allMatches，不在
// 匹配循环里新建 RegExp 或切 substring。控制器缓存过滤器实例（见
// keyword_controller.dart），列表每次重建不再重新编译。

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
    : _rules = _unmodifiable(rules);

  /// 只启用启用、且作用域覆盖当前场景的规则。
  factory ComicKeywordFilter.forScope(
    Iterable<KeywordRule> rules, {
    required bool personalList,
  }) => ComicKeywordFilter(
    _unmodifiable(
      rules.where(
        (rule) =>
            rule.enabled &&
            (!personalList || rule.scope == KeywordRuleScope.allLists),
      ),
    ),
  );

  final List<KeywordRule> _rules;

  /// 编译产物按需构建：过滤器被构造但从未参与匹配时零开销。
  late final List<_CompiledRule> _compiled = [
    for (final rule in _rules) _CompiledRule(rule),
  ];

  List<KeywordRule> get rules => _rules;

  bool get isEmpty => _rules.isEmpty;

  /// 是否命中（只关心布尔的场景用）。
  bool blocks(KeywordFilterSubject subject) => match(subject) != null;

  /// 只取首个命中的关键词文本（对齐上游 firstComicMatch）。
  String? firstKeyword(KeywordFilterSubject subject) =>
      match(subject)?.rule.keyword;

  /// 首个命中（含字段与偏移量），供试匹配与隐藏原因展示。
  ComicKeywordHit? match(KeywordFilterSubject subject) {
    for (final compiled in _compiled) {
      final rule = compiled.rule;
      if (rule.mode != KeywordMatchMode.exactTag) {
        final textMatch =
            _textMatch(compiled, subject.title, KeywordMatchField.title) ??
            (subject.subtitle == null
                ? null
                : _textMatch(
                    compiled,
                    subject.subtitle!,
                    KeywordMatchField.subtitle,
                  )) ??
            _textMatch(
              compiled,
              subject.description,
              KeywordMatchField.description,
            );
        if (textMatch != null) {
          return ComicKeywordHit(rule: rule, match: textMatch);
        }
      }
      for (final tag in subject.tags) {
        final tagMatch = _tagMatch(compiled, tag);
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
    for (final compiled in _compiled) {
      final rule = compiled.rule;
      if (rule.mode != KeywordMatchMode.exactTag) {
        for (final (text, field) in <(String, KeywordMatchField)>[
          (subject.title, KeywordMatchField.title),
          if (subject.subtitle != null)
            (subject.subtitle!, KeywordMatchField.subtitle),
          (subject.description, KeywordMatchField.description),
        ]) {
          final found = _textMatch(compiled, text, field);
          if (found != null) {
            hits.add(ComicKeywordHit(rule: rule, match: found));
          }
        }
      }
      for (final tag in subject.tags) {
        final found = _tagMatch(compiled, tag);
        if (found != null) {
          hits.add(ComicKeywordHit(rule: rule, match: found));
        }
      }
    }
    return hits;
  }
}

List<KeywordRule> _unmodifiable(Iterable<KeywordRule> rules) =>
    List<KeywordRule>.unmodifiable(rules);

/// 一条规则的预编译匹配材料。正则与小写关键词都惰性初始化——过滤器实例
/// 被缓存复用时（见 keyword_controller.dart）只编译一次。
class _CompiledRule {
  _CompiledRule(this.rule);

  final KeywordRule rule;

  /// 忽略大小写文字匹配用；空关键词 / 区分大小写为 null（走原生 indexOf）。
  late final RegExp? _folded = rule.ignoreCase && rule.keyword.isNotEmpty
      ? RegExp(RegExp.escape(rule.keyword), caseSensitive: false, unicode: true)
      : null;

  late final String _foldedTag = rule.keyword.toLowerCase();
}

/// 文字匹配：contains 直接用字面 indexOf；wholeWord 额外检查两侧边界。
/// 忽略大小写用预编译正则折叠，在整段文字上懒惰迭代命中（不切 substring，
/// 偏移量天然指原文，避免大小写长度变化导致偏移漂移）。
KeywordMatch? _textMatch(
  _CompiledRule compiled,
  String text,
  KeywordMatchField field,
) {
  final rule = compiled.rule;
  final keyword = rule.keyword;
  if (keyword.isEmpty) {
    // 空关键词：contains 可视为命中（上游 legacy 保留此语义），wholeWord 永不命中。
    return rule.mode == KeywordMatchMode.contains
        ? KeywordMatch(rule: rule, field: field, text: text, start: 0, end: 0)
        : null;
  }
  if (rule.ignoreCase) {
    final regex = compiled._folded;
    if (regex == null) return null;
    for (final match in regex.allMatches(text)) {
      final start = match.start;
      final end = match.end;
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
    }
    return null;
  }
  // 区分大小写：原生 indexOf 扫描，无正则开销。
  var from = 0;
  while (true) {
    final index = text.indexOf(keyword, from);
    if (index < 0) return null;
    final end = index + keyword.length;
    if (rule.mode != KeywordMatchMode.wholeWord ||
        (!_hasWordCharacterBefore(text, index) &&
            !_hasWordCharacterAfter(text, end))) {
      return KeywordMatch(
        rule: rule,
        field: field,
        text: text,
        start: index,
        end: end,
      );
    }
    // 首个命中落在更长单词里：从下一个字符继续找重叠出现。
    from = index + 1;
  }
}

KeywordMatch? _tagMatch(_CompiledRule compiled, String tag) {
  final rule = compiled.rule;
  bool equal(String value) => rule.ignoreCase
      ? value.toLowerCase() == compiled._foldedTag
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
