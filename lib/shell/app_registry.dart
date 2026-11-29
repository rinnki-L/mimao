import 'dart:async';

import 'package:flutter/foundation.dart'
    show ValueListenable, kDebugMode, visibleForTesting;
// ignore: deprecated_member_use — Flutter 3.50 弃用 material.dart，与页面同款说明。
import 'package:flutter/material.dart' show MaterialPageRoute;
import 'package:flutter/widgets.dart' show Center, Text;
import 'package:mimao/comic/collect_service.dart';
import 'package:mimao/comic/comic_db.dart';
import 'package:mimao/comic/cbz/cbz_export_service.dart';
import 'package:mimao/comic/cbz/cbz_file_gate.dart';
import 'package:mimao/comic/cbz/cbz_import_service.dart';
import 'package:mimao/comic/comic_entry.dart';
import 'package:mimao/comic/cover_refresh_service.dart';
import 'package:mimao/comic/library_api_impl.dart';
import 'package:mimao/comic/comic_models.dart';
import 'package:mimao/comic/download_store.dart';
import 'package:mimao/comic/pages/challenge_verify_page.dart';
import 'package:mimao/comic/data/engine_comic_data_source.dart';
import 'package:mimao/comic/engine/engine.dart';
import 'package:mimao/comic/history_service.dart';
import 'package:mimao/comic/image_favorite_service.dart';
import 'package:mimao/comic/local_comic_content.dart';
import 'package:mimao/comic/local_comic_service.dart';
import 'package:mimao/comic/local_download_service.dart';
import 'package:mimao/comic/read_later_service.dart';
import 'package:mimao/comic/reader/reader_cache.dart';
import 'package:mimao/comic/reader/reader_immersive_page.dart';
import 'package:mimao/comic/reader/reader_integration.dart';
import 'package:mimao/comic/reader/reader_models.dart' show ImageRequest;
import 'package:mimao/comic/search_history_service.dart';
import 'package:mimao/core/contract.dart';
import 'package:mimao/core/library.dart';
import 'package:mimao/shell/app.dart';
import 'package:mimao/shell/dev/dev_capability.dart';
import 'package:mimao/shell/network_settings.dart';
import 'package:mimao/shell/dev/dev_databases.dart';
import 'package:mimao/music/api/kugou_playback_api.dart';
import 'package:mimao/music/api/lyric.dart';
import 'package:mimao/music/api/music_account_api.dart';
import 'package:mimao/music/api/music_api.dart';
import 'package:mimao/music/api/music_playback_api.dart';
import 'package:mimao/music/api/playlist_read_api.dart';
import 'package:mimao/music/api/search_lyric.dart';
import 'package:mimao/music/api/user_library_api.dart';
import 'package:mimao/music/client/kugou_client.dart';
import 'package:mimao/music/client/kugou_identity.dart';
import 'package:mimao/music/collect_service.dart';
import 'package:mimao/music/history_service.dart';
import 'package:mimao/music/hotkey/music_hotkey_settings.dart';
import 'package:mimao/music/library_api.dart';
import 'package:mimao/music/lyric/lyric_parser.dart';
import 'package:mimao/music/music_db.dart';
import 'package:mimao/music/models/music_models.dart';
import 'package:mimao/music/music_entry.dart';
import 'package:mimao/music/music_settings.dart';
import 'package:mimao/music/pages/music_library_page.dart';
import 'package:mimao/music/player/media_kit_music_engine.dart';
import 'package:mimao/music/player/playback_engine.dart';
import 'package:mimao/music/player/player_progress.dart';
import 'package:mimao/music/player/player_ui.dart';
import 'package:mimao/music/player/player_ui_impl.dart';
import 'package:mimao/music/player/song_collection.dart';
import 'package:mimao/music/search_history_service.dart';
import 'package:mimao/novel/collect_service.dart';
import 'package:mimao/novel/debug/novel_source_debugger.dart';
import 'package:mimao/novel/dict/novel_dict_service.dart';
import 'package:mimao/novel/history_service.dart';
import 'package:mimao/novel/device_id.dart' show novelPrefDeviceId;
import 'package:mimao/novel/library_api.dart';
import 'package:mimao/novel/cache/file_novel_cache.dart';
import 'package:mimao/novel/engine/legado_engine.dart';
import 'package:mimao/novel/engine/online_engine.dart';
import 'package:mimao/novel/local/local_book_service.dart';
import 'package:mimao/novel/engine/local_engine.dart';
import 'package:mimao/novel/models/novel_models.dart';
import 'package:mimao/novel/pages/novel_routes.dart';
import 'package:mimao/novel/pages/novel_reader_page.dart';
import 'package:mimao/novel/novel_db.dart';
import 'package:mimao/novel/novel_entry.dart';
import 'package:mimao/novel/reader/novel_bookmark_service.dart';
import 'package:mimao/novel/reader/novel_content_override_service.dart';
import 'package:mimao/novel/reader/novel_highlight_rule_service.dart';
import 'package:mimao/novel/reader/novel_tts_cache.dart';
import 'package:mimao/novel/search_history_service.dart';
import 'package:mimao/novel/source/novel_rule_store.dart';
import 'package:mimao/novel/source/novel_source_importer.dart';
import 'package:mimao/novel/source/novel_source_model.dart';
import 'package:mimao/novel/source/novel_source_repository.dart';
import 'package:mimao/novel/source/novel_source_store.dart';
import 'package:mimao/novel/source/novel_subscription.dart';
import 'package:mimao/novel/stats_service.dart';
import 'package:mimao/novel/tags/novel_tag_rule_service.dart';
import 'package:mimao/novel/theme/novel_theme_package_service.dart';
import 'package:mimao/novel/webdav_backup.dart'
    show
        DioNovelWebDavClient,
        NovelAutoBackupRunner,
        NovelProgressSync,
        NovelWebDavBackupService,
        readNovelBackupPassword,
        readNovelWebDavConfig;
import 'package:mimao/shell/lifecycle.dart'
    show registerAppExitHook, registerAppResumeHook;
import 'dart:io';
import 'dart:typed_data';

import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

/// 全库**唯一**允许 import 三个模块目录（`comic/`、`music/`、
/// `novel/`）的文件——第四条铁律的载体（docs/architecture.md §2）。
///
/// 壳只认这张目录表，不认识任何模块内部类型；模块实现与依赖全部在这里装配，
/// 删模块 = 删目录 + 删这里一行 import + 一处注册（机械可验证）。
///
/// 番剧（anime）已按用户拍板下线，不再装配。
final Map<MediaType, AppModule> appModules = <MediaType, AppModule>{};

