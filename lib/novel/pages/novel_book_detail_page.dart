// ignore_for_file: deprecated_member_use — Flutter 3.50 弃用整个 material.dart，
// 与其他模块页面同款说明。
/// 书籍详情：本地收藏 + 阅读记录的真实快照，收藏切换、分组、清记录、进阅读。
///
/// 目录/简介来自书源引擎；注入 `NovelOnlineEngine` 时抓 `ruleBookInfo` 与
/// 目录，未注入时保留本地快照并给能力边界。参数：`bookId`（必填）及
/// `title/author/coverUrl/intro/sourceKey/bookUrl` 路由提示。
library;

import 'package:flutter/material.dart';
import 'package:mimao/core/glass.dart';
import 'package:mimao/core/theme.dart';
import 'package:mimao/novel/engine/explore_kinds.dart';
import 'package:mimao/novel/engine/online_engine.dart';
import 'package:mimao/novel/engine/related_books.dart';
import 'package:mimao/novel/library_api.dart';
import 'package:mimao/novel/local/local_book_service.dart';
import 'package:mimao/novel/local/local_models.dart';
import 'package:mimao/novel/local/local_source.dart';
import 'package:mimao/novel/models/novel_models.dart';
import 'package:mimao/novel/pages/novel_routes.dart';
import 'package:mimao/novel/pages/novel_widgets.dart';
import 'package:mimao/novel/source/novel_source_model.dart';
import 'package:mimao/novel/source/novel_source_store.dart';

class NovelBookDetailPage extends StatefulWidget {
  const NovelBookDetailPage({
    super.key,
    required this.bookId,
    this.titleHint,
    this.authorHint,
    this.coverUrlHint,
    this.introHint,
    this.sourceKey,
    this.bookUrl,
    this.onlineEngine,
    this.sourceStore,
    this.collect,
    this.history,
    this.localBooks,
    this.openRoute,
    this.relatedBooksLoader,
  });

  final String bookId;
  final String? titleHint;
  final String? authorHint;
  final String? coverUrlHint;
  final String? introHint;
  final String? sourceKey;
  final String? bookUrl;
  final NovelOnlineEngine? onlineEngine;
  final NovelSourceStorage? sourceStore;
  final NovelCollectApi? collect;
  final NovelHistoryApi? history;

  /// 本地书门面：文件被移动/删除时给「重新定位文件」入口。
  final NovelLocalBookStorage? localBooks;
  final NovelRouteOpener? openRoute;

  /// 相关书加载器（可选）：给书源代数模块 def 返回一组书；null 且书源配了
  /// relatedBooks 时，页面用 [onlineEngine.exploreSource] 按发现规则加载。
  /// 测试用它注入假数据，不联网。
  final Future<List<NovelRelatedBookGroup>> Function(
    NovelBookSource source,
    List<NovelRelatedBookDef> defs,
  )?
  relatedBooksLoader;

  @override
  State<NovelBookDetailPage> createState() => _NovelBookDetailPageState();
}

class _NovelBookDetailPageState extends State<NovelBookDetailPage> {
  late Future<_DetailData> _future;

  @override
  void initState() {
    super.initState();
    _future = _load();
  }

