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
import 'package:mimao/comic/pages/comic_cover.dart';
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

/// 「关键词屏蔽隐藏了 N 部」提示行。点击弹出命中原因列表（含封面与详情入口）。
class ComicKeywordHiddenNotice extends StatelessWidget {
  const ComicKeywordHiddenNotice({
    super.key,
    required this.hidden,
    required this.controller,
    this.onOpenDetail,
  });

  final List<(ComicSummary, KeywordMatch)> hidden;
  final ComicKeywordController controller;

  /// 打开被隐藏漫画的详情；null 时弹窗不显示详情入口。
  /// 页面回调内部自行导航（详情返回后由页面自己刷新）。
  final ValueChanged<ComicSummary>? onOpenDetail;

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
      subtitle: const Text('查看命中原因 · 可看封面详情 · 可管理规则'),
      trailing: const ExcludeSemantics(child: Icon(Icons.chevron_right)),
      onTap: () => showMimaoDialog<void>(
        context: context,
        builder: (dialogContext) => _KeywordReasonsDialog(
          hidden: hidden,
          controller: controller,
          onOpenDetail: onOpenDetail,
        ),
      ),
    );
  }
}

class _KeywordReasonsDialog extends StatelessWidget {
  const _KeywordReasonsDialog({
    required this.hidden,
    required this.controller,
    this.onOpenDetail,
  });

  final List<(ComicSummary, KeywordMatch)> hidden;
  final ComicKeywordController controller;
  final ValueChanged<ComicSummary>? onOpenDetail;

  void _openDetail(BuildContext context, ComicSummary comic) {
    // 先关弹窗再打开详情：详情路由压在页面（而非弹窗）之上，返回后列表仍在。
    Navigator.of(context).pop();
    onOpenDetail?.call(comic);
  }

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
              onOpenDetail == null
                  ? '封面取自当前列表已加载的数据，不会重新请求网络。'
                  : '封面取自当前列表已加载的数据；点「详情」可直接打开这部漫画。',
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
                    child: Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: <Widget>[
                        SizedBox(
                          width: 44,
                          height: 60,
                          child: ComicCover(
                            url: comic.coverUrl,
                            title: comic.title,
                            radius: 8,
                          ),
                        ),
                        const SizedBox(width: 12),
                        Expanded(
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
                        ),
                        if (onOpenDetail != null) ...<Widget>[
                          const SizedBox(width: 8),
                          TextButton(
                            key: Key('comic-keyword-open-detail-$index'),
                            onPressed: () => _openDetail(context, comic),
                            child: const Text('详情'),
                          ),
                        ],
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