/// 壳查询某类型的模块实现；返回 null 表示"尚未接入"，由壳显示占位页。
AppModule? moduleFor(MediaType type) => appModules[type];

/// 最近一次 [initAppModules] 的可读失败原因；null 表示没有失败。
/// 多个模块同时失败时按模块逐行拼接。
String? appModulesError;

/// 由 registry 自己创建（而非测试注入）的 DB——只有它们需要 reset 时关闭。
ComicDb? _ownedComicDb;
MusicDb? _ownedMusicDb;
NovelDb? _ownedNovelDb;

/// registry 自己创建的词典查询服务（内含一个 dio 传输）；reset 时关闭。
NovelDictLookup? _ownedNovelDictLookup;

/// 测试可见：registry 自建、reset 时会关闭的 ComicDb（生产路径才有值）。
/// CI 没有 path_provider 插件，用这条缝验证 owned-DB 的关闭语义（closure-02
/// 验收 A：reset 后 registry 拥有的 ComicDb 已关闭）。
@visibleForTesting
ComicDb? get debugRegistryOwnedComicDb => _ownedComicDb;

/// 测试可见：registry 自建、reset 时会关闭的 MusicDb（生产路径才有值）。
@visibleForTesting
MusicDb? get debugRegistryOwnedMusicDb => _ownedMusicDb;