  Future<_DetailData> _load() async {
    NovelCollectItem? collect;
    final collectApi = widget.collect;
    if (collectApi != null) {
      final items = await collectApi.list();
      for (final item in items) {
        if (item.ref.id == widget.bookId) {
          collect = item;
          break;
        }
      }
    }
    final history = await widget.history?.latest(widget.bookId);
    final base =
        collect?.book ??
        history?.book ??
        NovelSummary(
          id: widget.bookId,
          title: widget.titleHint ?? '未知书籍',
          author: widget.authorHint ?? '',
          coverUrl: widget.coverUrlHint ?? collect?.coverUrl ?? '',
          sourceKey: widget.sourceKey ?? '',
          bookUrl: widget.bookUrl ?? '',
        );
    // 旧收藏/历史快照可能缺封面或源信息；用路由参数补齐空字段，
    // 但不要覆盖快照里的有效值。
    var book = NovelSummary(
      id: base.id,
      title: base.title.isEmpty ? (widget.titleHint ?? '') : base.title,
      coverUrl: base.coverUrl.isEmpty
          ? (widget.coverUrlHint ?? '')
          : base.coverUrl,
      author: base.author.isEmpty ? (widget.authorHint ?? '') : base.author,
      sourceName: base.sourceName,
      sourceKey: base.sourceKey.isEmpty
          ? (widget.sourceKey ?? '')
          : base.sourceKey,
      bookUrl: base.bookUrl.isEmpty ? (widget.bookUrl ?? '') : base.bookUrl,
      intro: base.intro.isEmpty ? (widget.introHint ?? '') : base.intro,
      kind: base.kind,
      latestChapter: base.latestChapter,
      wordCount: base.wordCount,
      type: base.type,
    );
    NovelDetail? online;
    NovelBookSource? source;
    String? onlineError;
    String? missingPath;
    final isLocal = isNovelLocalBookId(book.id);
    final engine = widget.onlineEngine;
    final store = widget.sourceStore;
    final sourceKey = widget.sourceKey ?? book.sourceKey;
    if (engine != null && store != null && sourceKey.isNotEmpty) {
      try {
        final sources = await store.loadAll();
        for (final candidate in sources) {
          if (candidate.key == sourceKey) {
            source = candidate;
            break;
          }
        }
        if (source == null) {
          onlineError = '找不到书源（可能已被删除）';
        } else {
          final ref = NovelRef(
            id: book.id,
            sourceName: book.sourceName,
            sourceKey: sourceKey,
            bookUrl: widget.bookUrl ?? book.bookUrl,
          );
          online = await engine.bookDetail(
            source,
            ref,
            titleHint: book.title,
            authorHint: book.author,
          );
          // 有些源的 ruleBookInfo 只给目录链接；详情页缺的字段用搜索结果补，
          // 避免封面/简介被空值覆盖。
          online = NovelDetail(
            ref: online.ref,
            title: online.title.isEmpty ? book.title : online.title,
            coverUrl: online.coverUrl.isEmpty ? book.coverUrl : online.coverUrl,
            author: online.author.isEmpty ? book.author : online.author,
            intro: online.intro.isEmpty ? book.intro : online.intro,
            kind: online.kind.isEmpty ? book.kind : online.kind,
            latestChapter: online.latestChapter.isEmpty
                ? book.latestChapter
                : online.latestChapter,
            wordCount: online.wordCount.isEmpty
                ? book.wordCount
                : online.wordCount,
            chapters: online.chapters,
          );
          book = online.summary;
        }
      } on NovelLocalFileMissing catch (error) {
        // 本地书文件被移动/删除：这不是「抓取失败」，页面要给「重新定位文件」，
        // 所以单独记路径，渲染时走可操作错误态而不是通用重试。
        missingPath = error.path;
        onlineError = '$error';
      } on Object catch (error) {
        onlineError = '$error';
      }
    }
    // 本地书的目录来自库里的缓存，文件不在时目录仍能列出——所以额外探一次
    // 文件是否还在，否则用户点「继续阅读」才会撞上错误，比一开始就说清楚晚。
    if (isLocal && online != null && missingPath == null) {
      try {
        final local = widget.localBooks;
        final record = await local?.byId(book.id);
        if (record != null) await NovelLocalFile(record.path).length();
      } on NovelLocalFileMissing catch (error) {
        missingPath = error.path;
      } on Object {
        // 探测本身出别的错不改变页面（真读正文时还会再报一次）。
      }
    }
    // 相关书是可选增强：书源没配 relatedBooks 时完全不加载、不渲染空壳；
    // 单个模块失败只跳过该模块，绝不影响详情/目录主流程。
    final relatedBooks = await _loadRelatedBooks(source, book);
    final groups = await widget.collect?.groups() ?? const <String>[];
    return _DetailData(
      book: book,
      collect: collect,
      history: history,
      groups: groups,
      online: online,
      onlineError: onlineError,
      source: source,
      isLocal: isLocal,
      missingPath: missingPath,
      relatedBooks: relatedBooks,
    );
  }

