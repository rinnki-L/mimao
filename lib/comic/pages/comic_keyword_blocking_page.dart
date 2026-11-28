// ignore_for_file: deprecated_member_use — 见 lib/comic/pages/comic_cover.dart 同款说明。
/// 漫画关键词屏蔽设置页：规则列表 + 添加 / 编辑 / 删除 + 试匹配。
///
/// 只依赖注入的 [ComicKeywordController]（它再依赖存储端口），不碰 drift /
/// 插件 / 全局偏好；测试注入内存 store 即可。样式全取 theme token。
library;

import 'package:flutter/material.dart';
import 'package:mimao/comic/keyword/keyword_controller.dart';
import 'package:mimao/comic/keyword/keyword_filter.dart';
import 'package:mimao/core/glass.dart';
import 'package:mimao/core/theme.dart';

/// 关键词屏蔽设置页。作为路由 push 或在模块设置面板里内嵌均可。
class ComicKeywordBlockingPage extends StatefulWidget {
  const ComicKeywordBlockingPage({super.key, required this.controller});

  final ComicKeywordController controller;

  @override
  State<ComicKeywordBlockingPage> createState() =>
      _ComicKeywordBlockingPageState();
}

class _ComicKeywordBlockingPageState extends State<ComicKeywordBlockingPage> {
  @override
  void initState() {
    super.initState();
    widget.controller.addListener(_refresh);
  }

  void _refresh() {
    if (mounted) setState(() {});
  }

  @override
  void dispose() {
    widget.controller.removeListener(_refresh);
    super.dispose();
  }