/// 装配模块目录表。生产路径全部参数为 null；测试可逐个注入内存库/临时仓库/
/// fixture 数据源/fake 播放器工厂/假 JS 宿主/整模块。
///
/// 初始化失败（如规则目录/DB 打不开）时不让异常冒到 main：对应模块不注册、
/// [appModulesError] 记录原因，其它模块不受影响。
Future<void> initAppModules({
  required LibraryRepository library,

  // ── 漫画（closure-02）──
  ComicDb? comicDb,

  /// 测试注入内存/临时源仓库；生产走 openDefault()（path_provider）。
  ComicSourceStore? comicSourceStore,

  /// 测试注入假抓取客户端；生产 ComicWebClient（dio + cookie_jar）。
  ComicHttpClient? comicHttpClient,

  /// 测试注入假 JS 宿主工厂（CI 无 flutter_qjs_plugin.dll）；生产 QuickJsHost。
  JsHost Function()? comicHostFactory,

  /// 测试注入内存图片缓存工厂；生产 defaultComicImageCache（磁盘 LRU）。
  Future<ReaderImageCache> Function()? comicImageCacheFactory,

  /// 测试注入整模块（依赖自含），跳过漫画生产装配直接注册。
  ComicModule? comicModule,

  // ── 音乐（M4 骨架 + 三线契约）──
  /// 测试注入整模块（依赖自含），跳过音乐生产装配直接注册。
  MusicModule? musicModule,

  /// 测试注入内存/临时身份仓库；生产走 openDefault()（path_provider）。
  KugouIdentityStore? musicIdentityStore,

  // ── M4-P 播放（契约缝）──
  /// 播放解析门面；P 线生产实现就绪后由 registry 构造注入。
  MusicPlaybackApi? musicPlaybackApi,

  /// 播放引擎工厂（生产 = media_kit 实现）；测试注入 fake。
  MusicPlaybackEngine Function()? musicPlaybackEngineFactory,

  /// 播放 UI 构造器（P 线实现后注入；null 时点歌只显示占位）。
  MusicPlayerUiFactory? musicPlayerUiFactory,

  /// 播放进度写入口；集成时由 `history.saveProgress` 包成 lambda。
  ProgressSink? musicProgressSink,

  /// 音乐本地设置；测试注入内存 fake，生产走惰性文件实现（首个读写才碰
  /// path_provider，注册期零插件调用）。
  MusicSettings? musicSettings,

  /// 音乐快捷键设置；测试注入内存 fake，生产走惰性文件实现（首个读写才碰
  /// path_provider，注册期零插件调用）。
  MusicHotKeySettings? musicHotKeySettings,

  // ── M4-L 登录（契约缝）──
  MusicAccountApi? musicAccount,

  // ── M4-C 收藏历史（契约缝）──
  /// 音乐模块内部权威库；测试注入内存/临时实例，生产走惰性连接。
  MusicDb? musicDb,
  MusicCollectApi? musicCollect,
  MusicHistoryApi? musicHistory,
  MusicSearchHistoryApi? musicSearchHistory,

  /// 「我的」页构造器（C 线实现后注入；null 时不出底部导航）。
  MusicLibraryBuilder? musicLibraryBuilder,

  // ── 小说（M5：数据层接线）──
  /// 测试注入整模块（依赖自含），跳过默认装配直接注册。
  NovelModule? novelModule,

  /// 小说内部权威库；生产走惰性连接（LazyDatabase，构造不碰 path_provider）。
  NovelDb? novelDb,

  /// 小说三服务注入缝；生产在下方装配段构造真实现，测试可注入 fake。
  NovelCollectApi? novelCollect,
  NovelHistoryApi? novelHistory,
  NovelSearchHistoryApi? novelSearchHistory,

  /// 阅读统计/模块偏好注入缝；生产由 NovelStatsService 同时实现两者。
  NovelStatsApi? novelStats,
  NovelPrefsApi? novelPrefs,

  /// 书源导入缝：测试注入整门面/假抓取器，生产走惰性默认目录 + dio。
  /// 注册期零 I/O——用户不点书源功能就不碰 path_provider。
  NovelSourceImporter? novelSourceImporter,
  NovelSourceFetcher? novelSourceFetcher,

  /// 在线书源引擎注入缝；生产构造 LegadoNovelEngine（懒加载正文缓存）。
  NovelOnlineEngine? novelOnlineEngine,

  /// 词典查询服务注入缝；生产构造 NovelDictService，测试注入 fake 不碰网络。
  NovelDictLookup? novelDictLookup,
}) async {
  // 每次装配都是一次干净开始；避免旧的已关闭 DB 残留在表里。
  await _resetOwnedDb();
  appModules.clear();
  appModulesError = null;
  _ownedComicDb = null;
  _ownedMusicDb = null;
  _ownedNovelDb = null;
  _ownedNovelDictLookup = null;

  final errors = <String>[];

  // ── 漫画装配（closure-02 §6）──
  try {
    if (comicModule != null) {
      // 测试整模块注入：依赖自含，直接注册。
      appModules[MediaType.comic] = comicModule;
    } else {
      final db = comicDb ?? ComicDb();
      if (comicDb == null) {
        _ownedComicDb = db;
        if (kDebugMode) devRegisterDatabase('comic', db);
      }
      // 启动探针：内部库打不开就走失败分支，不注册"点进去才崩"的模块。
      await db.collectRow(
        const ComicRef(id: '__init_probe__', sourceName: '__init_probe__'),
      );

      final store = comicSourceStore ?? await ComicSourceStore.openDefault();
      // 启动读一次源仓库：目录不可读/清单损坏在此暴露为可读失败原因。
      await store.loadAllDetailed();

      final client = comicHttpClient ?? await _createDefaultComicClient();
      // 生产宿主与适配器共用同一 client（共享 cookie 语义）；
      // CI/测试注入假宿主工厂，不依赖 flutter_qjs_plugin.dll。
      final pool = SourceExecutionPool(
        hostFactory:
            comicHostFactory ??
            () => QuickJsHost(bridge: ComicJsBridge(client: client)),
      );
      // dev 能力（debug-only）：在指定源的 QuickJS runtime 里直跑任意表达式
      // ——真源联调时 agent 直接调源函数，不用点 UI 复现。pool.execute 已收敛
      // 错误（不抛），结果序列化交给 /eval 的 jsonEncode 兜底。
      if (kDebugMode) {
        devRegisterCapability('comic.eval', (args) async {
          final result = await pool.execute(
            args['sourceName']?.toString() ?? '',
            args['code']?.toString() ?? '',
          );
          return <String, Object?>{
            'ok': result.isOk,
            if (result.isOk) 'result': result.value else 'error': result.error,
          };
        });
      }
      final searchHistory = ComicSearchHistoryService(db);
      final adapter = await EngineComicDataSource.create(
        store: store,
        engine: ComicSourceEngine(pool: pool),
        client: client,
        searchHistory: searchHistory,
      );

      // 源仓库目录与适配器共用同一 client（共享 UA/Cookie 语义）；
      // 浏览清单只读 index.json，导入仍走 adapter.importSource 的既有链路。
      final sourceCatalog = ComicSourceCatalog(client: client);
      // 稍后阅读 / 本地下载 / 本地内容读取：全部共享同一内部库与抓取客户端。
      final localService = ComicLocalService(db, library);
      final localContent = ComicLocalContent(localService);
      final downloads = ComicLocalDownloadService(
        local: localService,
        store: ComicDownloadStore(db),
        rootDirectory: defaultComicDownloadDirectory,
        loadBytes: (url) => _fetchComicImageBytes(client, url),
        loadChapterImages: adapter.loadImagesForChapter,
      );
      // CBZ 合集导入 / 导回：与下载共用根目录与内部库；闸门走 file_picker。
      const cbzGate = FilePickerCbzFileGate();
      final cbz = ComicCbzApiImpl(
        importService: ComicCbzImportService(
          local: localService,
          rootDirectory: defaultComicDownloadDirectory,
          gate: cbzGate,
        ),
        exportService: ComicCbzExportService(
          localContent: localContent,
          gate: cbzGate,
        ),
      );
      // 封面自动校验刷新：与下载共用同一抓取客户端（UA/Cookie 语义一致）。
      final coverRefresh = ComicCoverRefreshService(
        db: db,
        library: library,
        fetch: (url) => _fetchComicImageBytes(client, url),
      );
      appModules[MediaType.comic] = ComicModule(
        dataSource: adapter,
        sourceRepository: adapter,
        sourceCatalog: sourceCatalog,
        collect: ComicCollectService(db, library),
        history: ComicHistoryService(db, library),
        // 本地漫画（主页「本地漫画」区块/本地详情/阅读）：下载与导入共用。
        localService: localService,
        localContent: localContent,
        cbz: cbz,
        coverRefresh: coverRefresh,
        readLater: ComicReadLaterService(db),
        imageFavorites: ComicImageFavoriteService(db),
        downloads: downloads,
        searchHistory: searchHistory,
        // 统一书架入口保留在壳层顶栏，漫画主页不再重复放快捷入口。
        loadChapterImages: adapter.loadImagesForChapter,
        // 源支持 comic.onImageLoad 时，阅读器预取到哪张才解析哪张的请求头。
        loadChapterComments: (item, chapter, {required page, replyTo}) =>
            adapter.loadChapterComments(
              item: item,
              chapter: chapter,
              page: page,
              replyTo: replyTo,
            ),
        loadChapterImageResolver: (item, chapter, url) async {
          final headers = await adapter.loadImageHeadersForChapter(
            item,
            chapter,
            url,
          );
          return ImageRequest(url: url, headers: headers);
        },
        imageCacheFactory: comicImageCacheFactory ?? defaultComicImageCache,
        // 沉浸式阅读器（七模式 + 跨章瀑布 + 手势 + 设置）：生产走这里。
        immersiveReaderBuilder:
            ({
              required title,
              required source,
              required imageCache,
              required settingsStore,
              required recorder,
              required initialChapter,
              required initialPage,
              required chapterTitles,
              required commentSource,
              required imageFavorites,
              required sourceName,
              required comicId,
              required detailUrl,
            }) => ImmersiveReaderPage(
              title: title,
              source: source,
              imageCache: imageCache,
              settingsStore: settingsStore,
              recorder: recorder,
              initialChapter: initialChapter,
              initialPage: initialPage,
              chapterTitles: chapterTitles,
              commentSource: commentSource,
              imageFavorites: imageFavorites,
              sourceName: sourceName,
              comicId: comicId,
              detailUrl: detailUrl,
            ),
        readerSettingsStoreFactory: () => FileReaderSettingsStore(),
      );
    }
  } catch (error) {
    errors.add('漫画模块初始化失败：$error');
    appModules.remove(MediaType.comic);
    // 漫画装配失败时摘掉 /eval 能力，避免 dev 端点摸到半死 pool。
    devUnregisterCapability('comic.eval');
    final owned = _ownedComicDb;
    _ownedComicDb = null;
    if (owned != null) {
      try {
        await owned.close();
      } catch (_) {
        // 同上。
      }
    }
  }

  // ── 音乐装配（M4 骨架）──
  try {
    if (musicModule != null) {
      // 测试整模块注入：依赖自含，直接注册。
      appModules[MediaType.music] = musicModule;
    } else {
      // 身份仓库走工厂惰性解析（首次 API 调用才碰 path_provider）；设备
      // 注册与搜索都是联网动作，留给首次搜索时经 MusicApi.ensureDevice
      // 惰性执行——启动期不发网络请求、不碰插件。
      // 与番剧/漫画的「启动探针」刻意不同：音乐没有本地库可探，联网动作
      // 的失败延迟到首搜，由 MusicStore.error 呈现（lib/music/README.md）。
      final client = KugouClient();
      final api = KugouMusicApi(
        client: client,
        identityStoreFactory: () async =>
            musicIdentityStore ?? KugouIdentityStore.openDefault(),
      );
      // ── M4-L 登录 ──
      // 与 API 共用同一 client/身份仓库；测试注入的假实现优先。
      final account =
          musicAccount ?? KugouAccountApi(client: client, identityApi: api);

      // ── M4-C 收藏历史 ──
      // musicDb 注入优先；否则用惰性连接的 MusicDb（构造不碰 path_provider，
      // 首个真实查询才开库），保证既有 registry 测试（无音乐库注入、无插件
      // 环境）仍能「零 I/O 注册」。启动探针刻意不做：探针会立即开库，与无
      // 插件测试环境冲突；坏库/坏磁盘会在首次收藏或打开「我的」页时暴露。
      var collectApi = musicCollect;
      var historyApi = musicHistory;
      var searchHistoryApi = musicSearchHistory;
      var libraryBuilder = musicLibraryBuilder;
      if (collectApi == null ||
          historyApi == null ||
          searchHistoryApi == null ||
          libraryBuilder == null) {
        final db = musicDb ?? MusicDb();
        if (musicDb == null) {
          _ownedMusicDb = db;
          if (kDebugMode) devRegisterDatabase('music', db);
        }
        collectApi ??= MusicCollectService(db, library);
        historyApi ??= MusicHistoryService(db, library);
        searchHistoryApi ??= MusicSearchHistoryService(db);
        libraryBuilder ??= _defaultMusicLibraryBuilder(
          userLibrary: api.browseApis.userLibrary,
          playlistRead: api.browseApis.playlistRead,
          authEpoch: api.authEpoch,
        );
      }

      // 集成收口：未显式注入时，把播放进度写入口接到 C 线的权威库
      // （`saveProgress` 内部完成「写内部表 + 投影 core」）。
      final resolvedHistory = historyApi;
      final progressSink =
          musicProgressSink ??
          (MusicSong song, Duration position, Duration duration) =>
              resolvedHistory.saveProgress(song, position, duration);
      // 本地设置：注册期只构造惰性代理（首个读写才解析 path_provider），
      // 播放器上报开关与设置页共享同一实例。
      final settings =
          musicSettings ?? LazyMusicSettings(MusicFileSettings.openDefault);
      // 快捷键设置：与音乐设置同款惰性代理，注册期不碰 path_provider/native。
      final hotKeySettings =
          musicHotKeySettings ??
          LazyMusicHotKeySettings(MusicHotKeyFileSettings.openDefault);
      // 三个切片的依赖全部来自注入缝（契约提交）；各线在自己的标记块里
      // 补生产构造，本文件不需要再改签名。
      appModules[MediaType.music] = MusicModule(
        api: api,
        // ── M4-P 播放 ──
        // 默认实现（端点门面 + media_kit 引擎 + UI 工厂）；测试注入优先。
        // 引擎工厂只是 tear-off，首次 playSong 才构造，启动期不碰 libmpv。
        playbackApi: musicPlaybackApi ?? KugouPlaybackApi(client, api),
        engineFactory: musicPlaybackEngineFactory ?? MediaKitMusicEngine.new,
        progressSink: progressSink,
        // 播放器长尾接线的闭包适配：typedef 仍是三位置参数，长尾依赖从这里
        // 传入（上报开关 / 歌曲高潮 / 歌曲资料）。
        playerUiFactory:
            musicPlayerUiFactory ??
            (playbackApi, engineFactory, progressSink) => createMusicPlayerUi(
              playbackApi,
              engineFactory,
              progressSink,
              listenReport: api.listenReport,
              settings: settings,
              loadClimax: api.discovery.songClimax,
              // 歌词两步取用：按 hash 搜候选 → 下载首条 → 解析成时间轴。
              // 任何一步失败都返回 null，播放页静默显示「暂无歌词」。
              loadLyric: (song) async {
                try {
                  final candidates = await api.searchExt.searchLyric(
                    MusicSearchLyricQuery.hash(
                      hash: song.hash,
                      songId: int.tryParse(song.id) ?? 0,
                      durationMs: song.durationMs ?? 0,
                      allCandidates: false,
                    ),
                  );
                  if (candidates.isEmpty) return null;
                  final download = await api.lyric.downloadLyric(
                    MusicLyricDownloadQuery(
                      id: candidates.first.sourceId,
                      accesskey: candidates.first.accessKey,
                    ),
                  );
                  return parseLyric(download);
                } on Object {
                  return null;
                }
              },
              playbackExt: api.playbackExt,
              // 播放页/迷你条的「加到我喜欢/歌单」：云歌单读 + 加歌写。
              songCollection: KugouSongCollection(
                api.userLibrary,
                api.playlistWrite,
              ),
            ),
        // ── M4-L 登录 ──
        account: account,
        // ── M4-C 收藏历史 ──
        collect: collectApi,
        history: historyApi,
        searchHistory: searchHistoryApi,
        libraryBuilder: libraryBuilder,
        // ── 扩容浏览能力（发现/榜单/专辑/歌手/歌单/用户/歌词…）──
        browse: api.browseApis,
        // ── 本地设置（设置页的听歌上报开关）──
        settings: settings,
        // ── 快捷键设置（应用内 + 全局快捷键绑定表）──
        hotKeySettings: hotKeySettings,
        // 登录/登出信号：账号页与发现页（私人 FM）据此自动重拉。
        authEpoch: api.authEpoch,
      );
    }
  } catch (error) {
    errors.add('音乐模块初始化失败：$error');
    appModules.remove(MediaType.music);
    final owned = _ownedMusicDb;
    _ownedMusicDb = null;
    if (owned != null) {
      try {
        await owned.close();
      } catch (_) {
        // 与番剧/漫画失败分支同款收尾。
      }
    }
  }

  // ── 小说装配（M5：数据层接线）──
  // 数据层三服务（收藏/历史/搜索历史）是真实现：写内部库时自动投影 core
  // media_entries，因此书架/继续阅读/搜索历史能真实落库并聚合。抓取流水线
  // （engine/dataSource/js/analyzer/cache）目前仍是纯接口零实现，故不注入，
  // 搜索/阅读页保持占位——这是能力边界，不是假联通。
  try {
    if (novelModule != null) {
      // 测试整模块注入：依赖自含，直接注册。
      appModules[MediaType.novel] = novelModule;
    } else {
      final db = novelDb ?? NovelDb();
      if (novelDb == null) {
        _ownedNovelDb = db;
        if (kDebugMode) devRegisterDatabase('novel', db);
      }
      final collectApi = novelCollect ?? NovelCollectService(db, library);
      final historyApi = novelHistory ?? NovelHistoryService(db, library);
      final searchHistoryApi =
          novelSearchHistory ?? NovelSearchHistoryService(db);
      // 阅读统计与模块偏好：同一个 NovelStatsService（设备×书×章×日记录表 + 模块 kv）。
      final statsApi = novelStats ?? NovelStatsService(db);
      // 书签/划线：阅读器、书签页共用同一实例与同一个 drift 库。
      final bookmarkApi = NovelBookmarkService(db);
      // 高亮规则与单章正文覆盖：同库不同表，阅读器与编辑页共用。
      final highlightRuleApi = NovelHighlightRuleService(db);
      final contentOverrideApi = NovelContentOverrideService(db);
      // 词典 / 标签 / 主题包：同库不同表；查询服务带自己的 dio 传输（reset 时关）。
      final dictRuleApi = NovelDictRuleService(db);
      final dictLookupApi = novelDictLookup ?? NovelDictService();
      if (novelDictLookup == null) _ownedNovelDictLookup = dictLookupApi;
      final tagRuleApi = NovelTagRuleService(db);
      final themePackageApi = NovelThemePackageService(db);
      // 朗读音频缓存：同库不同表，文件落应用支持目录（惰性解析，装配期零 I/O）。
      final ttsCache = NovelTtsCache.app(db);
      NovelPrefsApi? prefsApi = novelPrefs;
      if (prefsApi == null) {
        final candidate = statsApi;
        if (candidate is NovelPrefsApi) {
          prefsApi = candidate as NovelPrefsApi;
        }
      }

      // 规则导入：测试注入整门面；生产用惰性仓库（首个真实读写才解析
      // path_provider，装配期零 I/O）+ dio 抓取器。三类规则各落各的目录。
      final sourceImporter =
          novelSourceImporter ??
          NovelSourceImporter(
            NovelSourceRepository(NovelSourceStore.openDefault),
            novelSourceFetcher ?? DioNovelSourceFetcher(),
            rssStore: NovelRssSourceStore.lazy(),
            replaceStore: NovelReplaceRuleStore.lazy(),
          );
      final onlineEngine =
          novelOnlineEngine ?? LegadoNovelEngine(cache: DefaultNovelCache());
      // 本地书（TXT / EPUB / Markdown）：第二条通路。目录与规则表都在同一个
      // 小说库里，文件只记原地路径——装配期零 I/O，用户不导入就不碰文件系统。
      final txtRuleApi = NovelTxtRuleService(db);
      final localBookApi = NovelLocalBookService(db, rules: txtRuleApi);
      // 引擎按 sourceKey 分流：虚拟本地源走本地服务，其余原样转给在线引擎，
      // 于是详情页/阅读器/进度/书签/TTS 都不需要分叉。
      final novelEngine = NovelLocalEngine(
        local: localBookApi,
        online: onlineEngine,
      );
      if (kDebugMode) {
        _registerNovelDevCapabilities(
          engine: onlineEngine,
          store: sourceImporter.store,
        );
        _registerNovelSourceDebugCapabilities(
          engine: onlineEngine,
          store: sourceImporter.store,
        );
      }
      final backupService = NovelWebDavBackupService(
        client: DioNovelWebDavClient(),
        db: db,
        library: library,
        sourceStorage: sourceImporter.store,
        prefs: prefsApi,
      );
      final progressSync = NovelProgressSync(
        client: DioNovelWebDavClient(),
        db: db,
        library: library,
        prefs: prefsApi,
        sourceStorage: sourceImporter.store,
      );
      if (kDebugMode && prefsApi != null) {
        _registerNovelBackupDevCapabilities(
          db: db,
          prefs: prefsApi,
          service: backupService,
          progressSync: progressSync,
        );
      }
      appModules[MediaType.novel] = NovelModule(
        onlineEngine: novelEngine,
        localBooks: localBookApi,
        txtRules: txtRuleApi,
        collect: collectApi,
        history: historyApi,
        searchHistory: searchHistoryApi,
        stats: statsApi,
        prefs: prefsApi,
        bookmarks: bookmarkApi,
        sourceImporter: sourceImporter,
        replaceStore: sourceImporter.replaceStore,
        highlightStore: highlightRuleApi,
        contentOverrides: contentOverrideApi,
        ttsCache: ttsCache,
        subscriptionStore: NovelSubscriptionFileStore.lazy(),
        dictRules: dictRuleApi,
        dictLookup: dictLookupApi,
        tagRules: tagRuleApi,
        themePackages: themePackageApi,
        backupService: backupService,
        progressSync: progressSync,
      );
      if (prefsApi != null) {
        _registerNovelAutoBackupHooks(
          NovelAutoBackupRunner(service: backupService, prefs: prefsApi),
        );
      }
    }
  } catch (error) {
    errors.add('小说模块初始化失败：$error');
    appModules.remove(MediaType.novel);
    final ownedLookup = _ownedNovelDictLookup;
    _ownedNovelDictLookup = null;
    if (ownedLookup != null) {
      try {
        ownedLookup.close();
      } catch (_) {
        // 与 DB 收尾同款：关不掉也不影响后续重试。
      }
    }
    final owned = _ownedNovelDb;
    _ownedNovelDb = null;
    if (owned != null) {
      try {
        await owned.close();
      } catch (_) {
        // 与漫画/音乐失败分支同款收尾。
      }
    }
  }

  appModulesError = errors.isEmpty ? null : errors.join('\n');
}