  Future<List<NovelRelatedBookGroup>> _loadRelatedBooks(
    NovelBookSource? source,
    NovelSummary book,
  ) async {
    if (source == null) return const <NovelRelatedBookGroup>[];
    final rules = source.ruleSet;
    final defs = parseRelatedBookModules(rules.infoRelatedBooks);
    if (defs.isEmpty) return const <NovelRelatedBookGroup>[];
    try {
      final groups = <NovelRelatedBookGroup>[];
      final loader = widget.relatedBooksLoader;
      if (loader != null) {
        groups.addAll(await loader(source, defs));
      } else {
        final engine = widget.onlineEngine;
        if (engine == null) return const <NovelRelatedBookGroup>[];
        for (final def in defs) {
          try {
            final url = expandRelatedBookUrl(def.url, book.title);
            final books = await engine.exploreSource(
              source,
              NovelExploreKind(name: def.title, url: url),
            );
            final filtered = filterCurrentBook(books, book);
            if (filtered.isNotEmpty) {
              groups.add(
                NovelRelatedBookGroup(
                  title: def.title.isEmpty ? '相关推荐' : def.title,
                  books: filtered,
                ),
              );
            }
          } on Object {
            // 单模块失败跳过。
          }
        }
      }
      return groups;
    } on Object {
      return const <NovelRelatedBookGroup>[];
    }
  }

  void _reload() {
    setState(() {
      _future = _load();
    });
  }

  void _toast(String message) {
    if (!mounted) return;
    ScaffoldMessenger.of(
      context,
    ).showSnackBar(mimaoGlassSnackBar(content: Text(message)));
  }

  Future<void> _toggleCollect(_DetailData data) async {
    final api = widget.collect;
    if (api == null) {
      _toast('书架服务未启用，暂时不能收藏。重启应用后再试。');
      return;
    }
    try {
      if (data.collect == null) {
        await api.collect(data.book);
        _toast('已加入书架');
      } else {
        await api.remove(data.book.id);
        _toast('已从书架移除（阅读记录保留）');
      }
      _reload();
    } on Object catch (error) {
      _toast('操作失败：$error');
    }
  }

  Future<void> _openRead(_DetailData data) async {
    final chapters = data.online?.chapters ?? const <NovelChapter>[];
    // 历史 chapterIndex 是 1 起的章号（0=无进度），目录 index 是 0 起的数组下标。
    final chapterNumber = data.history?.chapterIndex ?? 0;
    final index = chapterNumber <= 0 ? 0 : chapterNumber - 1;
    final chapter = chapters.isEmpty
        ? null
        : chapters[index.clamp(0, chapters.length - 1)];
    await _openChapter(data, chapter);
  }

  Future<void> _openChapter(_DetailData data, NovelChapter? chapter) async {
    await openNovelRoute(
      context,
      widget.openRoute,
      NovelRoute.read,
      args: <String, Object?>{
        'bookId': data.book.id,
        'title': data.book.title,
        'author': data.book.author,
        'sourceKey': data.book.sourceKey,
        'bookUrl': data.book.bookUrl,
        'coverUrl': data.book.coverUrl,
        if (data.online != null) 'chapters': data.online!.chapters,
        if (chapter != null) ...<String, Object?>{
          'chapterId': chapter.id,
          'chapterIndex': chapter.index,
          'chapterUrl': chapter.url,
          'chapterTitle': chapter.title,
        },
      },
    );
    if (mounted) _reload();
  }

  /// 点相关书：用书条目里的地址打开新的详情页（同模块路由，不跨模块）。
  Future<void> _openRelatedBook(_DetailData data, NovelSummary book) async {
    if (book.bookUrl.isEmpty) return;
    await openNovelRoute(
      context,
      widget.openRoute,
      NovelRoute.bookInfo,
      args: <String, Object?>{
        'bookId': book.id,
        'title': book.title,
        'author': book.author,
        'coverUrl': book.coverUrl,
        'sourceKey': book.sourceKey,
        'bookUrl': book.bookUrl,
      },
    );
  }