  Future<void> _edit(KeywordRule? initial) async {
    final result = await Navigator.of(context).push<KeywordRule>(
      MaterialPageRoute<KeywordRule>(
        settings: const RouteSettings(name: 'comic/keyword-rule-editor'),
        builder: (_) =>
            _KeywordRuleEditor(controller: widget.controller, initial: initial),
      ),
    );
    if (result != null) _refresh();
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final cs = theme.colorScheme;
    final rules = widget.controller.rules;
    return Scaffold(
      appBar: AppBar(
        title: const Text('关键词屏蔽'),
        actions: <Widget>[
          IconButton(
            key: const Key('comic-keyword-add'),
            tooltip: '添加规则',
            icon: const Icon(Icons.add),
            onPressed: () => _edit(null),
          ),
        ],
      ),
      body: SafeArea(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            // 作用域开关：个人列表默认不过滤，避免收藏/历史大面积回归。
            SwitchListTile(
              key: const Key('comic-keyword-filter-personal'),
              title: const Text('同时过滤收藏 / 历史 / 本地'),
              subtitle: const Text('关：只作用于搜索 / 发现 / 分类浏览'),
              value: widget.controller.filterPersonal,
              onChanged: (value) => widget.controller.setFilterPersonal(value),
            ),
            const Divider(height: 1),
            Expanded(
              child: rules.isEmpty
                  ? Center(
                      child: Padding(
                        padding: const EdgeInsets.all(24),
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: <Widget>[
                            Icon(
                              Icons.block_outlined,
                              size: 56,
                              color: cs.onSurfaceVariant,
                            ),
                            const SizedBox(height: 12),
                            Text(
                              '还没有关键词规则',
                              style: theme.textTheme.titleMedium,
                            ),
                            const SizedBox(height: 6),
                            Text(
                              '添加一条规则后，搜索 / 发现 / 分类里的匹配漫画会被隐藏；'
                              '点右上角 + 开始添加。',
                              textAlign: TextAlign.center,
                              style: theme.textTheme.bodyMedium?.apply(
                                color: cs.onSurfaceVariant,
                              ),
                            ),
                          ],
                        ),
                      ),
                    )
                  : ListView.separated(
                      itemCount: rules.length,
                      separatorBuilder: (_, _) => const Divider(height: 1),
                      itemBuilder: (context, index) {
                        final rule = rules[index];
                        return ListTile(
                          key: ValueKey('comic-keyword-rule-${rule.keyword}'),
                          leading: Icon(
                            Icons.visibility_off_outlined,
                            color: rule.enabled
                                ? cs.onSurfaceVariant
                                : cs.outline,
                          ),
                          title: Text(
                            rule.keyword.isEmpty ? '（空关键词）' : rule.keyword,
                            style: theme.textTheme.titleSmall?.apply(
                              color: rule.enabled
                                  ? cs.onSurface
                                  : cs.onSurfaceVariant,
                            ),
                          ),
                          subtitle: Text(keywordRuleSummary(rule)),
                          onTap: () => _edit(rule),
                          trailing: IconButton(
                            tooltip: '删除规则',
                            icon: const Icon(Icons.delete_outline),
                            onPressed: () => _confirmDelete(rule),
                          ),
                        );
                      },
                    ),
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _confirmDelete(KeywordRule rule) async {
    await confirmDeleteKeywordRule(context, widget.controller, rule);
  }
}

/// 删除规则的二次确认（列表页与编辑器共用）。确认后写库并刷新控制器。
Future<void> confirmDeleteKeywordRule(
  BuildContext context,
  ComicKeywordController controller,
  KeywordRule rule,
) async {
  final confirmed = await showMimaoDialog<bool>(
    context: context,
    builder: (dialogContext) => AlertDialog(
      title: const Text('删除规则'),
      content: Text('确定删除「${rule.keyword}」吗？此操作不可撤销。'),
      actions: <Widget>[
        TextButton(
          onPressed: () => Navigator.of(dialogContext).pop(false),
          child: const Text('取消'),
        ),
        FilledButton(
          key: const Key('comic-keyword-delete-confirm'),
          onPressed: () => Navigator.of(dialogContext).pop(true),
          child: const Text('删除'),
        ),
      ],
    ),
  );
  if (confirmed == true) {
    await controller.remove(rule.keyword);
  }
}

/// 模式 / 选项的中文摘要（列表副标题）。
String keywordRuleSummary(KeywordRule rule) {
  final mode = switch (rule.mode) {
    KeywordMatchMode.contains => '包含文字',
    KeywordMatchMode.wholeWord => '独立词',
    KeywordMatchMode.exactTag => '标签完全匹配',
  };
  final scope = rule.scope == KeywordRuleScope.allLists ? ' · 全部列表' : '';
  final state = rule.enabled ? '' : ' · 已停用';
  return '$mode · ${rule.ignoreCase ? '忽略大小写' : '区分大小写'}$scope$state';
}

const Map<KeywordMatchMode, String> _modeLabels = <KeywordMatchMode, String>{
  KeywordMatchMode.contains: '包含文字',
  KeywordMatchMode.wholeWord: '独立词',
  KeywordMatchMode.exactTag: '标签完全匹配',
};

/// 规则编辑器：关键词 / 模式 / 忽略大小写 / 启用 / 作用域 / 试匹配 / 删除。
/// 写成独立 StatefulWidget，controller 跟着自己的 State.dispose，避免
/// showDialog 退场期间 controller 已被 dispose 的坑（LESSON §七）。
class _KeywordRuleEditor extends StatefulWidget {
  const _KeywordRuleEditor({required this.controller, this.initial});

  final ComicKeywordController controller;
  final KeywordRule? initial;

  @override
  State<_KeywordRuleEditor> createState() => _KeywordRuleEditorState();
}

class _KeywordRuleEditorState extends State<_KeywordRuleEditor> {
  final _form = GlobalKey<FormState>();
  late final TextEditingController _word = TextEditingController(
    text: widget.initial?.keyword ?? '',
  );
  late final TextEditingController _sample = TextEditingController();
  late KeywordMatchMode _mode =
      widget.initial?.mode ?? KeywordMatchMode.contains;
  late bool _ignoreCase = widget.initial?.ignoreCase ?? true;
  late bool _enabled = widget.initial?.enabled ?? true;
  late KeywordRuleScope _scope =
      widget.initial?.scope ?? KeywordRuleScope.browseOnly;
  late bool _modeChosen;
  bool _saving = false;
  String? _error;

  KeywordRule get _candidate => KeywordRule(
    _word.text.trim(),
    mode: _mode,
    ignoreCase: _ignoreCase,
    enabled: _enabled,
    scope: _scope,
  );

  void _wordChanged(String value) {
    setState(() {
      _error = null;
      if (widget.initial == null && !_modeChosen) {
        // 短英文缩写推荐独立词（上游语义），用户手动选过之后不再覆盖。
        _mode = KeywordRule.suggested(value).mode;
      }
    });
  }

  Future<void> _save() async {
    if (_saving || !_form.currentState!.validate()) return;
    setState(() => _saving = true);
    final rule = _candidate;
    final ok = await widget.controller.upsert(rule, replacing: widget.initial);
    if (!mounted) return;
    if (!ok) {
      setState(() {
        _saving = false;
        _error = '这个关键词已经存在';
      });
      return;
    }
    Navigator.of(context).pop(rule);
  }

  /// 编辑既有规则时的删除入口：二次确认后删库并退出编辑器。
  Future<void> _delete() async {
    final initial = widget.initial;
    if (initial == null) return;
    await confirmDeleteKeywordRule(context, widget.controller, initial);
    if (!mounted) return;
    // 取消删除时规则仍在列表里，留在编辑器继续改。
    if (widget.controller.rules.any(
      (rule) => rule.keyword == initial.keyword,
    )) {
      return;
    }
    Navigator.of(context).pop(null);
  }

  @override
  void initState() {
    super.initState();
    _modeChosen = widget.initial != null;
  }

  @override
  void dispose() {
    _word.dispose();
    _sample.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final cs = theme.colorScheme;
    final sample = _sample.text;
    final word = _word.text.trim();
    final editing = widget.initial != null;
    final candidate = KeywordRule(
      word,
      mode: _mode,
      ignoreCase: _ignoreCase,
      enabled: true,
      scope: _scope,
    );
    final filter = ComicKeywordFilter(<KeywordRule>[candidate]);
    final hit = word.isEmpty || sample.isEmpty
        ? null
        : filter.match(
            KeywordFilterSubject(
              title: _mode == KeywordMatchMode.exactTag ? '' : sample,
              description: '',
              tags: _mode == KeywordMatchMode.exactTag
                  ? <String>[sample]
                  : const <String>[],
            ),
          );

    return Scaffold(
      appBar: AppBar(
        title: Text(editing ? '编辑关键词规则' : '添加关键词规则'),
        actions: <Widget>[
          if (editing)
            IconButton(
              key: const Key('comic-keyword-editor-delete'),
              tooltip: '删除规则',
              icon: const Icon(Icons.delete_outline),
              onPressed: _saving ? null : _delete,
            ),
        ],
      ),
      body: SafeArea(
        child: SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
          child: Form(
            key: _form,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: <Widget>[
                TextFormField(
                  key: const Key('comic-keyword-word'),
                  controller: _word,
                  decoration: InputDecoration(
                    labelText: '关键词',
                    errorText: _error,
                    border: const OutlineInputBorder(),
                  ),
                  onChanged: _wordChanged,
                  validator: (value) =>
                      value == null || value.trim().isEmpty ? '关键词不能为空' : null,
                ),
                const SizedBox(height: 16),
                DropdownButtonFormField<KeywordMatchMode>(
                  key: const Key('comic-keyword-mode'),
                  initialValue: _mode,
                  isExpanded: true,
                  decoration: const InputDecoration(
                    labelText: '匹配方式',
                    border: OutlineInputBorder(),
                  ),
                  items:
                      <KeywordMatchMode>[
                            KeywordMatchMode.contains,
                            KeywordMatchMode.wholeWord,
                            KeywordMatchMode.exactTag,
                          ]
                          .map(
                            (mode) => DropdownMenuItem<KeywordMatchMode>(
                              value: mode,
                              key: Key('comic-keyword-mode-${mode.name}'),
                              child: Text(_modeLabels[mode]!),
                            ),
                          )
                          .toList(),
                  onChanged: (mode) => setState(() {
                    _modeChosen = true;
                    _mode = mode!;
                  }),
                ),
                const SizedBox(height: 8),
                Text(
                  switch (_mode) {
                    KeywordMatchMode.contains => '标题、副标题、简介中包含这段文字；标签按完整标签匹配。',
                    KeywordMatchMode.wholeWord =>
                      '空格 / 标点 / 下划线分隔独立词；相邻的中文不拆开。',
                    KeywordMatchMode.exactTag => '只匹配完整标签，或第一个冒号后的标签名；不检查标题。',
                  },
                  style: theme.textTheme.bodySmall?.apply(
                    color: cs.onSurfaceVariant,
                  ),
                ),
                if (_mode == KeywordMatchMode.exactTag)
                  Padding(
                    key: const Key('comic-keyword-tag-limitation'),
                    padding: const EdgeInsets.only(top: 6),
                    child: Text(
                      '当前列表数据源不含标签字段：标签规则只在试匹配中生效，'
                      '搜索 / 收藏列表暂不按标签过滤。',
                      style: theme.textTheme.bodySmall?.apply(
                        color: cs.onSurfaceVariant,
                      ),
                    ),
                  ),
                SwitchListTile(
                  key: const Key('comic-keyword-ignore-case'),
                  contentPadding: EdgeInsets.zero,
                  title: const Text('忽略大小写'),
                  value: _ignoreCase,
                  onChanged: (value) => setState(() => _ignoreCase = value),
                ),
                SwitchListTile(
                  contentPadding: EdgeInsets.zero,
                  title: const Text('启用此规则'),
                  value: _enabled,
                  onChanged: (value) => setState(() => _enabled = value),
                ),
                SwitchListTile(
                  contentPadding: EdgeInsets.zero,
                  title: const Text('同时过滤收藏 / 历史 / 本地'),
                  value: _scope == KeywordRuleScope.allLists,
                  onChanged: (value) => setState(
                    () => _scope = value
                        ? KeywordRuleScope.allLists
                        : KeywordRuleScope.browseOnly,
                  ),
                ),
                const SizedBox(height: 8),
                Text('试匹配', style: theme.textTheme.titleSmall),
                const SizedBox(height: 8),
                TextField(
                  key: const Key('comic-keyword-sample'),
                  controller: _sample,
                  maxLines: 2,
                  decoration: InputDecoration(
                    labelText: _mode == KeywordMatchMode.exactTag
                        ? '示例标签（如 genre:BL）'
                        : '示例标题',
                    border: const OutlineInputBorder(),
                  ),
                  onChanged: (_) => setState(() {}),
                ),
                const SizedBox(height: 8),
                if (word.isEmpty || sample.isEmpty)
                  Text(
                    '输入关键词和示例文字，查看是否会被这条规则隐藏。',
                    style: theme.textTheme.bodyMedium?.apply(
                      color: cs.onSurfaceVariant,
                    ),
                  )
                else if (hit == null)
                  Text(
                    key: const Key('comic-keyword-preview-visible'),
                    '不会被这条规则隐藏',
                    style: theme.textTheme.bodyMedium?.apply(
                      color: cs.onSurfaceVariant,
                    ),
                  )
                else
                  Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: <Widget>[
                      Text(
                        key: const Key('comic-keyword-preview-hidden'),
                        '会被这条规则隐藏',
                        style: theme.textTheme.titleSmall?.apply(
                          color: cs.primary,
                        ),
                      ),
                      const SizedBox(height: 4),
                      KeywordMatchPreview(match: hit.match),
                    ],
                  ),
                const SizedBox(height: 20),
                FilledButton(
                  key: const Key('comic-keyword-save'),
                  onPressed: _saving ? null : _save,
                  child: Text(widget.initial == null ? '添加' : '保存'),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// 试匹配 / 隐藏原因共用的高亮片段：偏移量来自同一套匹配逻辑。
/// 长文本裁剪到命中前后各 48 字符，避免整段简介撑爆对话框。
class KeywordMatchPreview extends StatelessWidget {
  const KeywordMatchPreview({super.key, required this.match});

  final KeywordMatch match;

  @override
  Widget build(BuildContext context) {
    final text = match.text;
    var start = match.start - 48;
    var end = match.end + 48;
    if (start < 0) start = 0;
    if (end > text.length) end = text.length;
    // 不切断 UTF-16 代理对。
    if (start > 0 && _isLowSurrogate(text.codeUnitAt(start))) start--;
    if (end < text.length && _isHighSurrogate(text.codeUnitAt(end - 1))) end++;
    final cs = Theme.of(context).colorScheme;
    return Text.rich(
      TextSpan(
        children: <TextSpan>[
          if (start > 0) const TextSpan(text: '…'),
          TextSpan(text: text.substring(start, match.start)),
          TextSpan(
            text: text.substring(match.start, match.end),
            style: TextStyle(
              backgroundColor: cs.primaryContainer,
              color: cs.onPrimaryContainer,
              fontWeight: MimaoFonts.bold,
            ),
          ),
          TextSpan(text: text.substring(match.end, end)),
          if (end < text.length) const TextSpan(text: '…'),
        ],
      ),
      maxLines: 6,
      overflow: TextOverflow.ellipsis,
    );
  }

  bool _isLowSurrogate(int value) => value >= 0xdc00 && value <= 0xdfff;
  bool _isHighSurrogate(int value) => value >= 0xd800 && value <= 0xdbff;
}