/// 把小说的自动备份挂到壳的退出/回前台钩子上。
///
/// 只在第一次注册（测试会反复 `initAppModules`，重复挂会让关窗跑 N 次备份）。
bool _novelAutoBackupRegistered = false;

void _registerNovelAutoBackupHooks(NovelAutoBackupRunner runner) {
  if (_novelAutoBackupRegistered) return;
  _novelAutoBackupRegistered = true;
  registerAppExitHook(() => runner.run(onExit: true));
  registerAppResumeHook(() => runner.run(onExit: false));
}

/// 小说备份的 dev 能力（debug-only）：两台设备同步的手测靠它改 deviceId。
///
/// - `novel.deviceId` 读当前设备 ID；带 `id` 参数则改写并返回新值。
/// - `novel.backup` 直接跑一次上传（用 kv 里的配置）。
/// - `novel.progressSync` 跑一次进度同步。
///
/// 只在 debug 构建注册（release 里 dev 能力整体不存在）。
void _registerNovelBackupDevCapabilities({
  required NovelDb db,
  required NovelPrefsApi prefs,
  required NovelWebDavBackupService service,
  required NovelProgressSync progressSync,
}) {
  devRegisterCapability('novel.deviceId', (args) async {
    final next = '${args['id'] ?? ''}'.trim();
    if (next.isNotEmpty) {
      await prefs.write(novelPrefDeviceId, next);
    }
    return <String, Object?>{'deviceId': await db.ensureDeviceId()};
  });
  devRegisterCapability('novel.backup', (args) async {
    final config = await readNovelWebDavConfig(prefs);
    if (config == null || !config.isValid) {
      return <String, Object?>{'ok': false, 'error': 'WebDAV 地址未配置'};
    }
    final password = await readNovelBackupPassword();
    final run = await service.backup(
      config,
      password: password,
      mergeRemote: args['merge'] != false,
    );
    return <String, Object?>{
      'ok': true,
      'collects': run.collects,
      'histories': run.histories,
      'progress': run.progress,
      'merged': run.mergedWithRemote,
    };
  });
  devRegisterCapability('novel.progressSync', (args) async {
    final result = await progressSync.syncNow();
    return <String, Object?>{
      'ok': result.ok,
      'updated': result.updated,
      'uploaded': result.uploaded,
      'skipped': result.skipped,
      'error': result.error,
    };
  });
}