  Future<void> _setGroup(_DetailData data) async {
    final api = widget.collect;
    if (api == null || data.collect == null) return;
    final choice = await showMimaoDialog<String>(
      context: context,
      builder: (_) => _DetailGroupDialog(
        groups: data.groups,
        current: data.collect!.groupName,
      ),
    );
    if (choice == null) return;
    try {
      await api.setGroup(data.book.id, choice.isEmpty ? null : choice);
      _reload();
      _toast(choice.isEmpty ? '已移出分组' : '已加入「$choice」');
    } on Object catch (error) {
      _toast('设置分组失败：$error');
    }
  }

  Future<void> _clearHistory(_DetailData data) async {
    final api = widget.history;
    if (api == null) return;
    final confirmed = await showMimaoDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('清空这本书的阅读记录？'),
        content: const Text('阅读进度会丢失；收藏不受影响。'),
        actions: <Widget>[
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(context).pop(true),
            child: const Text('清空'),
          ),
        ],
      ),
    );
    if (confirmed != true) return;
    try {
      await api.remove(data.book.id);
      _reload();
      _toast('阅读记录已清空');
    } on Object catch (error) {
      _toast('清空失败：$error');
    }
  }

  /// 本地文件被移动/删除后的「重新定位」：跳到导入页的重新定位模式。
  ///
  /// 导入页会在原地选文件并把这本书指到新路径，进度/书签/划线都保留；
  /// 返回后重读一次，目录恢复正常。
  Future<void> _relocate(_DetailData data) async {
    await openNovelRoute(
      context,
      widget.openRoute,
      NovelRoute.importBook,
      args: <String, Object?>{'relocateBookId': data.book.id},
    );
    if (mounted) _reload();
  }

  Future<void> _removeLocal(_DetailData data) async {
    final confirmed = await showMimaoDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text('从本地移除《${data.book.title}》？'),
        content: const Text('收藏与阅读记录都会删除，此操作不可撤销。'),
        actions: <Widget>[
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(context).pop(true),
            child: const Text('移除'),
          ),
        ],
      ),
    );
    if (confirmed != true) return;
    try {
      await widget.collect?.remove(data.book.id);
      await widget.history?.remove(data.book.id);
      if (mounted) Navigator.of(context).maybePop();
    } on Object catch (error) {
      _toast('移除失败：$error');
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('书籍详情'),
        actions: <Widget>[
          IconButton(
            tooltip: '刷新',
            icon: const Icon(Icons.refresh),
            onPressed: _reload,
          ),
        ],
      ),
      body: FutureBuilder<_DetailData>(
        future: _future,
        builder: (context, snapshot) {
          if (snapshot.connectionState != ConnectionState.done) {
            return const NovelLoadingState(label: '正在读取本地记录…');
          }
          if (snapshot.hasError) {
            return NovelErrorState(
              message: '${snapshot.error}',
              onRetry: _reload,
            );
          }
          final data = snapshot.data;
          if (data == null ||
              (data.collect == null &&
                  data.history == null &&
                  data.online == null &&
                  data.onlineError == null)) {
            return const NovelEmptyState(
              icon: Icons.menu_book_outlined,
              title: '本地没有这本书',
              message: '收藏或阅读过之后，详情才会出现在这里。返回书架重新选一本。',
            );
          }
          return NovelPageContent(
            maxWidth: 980,
            padding: const EdgeInsets.fromLTRB(24, 16, 24, 32),
            child: ListView(
              children: <Widget>[
                _DetailHero(
                  data: data,
                  onRead: () => _openRead(data),
                  onToggleCollect: () => _toggleCollect(data),
                  onGroup: data.collect == null ? null : () => _setGroup(data),
                  onClearHistory: data.history == null
                      ? null
                      : () => _clearHistory(data),
                  onRemove: () => _removeLocal(data),
                ),
                if (data.online?.intro.isNotEmpty ?? false) ...<Widget>[
                  const SizedBox(height: 16),
                  _IntroCard(intro: data.online!.intro),
                ],
                const SizedBox(height: 20),
                _ProgressCard(item: data.history),
                const SizedBox(height: 16),
                // 文件缺失优先于目录：本地书的目录来自缓存，文件不在时目录
                // 照样列得出来，先显示目录会让人点进去才撞错误。
                if (data.missingPath != null)
                  _MissingFileCard(
                    path: data.missingPath!,
                    onRelocate: () => _relocate(data),
                  )
                else if (data.online != null)
                  _TocCard(
                    detail: data.online!,
                    onOpenChapter: (chapter) => _openChapter(data, chapter),
                  )
                else if (data.onlineError != null)
                  NovelErrorState(
                    message: '目录抓取失败：${data.onlineError}',
                    onRetry: _reload,
                  )
                else
                  const _TocBoundaryCard(),
                for (final group in data.relatedBooks) ...<Widget>[
                  const SizedBox(height: 20),
                  _RelatedBooksCard(
                    title: group.title,
                    books: group.books,
                    onTap: (book) => _openRelatedBook(data, book),
                  ),
                ],
              ],
            ),
          );
        },
      ),
    );
  }
}

