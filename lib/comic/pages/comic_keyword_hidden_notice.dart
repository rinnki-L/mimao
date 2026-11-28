// ignore_for_file: deprecated_member_use — 见 lib/comic/pages/comic_cover.dart 同款说明。
/// 关键词屏蔽的列表消费件：过滤搜索 / 发现 / 分类 / 收藏网格里的条目，
/// 并在列表顶部显示「隐藏了 N 部」+ 命中原因。
///
/// 过滤走同一个 [ComicKeywordController] 的 [ComicKeywordFilter]，页面不自己
/// 实现匹配；隐藏原因与试匹配共用 [KeywordMatchPreview]，偏移量一致。
library;

import 'package:flutter/material.dart';
import 'package:mimao/core/glass.dart';
import 'package:mimao/comic/data/comic_models.dart';
import 'package:mimao/comic/keyword/keyword_controller.dart';
import 'package:mimao/comic/keyword/keyword_filter.dart';
import 'package:mimao/comic/pages/comic_keyword_blocking_page.dart';

/// 一次过滤的结果：可见条目 + 被隐藏条目及其首个命中。
class ComicKeywordFilterResult {
  const ComicKeywordFilterResult({required this.visible, required this.hidden});

  final List<ComicSummary> visible;
  final List<(ComicSummary, KeywordMatch)> hidden;

  bool get isEmpty => visible.isEmpty;
}

/// 纯函数：把一组漫画按关键词规则分成可见 / 隐藏两拨。
ComicKeywordFilterResult filterComicsForDisplay(
  List<ComicSummary> items, {
  required ComicKeywordController controller,
  required bool personalList,
}) {
  final filter = controller.filterFor(personalList: personalList);
  if (filter.isEmpty) {
    return ComicKeywordFilterResult(
      visible: List<ComicSummary>.unmodifiable(items),
      hidden: const <(ComicSummary, KeywordMatch)>[],
    );
  }
  final visible = <ComicSummary>[];
  final hidden = <(ComicSummary, KeywordMatch)>[];
  for (final item in items) {
    final hit = filter.match(
      KeywordFilterSubject(title: item.title, subtitle: item.subtitle),
    );
    if (hit == null) {
      visible.add(item);
    } else {
      hidden.add((item, hit.match));
    }
  }
  return ComicKeywordFilterResult(visible: visible, hidden: hidden);
}

/// 「关键词屏蔽隐藏了 N 部」提示行。点击弹出命中原因列表。
class ComicKeywordHiddenNotice extends StatelessWidget {
  const ComicKeywordHiddenNotice({
    super.key,
    required this.hidden,
    required this.controller,
  });

  final List<(ComicSummary, KeywordMatch)> hidden;
  final ComicKeywordController controller;

  @override
  Widget build(BuildContext context) {
    if (hidden.isEmpty) return const SizedBox.shrink();
    final cs = Theme.of(context).colorScheme;
    return ListTile(
      key: const Key('comic-keyword-hidden-notice'),
      contentPadding: EdgeInsets.zero,
      leading: Icon(Icons.visibility_off_outlined, color: cs.onSurfaceVariant),
      title: Text(
        '关键词屏蔽隐藏了 ${hidden.length} 部漫画',
        style: Theme.of(context).textTheme.bodyMedium,
      ),
      subtitle: const Text('查看命中原因 · 可管理规则'),
      trailing: const ExcludeSemantics(child: Icon(Icons.chevron_right)),
      onTap: () => showMimaoDialog<void>(
        context: context,
        builder: (dialogContext) =>
            _KeywordReasonsDialog(hidden: hidden, controller: controller),
      ),
    );
  }
}

class _KeywordReasonsDialog extends StatelessWidget {
  const _KeywordReasonsDialog({required this.hidden, required this.controller});

  final List<(ComicSummary, KeywordMatch)> hidden;
  final ComicKeywordController controller;

  @override
  Widget build(BuildContext context) {
    final cs = Theme.of(context).colorScheme;
    final theme = Theme.of(context);
    return AlertDialog(
      title: const Text('关键词命中原因'),
      content: SizedBox(
        width: 520,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            Text(
              '只检查当前列表已加载的漫画；封面不会重新显示。',
              style: theme.textTheme.bodySmall?.apply(
                color: cs.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 8),
            ConstrainedBox(
              constraints: const BoxConstraints(maxHeight: 320),
              child: ListView.separated(
                shrinkWrap: true,
                itemCount: hidden.length,
                separatorBuilder: (_, _) => const Divider(height: 1),
                itemBuilder: (context, index) {
                  final (comic, match) = hidden[index];
                  return Padding(
                    padding: const EdgeInsets.symmetric(vertical: 6),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: <Widget>[
                        Text(
                          comic.title,
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.titleSmall,
                        ),
                        const SizedBox(height: 4),
                        Text(
                          '命中：${match.rule.keyword} · ${_fieldLabel(match.field)}',
                          style: theme.textTheme.bodySmall?.apply(
                            color: cs.onSurfaceVariant,
                          ),
                        ),
                        const SizedBox(height: 4),
                        KeywordMatchPreview(match: match),
                      ],
                    ),
                  );
                },
              ),
            ),
          ],
        ),
      ),
      actions: <Widget>[
        TextButton(
          onPressed: () {
            Navigator.of(context).pop();
            Navigator.of(context).push<void>(
              MaterialPageRoute<void>(
                settings: const RouteSettings(name: 'comic/keyword-blocking'),
                builder: (_) =>
                    ComicKeywordBlockingPage(controller: controller),
              ),
            );
          },
          child: const Text('管理规则'),
        ),
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: const Text('关闭'),
        ),
      ],
    );
  }
}

String _fieldLabel(KeywordMatchField field) => switch (field) {
  KeywordMatchField.title => '标题',
  KeywordMatchField.subtitle => '副标题',
  KeywordMatchField.description => '简介',
  KeywordMatchField.tag => '标签',
};