/// 小说书源 dev 能力（debug-only）：真源联调与 UI 验收用。
///
/// 能力：`novel.sources` 列出可搜索源；`novel.search` 按源搜索；
/// `novel.detail` 抓详情目录；`novel.content` 抓正文；
/// `novel.open`/`novel.openReader` 直接推详情/阅读路由（截图验收）。
void _registerNovelDevCapabilities({
  required NovelOnlineEngine engine,
  required NovelSourceStorage store,
}) {
  devRegisterCapability('novel.sources', (args) async {
    final sources = await store.loadAll();
    return <Object?>[
      for (final source in sources)
        if (source.enabled &&
            source.type == 0 &&
            source.searchUrl.trim().isNotEmpty)
          <String, Object?>{
            'key': source.key,
            'name': source.name,
            'url': source.url,
          },
    ];
  });
  devRegisterCapability('novel.search', (args) async {
    final sources = await store.loadAll();
    final needle = args['source']?.toString() ?? '';
    NovelBookSource? source;
    for (final candidate in sources) {
      if (candidate.key == needle || candidate.name == needle) {
        source = candidate;
        break;
      }
    }
    if (source == null) {
      return <String, Object?>{'ok': false, 'error': 'source not found'};
    }
    try {
      final books = await engine.searchSource(
        source,
        args['keyword']?.toString() ?? '',
      );
      return <String, Object?>{
        'ok': true,
        'source': source.name,
        'books': <Object?>[for (final book in books) book.toJson()],
      };
    } on Object catch (error) {
      return <String, Object?>{'ok': false, 'error': '$error'};
    }
  });
  devRegisterCapability('novel.detail', (args) async {
    final sources = await store.loadAll();
    final needle = args['source']?.toString() ?? '';
    NovelBookSource? source;
    for (final candidate in sources) {
      if (candidate.key == needle || candidate.name == needle) {
        source = candidate;
        break;
      }
    }
    if (source == null) {
      return <String, Object?>{'ok': false, 'error': 'source not found'};
    }
    final ref = NovelRef(
      id: args['bookId']?.toString() ?? '',
      sourceKey: source.key,
      bookUrl: args['bookUrl']?.toString() ?? '',
    );
    try {
      final detail = await engine.bookDetail(
        source,
        ref,
        titleHint: args['title']?.toString(),
        authorHint: args['author']?.toString(),
      );
      return <String, Object?>{
        'ok': true,
        'title': detail.title,
        'author': detail.author,
        'chapters': detail.chapters.length,
        'first': detail.chapters.isEmpty
            ? null
            : detail.chapters.first.toJson(),
        'last': detail.chapters.isEmpty ? null : detail.chapters.last.toJson(),
      };
    } on Object catch (error) {
      return <String, Object?>{'ok': false, 'error': '$error'};
    }
  });
  devRegisterCapability('novel.content', (args) async {
    final sources = await store.loadAll();
    final needle = args['source']?.toString() ?? '';
    NovelBookSource? source;
    for (final candidate in sources) {
      if (candidate.key == needle || candidate.name == needle) {
        source = candidate;
        break;
      }
    }
    if (source == null) {
      return <String, Object?>{'ok': false, 'error': 'source not found'};
    }
    try {
      final content = await engine.contentFor(
        source,
        NovelRef(
          id: args['bookId']?.toString() ?? '',
          sourceKey: source.key,
          bookUrl: args['bookUrl']?.toString() ?? '',
        ),
        NovelChapter(
          id: args['chapterUrl']?.toString() ?? '',
          title: args['chapterTitle']?.toString() ?? '',
          index: args['chapterIndex'] is num
              ? (args['chapterIndex'] as num).toInt()
              : 0,
          url: args['chapterUrl']?.toString() ?? '',
        ),
      );
      return <String, Object?>{
        'ok': true,
        'title': content.title,
        'paragraphs': content.paragraphs.length,
        'first': content.paragraphs.isEmpty ? '' : content.paragraphs.first,
      };
    } on Object catch (error) {
      return <String, Object?>{'ok': false, 'error': '$error'};
    }
  });
  devRegisterCapability('novel.searchPage', (args) async {
    final nav = MimaoApp.navigatorKey.currentState;
    if (nav == null) {
      return <String, Object?>{'ok': false, 'error': 'no navigator'};
    }
    await pushNovelRoute<void>(
      nav.context,
      NovelRoute.search,
      args: <String, Object?>{'q': args['keyword']?.toString() ?? ''},
    );
    return <String, Object?>{'ok': true};
  });
  // 按路由名推任意小说页面（截图/联调走位用）：route 取 NovelRoute.name，
  // args 原样透传。找不到路由名时返回可用值列表，不静默。
  devRegisterCapability('novel.pushRoute', (args) async {
    final nav = MimaoApp.navigatorKey.currentState;
    if (nav == null) {
      return <String, Object?>{'ok': false, 'error': 'no navigator'};
    }
    final name = (args['route'] ?? '').toString();
    NovelRoute? route;
    for (final candidate in NovelRoute.values) {
      if (candidate.name == name || candidate.routeName == name) {
        route = candidate;
        break;
      }
    }
    if (route == null) {
      return <String, Object?>{
        'ok': false,
        'error': 'unknown route "$name"',
        'routes': <String>[for (final r in NovelRoute.values) r.name],
      };
    }
    final rawArgs = args['args'];
    final routeArgs = rawArgs is Map
        ? <String, Object?>{
            for (final entry in rawArgs.entries) '${entry.key}': entry.value,
          }
        : const <String, Object?>{};
    // 不 await：push 的 Future 在路由被 pop 时才完成，await 会把 /eval 挂到
    // 用户手动退出页面为止（dev 端点 120s 超时）。稍等一帧让页面推上去再返回。
    unawaited(pushNovelRoute<void>(nav.context, route, args: routeArgs));
    await Future<void>.delayed(const Duration(milliseconds: 250));
    return <String, Object?>{'ok': true, 'route': route.name};
  });
  devRegisterCapability('novel.open', (args) async {
    final nav = MimaoApp.navigatorKey.currentState;
    if (nav == null) {
      return <String, Object?>{'ok': false, 'error': 'no navigator'};
    }
    await pushNovelRoute<void>(
      nav.context,
      NovelRoute.bookInfo,
      args: <String, Object?>{
        'bookId': args['bookId']?.toString() ?? '',
        'title': args['title']?.toString() ?? '',
        'author': args['author']?.toString() ?? '',
        'coverUrl': args['coverUrl']?.toString() ?? '',
        'intro': args['intro']?.toString() ?? '',
        'sourceKey': args['sourceKey']?.toString() ?? '',
        'bookUrl': args['bookUrl']?.toString() ?? '',
      },
    );
    return <String, Object?>{'ok': true};
  });
  // 截图/真机验收：直接推阅读器，绕过详情页的网络抓目录。
  // chapters 由调用方给出（可只用已缓存的章节），无需先抓书源。
  devRegisterCapability('novel.openReader', (args) async {
    final nav = MimaoApp.navigatorKey.currentState;
    if (nav == null) {
      return <String, Object?>{'ok': false, 'error': 'no navigator'};
    }
    final raw = args['chapters'];
    final chapters = <NovelChapter>[];
    if (raw is List) {
      for (final item in raw) {
        if (item is! Map) continue;
        final id = item['id']?.toString() ?? item['url']?.toString() ?? '';
        if (id.isEmpty) continue;
        chapters.add(
          NovelChapter(
            id: id,
            title: item['title']?.toString() ?? '',
            index: item['index'] is num
                ? (item['index'] as num).toInt()
                : chapters.length,
            url: item['url']?.toString() ?? id,
            isVolume: item['isVolume'] == true,
          ),
        );
      }
    }
    if (chapters.isEmpty) {
      return <String, Object?>{'ok': false, 'error': 'chapters empty'};
    }
    unawaited(
      nav.push<void>(
        MaterialPageRoute<void>(
          builder: (_) => NovelReaderPage(
            bookId: args['bookId']?.toString() ?? '',
            title: args['title']?.toString(),
            author: args['author']?.toString(),
            sourceKey: args['sourceKey']?.toString(),
            bookUrl: args['bookUrl']?.toString(),
            chapterIndex: args['chapterIndex'] is num
                ? (args['chapterIndex'] as num).toInt()
                : 0,
            chapters: chapters,
            onlineEngine: engine,
            sourceStore: store,
          ),
        ),
      ),
    );
    return <String, Object?>{'ok': true};
  });
}