/// 相关书区：复用 [NovelCard] / [NovelSectionHeader] / [NovelCoverStrip]
/// 共用件，不另造样式。窄窗由横向 [NovelCoverStrip] 承载，不会溢出。
class _RelatedBooksCard extends StatelessWidget {
  const _RelatedBooksCard({
    required this.title,
    required this.books,
    required this.onTap,
  });

  final String title;
  final List<NovelSummary> books;
  final void Function(NovelSummary book) onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return NovelCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          NovelSectionHeader(icon: Icons.auto_stories_outlined, title: title),
          const SizedBox(height: 10),
          NovelCoverStrip(
            itemCount: books.length,
            itemBuilder: (context, index) {
              final book = books[index];
              return InkWell(
                onTap: () => onTap(book),
                child: SizedBox(
                  width: 116,
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: <Widget>[
                      AspectRatio(
                        aspectRatio: 2 / 3,
                        child: NovelBookCover(
                          url: book.coverUrl,
                          title: book.title,
                        ),
                      ),
                      const SizedBox(height: 6),
                      Text(
                        book.title,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodyMedium?.copyWith(
                          color: theme.colorScheme.primary,
                        ),
                      ),
                    ],
                  ),
                ),
              );
            },
          ),
        ],
      ),
    );
  }
}

class _IntroCard extends StatelessWidget {
  const _IntroCard({required this.intro});

  final String intro;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return NovelCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          const NovelSectionHeader(
            icon: Icons.description_outlined,
            title: '简介',
          ),
          const SizedBox(height: 10),
          Text(intro, style: theme.textTheme.bodyMedium),
        ],
      ),
    );
  }
}

class _TocCard extends StatefulWidget {
  const _TocCard({required this.detail, required this.onOpenChapter});

  final NovelDetail detail;
  final ValueChanged<NovelChapter> onOpenChapter;

  @override
  State<_TocCard> createState() => _TocCardState();
}

class _TocCardState extends State<_TocCard> {
  static const int _page = 80;
  int _visible = _page;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final chapters = widget.detail.chapters;
    final shown = chapters.take(_visible).toList();
    return NovelCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          NovelSectionHeader(
            icon: Icons.list_alt,
            title: '目录 · ${chapters.length} 章',
          ),
          const SizedBox(height: 12),
          if (chapters.isEmpty)
            Text(
              '目录为空。可能是章节规则失效，换一个书源试试。',
              style: theme.textTheme.bodyMedium?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            )
          else
            for (final chapter in shown)
              InkWell(
                borderRadius: BorderRadius.circular(MimaoRadii.sm),
                onTap: chapter.isVolume
                    ? null
                    : () => widget.onOpenChapter(chapter),
                child: Padding(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 8,
                    vertical: 10,
                  ),
                  child: Row(
                    children: <Widget>[
                      SizedBox(
                        width: 46,
                        child: Text(
                          '${chapter.index + 1}',
                          style: theme.textTheme.bodySmall?.copyWith(
                            color: theme.colorScheme.onSurfaceVariant,
                          ),
                        ),
                      ),
                      Expanded(
                        child: Text(
                          chapter.title,
                          style: theme.textTheme.bodyMedium?.copyWith(
                            fontWeight: chapter.isVolume
                                ? FontWeight.w700
                                : FontWeight.w400,
                          ),
                        ),
                      ),
                      if (chapter.isVip)
                        Icon(
                          Icons.lock_outline,
                          size: 16,
                          color: theme.colorScheme.onSurfaceVariant,
                        ),
                    ],
                  ),
                ),
              ),
          if (chapters.length > _visible)
            Align(
              alignment: Alignment.centerLeft,
              child: TextButton(
                onPressed: () => setState(() => _visible += _page),
                child: Text('再显示 $_page 章（共 ${chapters.length}）'),
              ),
            ),
        ],
      ),
    );
  }
}

class _DetailData {
  const _DetailData({
    required this.book,
    required this.collect,
    required this.history,
    required this.groups,
    this.online,
    this.onlineError,
    this.source,
    this.isLocal = false,
    this.missingPath,
    this.relatedBooks = const <NovelRelatedBookGroup>[],
  });

  final NovelSummary book;
  final NovelCollectItem? collect;
  final NovelHistoryItem? history;
  final List<String> groups;
  final NovelDetail? online;
  final String? onlineError;
  final NovelBookSource? source;

  /// 本地导入的书（TXT / EPUB / Markdown）：只影响来源标记与错误文案，
  /// 目录、正文、进度走与在线书完全相同的链路。
  final bool isLocal;

  /// 本地文件已不可读时的原路径（非 null = 渲染「重新定位文件」）。
  final String? missingPath;

  /// 相关书分组（空 = 整块不渲染）。
  final List<NovelRelatedBookGroup> relatedBooks;

  bool get collected => collect != null;
}

class _DetailHero extends StatelessWidget {
  const _DetailHero({
    required this.data,
    required this.onRead,
    required this.onToggleCollect,
    required this.onGroup,
    required this.onClearHistory,
    required this.onRemove,
  });

  final _DetailData data;
  final VoidCallback onRead;
  final VoidCallback onToggleCollect;
  final VoidCallback? onGroup;
  final VoidCallback? onClearHistory;
  final VoidCallback onRemove;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final cs = theme.colorScheme;
    final book = data.book;
    final history = data.history;
    final percent = history == null
        ? null
        : novelBookPercent(
            chapterIndex: history.chapterIndex,
            chapterCount: history.chapterCount,
          );
    final cover = SizedBox(
      width: 168,
      child: AspectRatio(
        aspectRatio: 2 / 3,
        child: NovelBookCover(url: book.coverUrl, title: book.title),
      ),
    );
    final info = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: <Widget>[
        Text(book.title, style: theme.textTheme.headlineSmall),
        const SizedBox(height: 6),
        Text(
          book.author.isEmpty ? '作者未知' : book.author,
          style: theme.textTheme.bodyMedium?.copyWith(
            color: cs.onSurfaceVariant,
          ),
        ),
        const SizedBox(height: 10),
        Wrap(
          spacing: 8,
          runSpacing: 6,
          children: <Widget>[
            NovelTag(
              label: data.collected ? '已收藏' : '未收藏',
              highlighted: data.collected,
            ),
            if (data.collect?.groupName != null &&
                data.collect!.groupName!.isNotEmpty)
              NovelTag(label: data.collect!.groupName!),
            if (data.isLocal)
              NovelTag(label: novelLocalSourceLabel, highlighted: true)
            else if (book.sourceName.isNotEmpty)
              NovelTag(label: '书源'),
          ],
        ),
        const SizedBox(height: 18),
        if (history != null) ...<Widget>[
          Text(
            novelProgressText(
              chapterIndex: history.chapterIndex,
              chapterCount: history.chapterCount,
            ),
            style: theme.textTheme.bodyMedium,
          ),
          const SizedBox(height: 8),
          ClipRRect(
            borderRadius: BorderRadius.circular(MimaoRadii.pill),
            child: LinearProgressIndicator(
              value: (percent ?? 0) / 100,
              minHeight: 7,
              backgroundColor: cs.surfaceContainerHighest,
            ),
          ),
          const SizedBox(height: 6),
          Text(
            '上次阅读 · ${novelRelativeTime(history.openedAt)}',
            style: theme.textTheme.bodySmall?.copyWith(
              color: cs.onSurfaceVariant,
            ),
          ),
        ] else
          Text(
            '还没有阅读进度',
            style: theme.textTheme.bodySmall?.copyWith(
              color: cs.onSurfaceVariant,
            ),
          ),
        const SizedBox(height: 20),
        Wrap(
          spacing: 10,
          runSpacing: 10,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: <Widget>[
            FilledButton.icon(
              onPressed: onRead,
              icon: const Icon(Icons.auto_stories),
              label: const Text('继续阅读'),
            ),
            FilledButton.tonalIcon(
              onPressed: onToggleCollect,
              icon: Icon(
                data.collected
                    ? Icons.bookmark_remove_outlined
                    : Icons.bookmark_add_outlined,
              ),
              label: Text(data.collected ? '取消收藏' : '加入书架'),
            ),
            PopupMenuButton<String>(
              tooltip: '更多操作',
              icon: const Icon(Icons.more_horiz),
              onSelected: (value) {
                switch (value) {
                  case 'group':
                    onGroup?.call();
                  case 'history':
                    onClearHistory?.call();
                  case 'remove':
                    onRemove();
                }
              },
              itemBuilder: (context) => <PopupMenuEntry<String>>[
                if (onGroup != null)
                  const PopupMenuItem<String>(
                    value: 'group',
                    child: Text('设置分组'),
                  ),
                if (onClearHistory != null)
                  const PopupMenuItem<String>(
                    value: 'history',
                    child: Text('清空阅读记录'),
                  ),
                if (onGroup != null || onClearHistory != null)
                  const PopupMenuDivider(),
                PopupMenuItem<String>(
                  value: 'remove',
                  child: Text('从本地移除', style: TextStyle(color: cs.error)),
                ),
              ],
            ),
          ],
        ),
      ],
    );
    return LayoutBuilder(
      builder: (context, constraints) {
        if (constraints.maxWidth < 640) {
          return Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: <Widget>[
              Center(child: cover),
              const SizedBox(height: 18),
              info,
            ],
          );
        }
        return Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: <Widget>[
            cover,
            const SizedBox(width: 24),
            Expanded(child: info),
          ],
        );
      },
    );
  }
}