/// 生产默认「我的」页构造器：C 线页面只认列表服务，续播缝在这里接到
/// P 线的 `MusicPlayerUi.playSong`。注入非本线实现时给可读占位而不是崩溃。
///
/// [userLibrary]/[playlistRead] 用于「账号收藏（我喜欢）」段：账号的收藏歌曲
/// 不在本地库，而在云歌单「我喜欢」（`is_def == 2`），需登录后按
/// user_playlist → playlist_track_all_new 取；[authEpoch] 让切号/登录后自动重拉。
MusicLibraryBuilder _defaultMusicLibraryBuilder({
  MusicUserLibraryApi? userLibrary,
  MusicPlaylistReadApi? playlistRead,
  ValueListenable<int>? authEpoch,
}) {
  return (
    context,
    playerUi,
    collect,
    history, {
    int initialTab = 0,
    bool showTabSwitch = true,
  }) {
    final collectService = collect is MusicCollectService ? collect : null;
    final historyService = history is MusicHistoryService ? history : null;
    if (collectService == null || historyService == null) {
      return const Center(child: Text('音乐库未接线'));
    }
    return MusicLibraryPage(
      collect: collectService,
      history: historyService,
      onPlaySong: (song, startAt) => playerUi.playSong(song, startAt: startAt),
      onPlayList: (songs, {startIndex = 0}) =>
          playerUi.playList(songs, startIndex: startIndex),
      userLibrary: userLibrary,
      playlistRead: playlistRead,
      authEpoch: authEpoch,
      initialTab: initialTab,
      showTabSwitch: showTabSwitch,
    );
  };
}