class _ProgressCard extends StatelessWidget {
  const _ProgressCard({required this.item});

  final NovelHistoryItem? item;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final cs = theme.colorScheme;
    final data = item;
    return NovelCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          const NovelSectionHeader(icon: Icons.history, title: '本地阅读记录'),
          const SizedBox(height: 12),
          if (data == null)
            Text(
              '这本书还没有阅读记录。开始阅读后，章节进度会出现在这里。',
              style: theme.textTheme.bodySmall?.copyWith(
                color: cs.onSurfaceVariant,
              ),
            )
          else
            Wrap(
              spacing: 28,
              runSpacing: 12,
              children: <Widget>[
                _DetailStat(
                  label: '章节',
                  value: data.chapterCount > 0
                      ? '${data.chapterIndex} / ${data.chapterCount}'
                      : '未知',
                ),
                _DetailStat(
                  label: '进度',
                  value: novelProgressText(
                    chapterIndex: data.chapterIndex,
                    chapterCount: data.chapterCount,
                  ),
                ),
                _DetailStat(
                  label: '上次阅读',
                  value: novelRelativeTime(data.openedAt),
                ),
              ],
            ),
        ],
      ),
    );
  }
}

class _DetailStat extends StatelessWidget {
  const _DetailStat({required this.label, required this.value});

  final String label;
  final String value;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      children: <Widget>[
        Text(
          label,
          style: theme.textTheme.labelSmall?.copyWith(
            color: theme.colorScheme.onSurfaceVariant,
          ),
        ),
        const SizedBox(height: 2),
        Text(value, style: theme.textTheme.bodyMedium),
      ],
    );
  }
}

/// 本地文件已不可读：说明发生了什么 + 给出「重新定位文件」。
///
/// 与通用 [NovelErrorState] 的区别在**可操作性**：重试同一个路径没有意义
/// （文件不在了），用户真正要做的只有两件事——找到文件、或把它放回原处。
class _MissingFileCard extends StatelessWidget {
  const _MissingFileCard({required this.path, required this.onRelocate});

  final String path;
  final VoidCallback onRelocate;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final cs = theme.colorScheme;
    return NovelCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          const NovelSectionHeader(
            icon: Icons.folder_off_outlined,
            title: '找不到本地文件',
          ),
          const SizedBox(height: 10),
          Text(
            '这本书的文件被移动、重命名或删除了。把文件放回原处，'
            '或者重新选择它的新位置——阅读进度、书签与划线都会保留。',
            style: theme.textTheme.bodyMedium,
          ),
          const SizedBox(height: 8),
          SelectableText(
            path,
            style: theme.textTheme.bodySmall?.copyWith(
              color: cs.onSurfaceVariant,
            ),
          ),
          const SizedBox(height: 14),
          Align(
            alignment: Alignment.centerLeft,
            child: FilledButton.tonalIcon(
              key: const Key('novel-detail-relocate'),
              onPressed: onRelocate,
              icon: const Icon(Icons.drive_file_move_outline),
              label: const Text('重新定位文件'),
            ),
          ),
        ],
      ),
    );
  }
}

class _TocBoundaryCard extends StatelessWidget {
  const _TocBoundaryCard();

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final cs = theme.colorScheme;
    return NovelCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: <Widget>[
          const NovelSectionHeader(icon: Icons.list_alt, title: '目录与正文'),
          const SizedBox(height: 10),
          Text(
            '这本书没有关联书源，无法抓取目录与正文（导入书单里的书常见这种'
            '情况）。回到书架从书源重新添加，或在搜索页按书名重新搜索。',
            style: theme.textTheme.bodySmall?.copyWith(
              color: cs.onSurfaceVariant,
            ),
          ),
        ],
      ),
    );
  }
}

/// 详情页的分组选择（比书架批量版更轻：单选 + 新建 + 移出）。
class _DetailGroupDialog extends StatefulWidget {
  const _DetailGroupDialog({required this.groups, required this.current});

  final List<String> groups;
  final String? current;

  @override
  State<_DetailGroupDialog> createState() => _DetailGroupDialogState();
}

class _DetailGroupDialogState extends State<_DetailGroupDialog> {
  final TextEditingController _controller = TextEditingController();
  late String _selected = widget.current ?? '';

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return AlertDialog(
      title: const Text('设置分组'),
      content: SizedBox(
        width: 380,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: <Widget>[
            for (final group in widget.groups)
              RadioListTile<String>(
                contentPadding: EdgeInsets.zero,
                value: group,
                groupValue: _selected,
                title: Text(group),
                onChanged: (value) => setState(() {
                  _selected = value ?? '';
                  _controller.clear();
                }),
              ),
            RadioListTile<String>(
              contentPadding: EdgeInsets.zero,
              value: '',
              groupValue: _selected,
              title: const Text('移出分组'),
              onChanged: (value) => setState(() {
                _selected = value ?? '';
                _controller.clear();
              }),
            ),
            const SizedBox(height: 8),
            TextField(
              controller: _controller,
              decoration: const InputDecoration(labelText: '或新建分组'),
            ),
            const SizedBox(height: 6),
            Text(
              '新建分组会在确定后立即生效。',
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            ),
          ],
        ),
      ),
      actions: <Widget>[
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: const Text('取消'),
        ),
        FilledButton(
          onPressed: () {
            final typed = _controller.text.trim();
            Navigator.of(context).pop(typed.isNotEmpty ? typed : _selected);
          },
          child: const Text('确定'),
        ),
      ],
    );
  }
}