/// 测试隔离：清空目录表，只关闭 registry 自己创建的 DB；
/// 测试注入的 DB 由测试自己关闭。允许重复调用。
Future<void> resetAppModulesForTest() async {
  appModules.clear();
  appModulesError = null;
  await _resetOwnedDb();
}

/// 生产下载根目录：应用支持目录下 `comic_downloads/`。
///
/// 首次真正下载时才调用（ComicLocalDownloadService 惰性取目录），启动期
/// 不碰 path_provider。
Future<Directory> defaultComicDownloadDirectory() async {
  final support = await getApplicationSupportDirectory();
  return Directory(p.join(support.path, 'comic_downloads'));
}

/// 下载图片字节：复用源抓取客户端（同一 UA/Cookie 罐），Referer 取图片
/// URL 同源——与阅读器默认加载器的兜底策略一致，但多了登录态。
Future<Uint8List> _fetchComicImageBytes(
  ComicHttpClient client,
  String url,
) async {
  final uri = Uri.tryParse(url);
  final referer = uri != null && uri.isAbsolute
      ? '${uri.scheme}://${uri.authority}/'
      : null;
  final response = await client.fetch(
    url,
    options: ComicFetchOptions(
      referer: referer,
      // 明确图片语义：沿用默认的 HTML Accept 有站点会直接 403/返回错误页。
      headers: const <String, String>{
        'Accept': 'image/avif,image/webp,image/apng,image/*,*/*;q=0.8',
      },
    ),
  );
  if (!response.isSuccessful) {
    throw HttpException('HTTP ${response.statusCode}', uri: uri);
  }
  return Uint8List.fromList(response.bodyBytes);
}

/// 生产漫画抓取客户端：持久 Cookie（`comic_cookies.json`），装配期加载完成，
/// 让源脚本的同步 `getCookies` 能立刻看到上次保存的登录态/`cf_clearance`。
/// 测试一律注入 `comicHttpClient`，不会走到 path_provider。
Future<ComicWebClient> _createDefaultComicClient() async {
  final jar = await ComicCookieJar.openDefault();
  final client = ComicWebClient(
    cookieJar: jar,
    challengeSolver: ComicChallengeWebViewSolver(
      navigatorProvider: () => MimaoApp.navigatorKey.currentState,
    ),
    proxyRule: networkSettings.findProxy,
  );
  await client.ready();
  return client;
}

Future<void> _resetOwnedDb() async {
  // 先从 /db 可寻址表摘掉再关闭：dev 端点永不摸到已关闭连接。
  devUnregisterDatabase('comic');
  final comicDb = _ownedComicDb;
  _ownedComicDb = null;
  if (comicDb != null) {
    try {
      await comicDb.close();
    } catch (_) {
      // 同上。
    }
  }
  devUnregisterDatabase('music');
  final musicDb = _ownedMusicDb;
  _ownedMusicDb = null;
  if (musicDb != null) {
    try {
      await musicDb.close();
    } catch (_) {
      // 同上；惰性连接从未打开时 close 是空操作。
    }
  }
  devUnregisterDatabase('novel');
  final novelDictLookup = _ownedNovelDictLookup;
  _ownedNovelDictLookup = null;
  if (novelDictLookup != null) {
    try {
      novelDictLookup.close();
    } catch (_) {
      // 查询服务只在真正查过词后才持有传输；关闭失败不影响下次装配。
    }
  }
  final novelDb = _ownedNovelDb;
  _ownedNovelDb = null;
  if (novelDb != null) {
    try {
      await novelDb.close();
    } catch (_) {
      // 同上；惰性连接从未打开时 close 是空操作。
    }
  }
}

/// 书源调试的 dev HTTP 通道（debug-only）：把 `NovelSourceDebugger` 暴露成
/// `/eval` 能力，桌面端用「应用内调试页」，命令行/CI 用这条 HTTP 接口。
///
/// 接口形态（与 Android 复用的契约）：
///   - `novel.verify`  `{source, keyword?}` → 完整校验链结果 JSON
///   - `novel.debug`   `{source, action, keyword?, bookId?, bookUrl?, chapterUrl?}`
///     → 单动作调试结果（含原始 HTML、JS 日志、事件链）
///   - `novel.sources` 已由 [_registerNovelDevCapabilities] 提供
///
/// 不移植 Android 的 WebSocket 服务形态：桌面端走应用内页面 + 本地 HTTP，
/// 两者调用的是同一个 `NovelSourceDebugger`，行为一致。
void _registerNovelSourceDebugCapabilities({
  required NovelOnlineEngine engine,
  required NovelSourceStorage store,
}) {
  Future<NovelBookSource?> resolveSource(Map<String, Object?> args) async {
    final needle = (args['source'] ?? args['sourceKey'] ?? '').toString();
    if (needle.isEmpty) return null;
    final sources = await store.loadAll();
    for (final candidate in sources) {
      if (candidate.key == needle || candidate.name == needle) return candidate;
    }
    return null;
  }

  devRegisterCapability('novel.verify', (args) async {
    final source = await resolveSource(args);
    if (source == null) {
      return <String, Object?>{'ok': false, 'error': 'source not found'};
    }
    final debugger = NovelSourceDebugger(engine: engine);
    final result = await debugger.verify(
      source,
      keyword: (args['keyword'] ?? '').toString(),
    );
    return <String, Object?>{'ok': true, 'result': result.toJson()};
  });

  devRegisterCapability('novel.debug', (args) async {
    final source = await resolveSource(args);
    if (source == null) {
      return <String, Object?>{'ok': false, 'error': 'source not found'};
    }
    final actionName = (args['action'] ?? 'search').toString();
    final action = NovelDebugAction.values.firstWhere(
      (value) => value.name == actionName,
      orElse: () => NovelDebugAction.search,
    );
    final bookUrl = (args['bookUrl'] ?? '').toString();
    final book = bookUrl.isEmpty
        ? null
        : NovelSummary(
            id: (args['bookId'] ?? bookUrl).toString(),
            title: (args['title'] ?? '').toString(),
            author: (args['author'] ?? '').toString(),
            sourceKey: source.key,
            bookUrl: bookUrl,
          );
    final chapterUrl = (args['chapterUrl'] ?? '').toString();
    final chapter = chapterUrl.isEmpty
        ? null
        : NovelChapter(
            id: chapterUrl,
            title: (args['chapterTitle'] ?? '').toString(),
            index: args['chapterIndex'] is num
                ? (args['chapterIndex']! as num).toInt()
                : 0,
            url: chapterUrl,
          );
    final run = await NovelSourceDebugger(engine: engine).debug(
      source: source,
      action: action,
      keyword: (args['keyword'] ?? '').toString(),
      book: book,
      chapter: chapter,
    );
    // 原始 HTML 可能很大：HTTP 通道默认只回长度与头部预览，要全文传
    // `includeHtml: true`（命令行排查时显式要）。
    final includeHtml = args['includeHtml'] == true;
    final payload = run.toJson();
    if (!includeHtml && run.rawHtml.isNotEmpty) {
      payload['rawHtmlPreview'] = run.rawHtml.length <= 2000
          ? run.rawHtml
          : run.rawHtml.substring(0, 2000);
      payload['rawHtmlOmitted'] = true;
    } else {
      payload['rawHtml'] = run.rawHtml;
    }
    return <String, Object?>{'ok': run.isOk, 'result': payload};
  });
}
