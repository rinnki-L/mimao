// ignore_for_file: deprecated_member_use — 与模块页面测试同款说明。
/// 播放 UI 测试：入口点歌进播放页、播放/暂停、拖动 seek、错误重试、mini player。
///
/// 全部走 fake engine + fake playbackApi，不初始化 media_kit、不联网。
library;

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/music/api/music_api.dart';
import 'package:mimao/music/client/kugou_error.dart';
import 'package:mimao/music/client/kugou_identity.dart';
import 'package:mimao/music/models/music_models.dart';
import 'package:mimao/music/models/user_library_models.dart';
import 'package:mimao/music/music_store.dart';
import 'package:mimao/music/pages/music_module_page.dart';
import 'package:mimao/music/player/pages/music_mini_player.dart';
import 'package:mimao/music/player/pages/music_player_page.dart';
import 'package:mimao/music/player/play_mode.dart';
import 'package:mimao/music/player/playback_engine.dart';
import 'package:mimao/music/player/player_store.dart';
import 'package:mimao/music/player/player_ui_impl.dart';
import 'package:mimao/music/player/song_collection.dart';

import 'player_fakes.dart';
import 'song_collection_fakes.dart';

class _FakeMusicApi implements MusicApi {
  @override
  Future<MusicPage<MusicSong>> searchSongs({
    required String keyword,
    int page = 1,
    int pageSize = 30,
  }) async =>
      MusicPage<MusicSong>(page: 1, items: <MusicSong>[fakeSong(title: '稻香')]);

  @override
  Future<KugouIdentity> ensureDevice() async => KugouIdentity.anonymous();

  @override
  Future<KugouIdentity?> currentIdentity() async => null;
}

/// [fakeSong] 不接受 coverUrl：复制一份并替换封面，供队列封面用例使用。
MusicSong _withCover(MusicSong song, String coverUrl) => MusicSong(
  id: song.id,
  audioId: song.audioId,
  hash: song.hash,
  title: song.title,
  artists: song.artists,
  albumId: song.albumId,
  albumTitle: song.albumTitle,
  durationMs: song.durationMs,
  coverUrl: coverUrl,
);

/// 测试用云歌单：只填 UI 需要的字段，其余保持空/未知。
MusicUserPlaylist _playlist({
  int? cloudListId = 101,
  String title = '我的收藏',
  int? songCount = 3,
  int? defaultKind,
}) => MusicUserPlaylist(
  cloudListId: cloudListId,
  globalId: 'g-$cloudListId',
  creatorGlobalId: 'creator',
  title: title,
  descriptionPresent: false,
  tagsPresent: false,
  description: '',
  tags: '',
  coverUrl: '',
  creatorId: 1,
  creatorName: '我',
  creatorListId: 1,
  songCount: songCount,
  revision: 0,
  sortIndex: 0,
  sourceCode: 0,
  kind: MusicCloudPlaylistKind.owned,
  kindCode: 0,
  editable: true,
  private: null,
  published: null,
  deleted: null,
  dropped: null,
  customCover: null,
  defaultKind: defaultKind,
  flagCodes: const MusicPlaylistFlagCodes(
    editable: null,
    private: null,
    published: null,
    deleted: null,
    dropped: null,
    customCover: null,
  ),
  createdAtSeconds: null,
  updatedAtSeconds: null,
);

void main() {
  late FakeMusicEngine engine;
  late FakePlaybackApi playback;
  late MusicPlayerUiImpl playerUi;
  late MusicStore store;

  setUp(() {
    engine = FakeMusicEngine();
    playback = FakePlaybackApi();
    playerUi = MusicPlayerUiImpl(
      MusicPlayerStore(playbackApi: playback, engineFactory: () => engine),
    );
    store = MusicStore(_FakeMusicApi());
  });

  tearDown(() => playerUi.dispose());

  Future<void> pumpModule(WidgetTester tester) async {
    await tester.pumpWidget(
      MaterialApp(
        home: MusicModulePage(store: store, embedded: true, playerUi: playerUi),
      ),
    );
    await tester.pumpAndSettle();
  }

  Future<void> searchAndOpen(WidgetTester tester) async {
    await tester.enterText(find.byType(TextField), '稻香');
    await tester.tap(find.byTooltip('搜索'));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(ListTile, '稻香'));
    // 歌曲行改成 onTap + onDoubleTap 共存：单击要等双击判定窗口（约
    // 300ms）过期才触发，pumpAndSettle 只推进动画帧、不推进这个 Timer。
    await tester.pump(const Duration(milliseconds: 300));
    await tester.pumpAndSettle();
  }

  testWidgets('点列表项进入播放页并显示歌名/歌手', (tester) async {
    await pumpModule(tester);
    await searchAndOpen(tester);

    expect(find.byType(MusicPlayerPage), findsOneWidget);
    expect(find.text('正在播放'), findsOneWidget);
    expect(find.text('稻香'), findsWidgets);
    expect(find.text('周杰伦'), findsWidgets);
    expect(playerUi.store.currentSong!.id, '7301');
    expect(engine.openedUrl, 'https://cdn.example/7301.mp3');
    expect(engine.playCalls, 1);
  });

  testWidgets('播放/暂停按钮切换图标并调用引擎', (tester) async {
    await pumpModule(tester);
    await searchAndOpen(tester);

    final page = find.byType(MusicPlayerPage);
    final playButton = find.descendant(
      of: page,
      matching: find.byTooltip('播放'),
    );
    expect(playButton, findsOneWidget);

    await tester.tap(playButton);
    await tester.pump();
    expect(
      find.descendant(of: page, matching: find.byTooltip('暂停')),
      findsOneWidget,
    );
    expect(engine.playCalls, 2, reason: 'playSong 一次 + toggle 一次');

    await tester.tap(find.descendant(of: page, matching: find.byTooltip('暂停')));
    await tester.pump();
    expect(
      find.descendant(of: page, matching: find.byTooltip('播放')),
      findsOneWidget,
    );
    expect(engine.pauseCalls, 1);
  });

  testWidgets('拖动进度条调用 seek', (tester) async {
    await pumpModule(tester);
    await searchAndOpen(tester);

    engine.emit(
      const MusicPlaybackSnapshot(
        position: Duration.zero,
        duration: Duration(seconds: 200),
        playing: true,
      ),
    );
    // MobX 反应在事件投递后调度下一帧：pumpAndSettle 才看到 slider 变为可用。
    await tester.pumpAndSettle();

    final slider = find.descendant(
      of: find.byType(MusicPlayerPage),
      matching: find.byType(Slider),
    );
    final rect = tester.getRect(slider);
    // 点轨道 75% 处：Slider 会走 onChangeStart → onChange → onChangeEnd。
    await tester.tapAt(Offset(rect.left + rect.width * 0.75, rect.center.dy));
    await tester.pumpAndSettle();

    expect(engine.seeks, isNotEmpty);
  });

  testWidgets('解析失败显示错误态与重试；重试走同一链路', (tester) async {
    playback.failure = const KugouApiException('authentication', '过期');
    await pumpModule(tester);
    await searchAndOpen(tester);

    expect(find.text('请先登录酷狗账号后播放'), findsOneWidget);
    expect(find.text('重试'), findsOneWidget);

    playback.failure = null;
    await tester.tap(find.text('重试'));
    await tester.pumpAndSettle();

    expect(find.text('请先登录酷狗账号后播放'), findsNothing);
    expect(playback.resolvedSongs.single.id, '7301');
    expect(engine.playCalls, 1);
  });

  testWidgets('队列为空无 mini player；点歌后出现且可点回播放页', (tester) async {
    await pumpModule(tester);
    expect(find.byType(MusicMiniPlayer), findsNothing);

    await searchAndOpen(tester);
    expect(find.byType(MusicMiniPlayer), findsNothing, reason: '播放页在上层');

    await tester.pageBack();
    await tester.pumpAndSettle();
    expect(find.byType(MusicMiniPlayer), findsOneWidget);

    // 点标题（非按钮区域）进播放页：改造后迷你条中心是播放按钮，
    // 不能再点整卡的几何中心。
    await tester.tap(
      find.descendant(
        of: find.byType(MusicMiniPlayer),
        matching: find.text('稻香'),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.byType(MusicPlayerPage), findsOneWidget);
  });

  group('迷你条传输控件 / 模式卡片 / 队列抽屉', () {
    const secondHash = 'bbcdef0123456789abcdef0123456789';
    const thirdHash = 'ccdef0123456789abcdef0123456789';

    /// 两首歌：[fakeSong] 在 index 0，晴天在 index 1。
    Future<MusicPlayerStore> seedTwoSongs() async {
      final store = MusicPlayerStore(
        playbackApi: playback,
        engineFactory: () => engine,
      );
      addTearDown(store.dispose);
      await store.playSong(fakeSong());
      await store.playSong(fakeSong(id: '7302', title: '晴天', hash: secondHash));
      await store.playAt(0);
      return store;
    }

    /// 迷你条放在屏幕底部，与生产布局一致（模式卡片的「上方」才有空间）。
    Future<void> pumpMini(WidgetTester tester, MusicPlayerStore store) async {
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Align(
              alignment: Alignment.bottomCenter,
              child: MusicMiniPlayer(player: store),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
    }

    testWidgets('上一首/下一首按钮存在并驱动 store 切歌', (tester) async {
      final store = await seedTwoSongs();
      await pumpMini(tester, store);

      expect(find.byKey(const Key('mini-previous')), findsOneWidget);
      expect(find.byKey(const Key('mini-play-pause')), findsOneWidget);
      expect(find.byKey(const Key('mini-next')), findsOneWidget);

      await tester.tap(find.byKey(const Key('mini-next')));
      await tester.pumpAndSettle();
      expect(store.index, 1);
      expect(engine.openedUrl, 'https://cdn.example/7302.mp3');

      await tester.tap(find.byKey(const Key('mini-previous')));
      await tester.pumpAndSettle();
      expect(store.index, 0);
      expect(engine.openedUrl, 'https://cdn.example/7301.mp3');
    });

    testWidgets('模式按钮：卡片只列另外两种模式，弹在按钮上方，点选生效', (tester) async {
      final store = await seedTwoSongs();
      await pumpMini(tester, store);

      expect(find.byKey(const Key('mini-play-mode')), findsOneWidget);
      expect(store.playMode, PlayMode.listLoop);
      expect(find.byIcon(Icons.repeat), findsOneWidget);

      await tester.tap(find.byKey(const Key('mini-play-mode')));
      await tester.pumpAndSettle();

      final card = find.byKey(const Key('music-mode-card'));
      expect(card, findsOneWidget);
      // 只列另外两种：当前模式（列表循环）不出现在卡片里。
      expect(find.text('随机'), findsOneWidget);
      expect(find.text('单曲循环'), findsOneWidget);
      expect(find.text('列表循环'), findsNothing);
      expect(find.byKey(const Key('music-mode-option-listLoop')), findsNothing);
      // 卡片整体在模式按钮上方。
      expect(
        tester.getRect(card).bottom,
        lessThanOrEqualTo(
          tester.getRect(find.byKey(const Key('mini-play-mode'))).top,
        ),
      );

      await tester.tap(find.text('随机'));
      await tester.pumpAndSettle();

      expect(store.playMode, PlayMode.shuffle);
      expect(find.byKey(const Key('music-mode-card')), findsNothing);
      // setPlayMode 在弹窗 pop 完成后的微任务里执行，补一帧让 Observer 重建。
      await tester.pump();
      expect(find.byIcon(Icons.shuffle), findsOneWidget);

      // 再打开：当前是随机，卡片只列单曲循环 / 列表循环。
      await tester.tap(find.byKey(const Key('mini-play-mode')));
      await tester.pumpAndSettle();
      expect(find.text('随机'), findsNothing);
      expect(find.text('单曲循环'), findsOneWidget);
      expect(find.text('列表循环'), findsOneWidget);

      await tester.tap(find.text('列表循环'));
      await tester.pumpAndSettle();
      expect(store.playMode, PlayMode.listLoop);
      expect(find.byKey(const Key('music-mode-card')), findsNothing);
    });

    testWidgets('列表按钮：右侧抽屉只含队列，点行切歌并关闭', (tester) async {
      final store = await seedTwoSongs();
      await pumpMini(tester, store);

      await tester.tap(find.byKey(const Key('mini-queue')));
      await tester.pumpAndSettle();

      expect(find.byKey(const Key('music-queue-drawer')), findsOneWidget);
      expect(find.byKey(const Key('music-queue-list')), findsOneWidget);
      // 模式选择已迁到独立卡片，抽屉里不再有模式控件。
      expect(find.byKey(const Key('music-queue-play-mode')), findsNothing);
      expect(find.text('播放模式'), findsNothing);
      expect(find.widgetWithText(ListTile, '稻香'), findsOneWidget);
      expect(find.widgetWithText(ListTile, '晴天'), findsOneWidget);

      await tester.tap(find.widgetWithText(ListTile, '晴天'));
      await tester.pumpAndSettle();
      expect(store.index, 1);
      expect(engine.openedUrl, 'https://cdn.example/7302.mp3');
      expect(find.byKey(const Key('music-queue-list')), findsNothing);
    });

    testWidgets('队列抽屉：有封面渲染 Image，空封面回退图标', (tester) async {
      final store = MusicPlayerStore(
        playbackApi: playback,
        engineFactory: () => engine,
      );
      addTearDown(store.dispose);
      await store.playSong(fakeSong());
      await store.playSong(
        _withCover(
          fakeSong(id: '7302', title: '晴天', hash: secondHash),
          'https://img.example/7302.jpg',
        ),
      );
      await store.playSong(fakeSong(id: '7303', title: '夜曲', hash: thirdHash));
      await store.playAt(0);
      await pumpMini(tester, store);

      await tester.tap(find.byKey(const Key('mini-queue')));
      await tester.pumpAndSettle();

      final drawer = find.byKey(const Key('music-queue-drawer'));
      final withCover = find.widgetWithText(ListTile, '晴天');
      final noCover = find.widgetWithText(ListTile, '稻香');
      // 测试环境无网络：Image.network 会走 errorBuilder，不抛异常。
      expect(
        find.descendant(of: withCover, matching: find.byType(Image)),
        findsOneWidget,
        reason: '晴天的 coverUrl 非空，leading 走网络图',
      );
      expect(
        find.descendant(of: noCover, matching: find.byType(Image)),
        findsNothing,
      );
      expect(
        find.descendant(of: noCover, matching: find.byIcon(Icons.music_note)),
        findsOneWidget,
        reason: '空封面走图标兜底',
      );
      // 当前曲提示仍在：喇叭图标作为 trailing。
      expect(
        find.descendant(of: drawer, matching: find.byIcon(Icons.volume_up)),
        findsOneWidget,
      );
      expect(tester.takeException(), isNull);
    });

    testWidgets('迷你条进度条可拖动 seek，且不触发整卡进播放页', (tester) async {
      final store = await seedTwoSongs();
      await pumpMini(tester, store);

      engine.emit(
        const MusicPlaybackSnapshot(
          position: Duration.zero,
          duration: Duration(seconds: 200),
          playing: true,
        ),
      );
      await tester.pumpAndSettle();

      final bar = find.byKey(const Key('mini-wavy-progress'));
      final rect = tester.getRect(bar);
      // 从条中心（50%）向右拖 25%：松手时落在 ~75% 处（允许手势 slop 误差）。
      await tester.dragFrom(rect.center, Offset(rect.width * 0.25, 0));
      await tester.pumpAndSettle();

      expect(engine.seeks, isNotEmpty);
      expect(engine.seeks.last.inMilliseconds, greaterThan(120000));
      expect(engine.seeks.last.inMilliseconds, lessThan(170000));
      expect(find.byType(MusicPlayerPage), findsNothing);
    });
  });

  // ---- MD3 Expressive 波浪进度条（M4-P）----

  testWidgets('播放页出现波浪进度条（可拖动 Slider）', (tester) async {
    await pumpModule(tester);
    await searchAndOpen(tester);

    expect(
      find.byKey(const Key('player-wavy-progress')),
      findsOneWidget,
      reason: '播放页替换为波浪进度条后仍保留 Slider 供点击 seek',
    );
    // 波浪进度条本体仍是 Slider，既有 find.byType(Slider) 测试不受影响。
    expect(
      find.descendant(
        of: find.byType(MusicPlayerPage),
        matching: find.byType(Slider),
      ),
      findsOneWidget,
    );
  });

  testWidgets('迷你条波浪进度条可点按 seek（不进播放页）', (tester) async {
    await pumpModule(tester);
    await searchAndOpen(tester);
    await tester.pageBack();
    await tester.pumpAndSettle();

    // 有播放进度时底部绘制波形细条。
    engine.emit(
      const MusicPlaybackSnapshot(
        position: Duration(seconds: 30),
        duration: Duration(seconds: 200),
        playing: true,
      ),
    );
    await tester.pumpAndSettle();

    final mini = find.byType(MusicMiniPlayer);
    final progress = find.descendant(
      of: mini,
      matching: find.byKey(const Key('mini-wavy-progress')),
    );
    expect(progress, findsOneWidget);

    final before = engine.seeks.length;
    final rect = tester.getRect(progress);
    // 点 75% 处：条的 seek 手势区自己赢竞技场，只 seek 不进播放页。
    await tester.tapAt(Offset(rect.left + rect.width * 0.75, rect.center.dy));
    await tester.pumpAndSettle();

    expect(engine.seeks, hasLength(before + 1), reason: '点按只在抬起时 seek 一次');
    expect(
      engine.seeks.last.inMilliseconds,
      closeTo(200000 * 0.75, 2000),
      reason: '75% × 200s ≈ 150s',
    );
    expect(find.byType(MusicPlayerPage), findsNothing);
  });

  testWidgets('拖动波浪进度条后 engine.seeks 非空且 pumpAndSettle 收敛', (tester) async {
    await pumpModule(tester);
    await searchAndOpen(tester);

    engine.emit(
      const MusicPlaybackSnapshot(
        position: Duration.zero,
        duration: Duration(seconds: 200),
        playing: true,
      ),
    );
    await tester.pumpAndSettle();

    final slider = find.byKey(const Key('player-wavy-progress'));
    final rect = tester.getRect(slider);
    await tester.tapAt(Offset(rect.left + rect.width * 0.75, rect.center.dy));
    await tester.pumpAndSettle();

    expect(engine.seeks, isNotEmpty);
    expect(engine.seeks.last.inSeconds, greaterThan(0));
  });

  // ---- 添加到我喜欢 / 添加到歌单（MusicSongCollection）----

  group('添加到我喜欢 / 添加到歌单', () {
    late FakeSongCollection collection;

    setUp(() {
      collection = FakeSongCollection(
        playlists: <MusicUserPlaylist>[
          _playlist(cloudListId: 101, title: '通勤'),
          _playlist(cloudListId: 102, title: '睡前', songCount: 7),
        ],
      );
    });

    /// 播放一首歌并直接挂播放页（不经过模块页，聚焦按钮本身）。
    Future<void> pumpPlayer(
      WidgetTester tester, {
      MusicSongCollection? songCollection,
    }) async {
      await playerUi.store.playSong(fakeSong());
      await tester.pumpWidget(
        MaterialApp(
          home: MusicPlayerPage(
            player: playerUi.store,
            songCollection: songCollection,
          ),
        ),
      );
      await tester.pumpAndSettle();
    }

    testWidgets('注入时两个按钮出现；未注入时隐藏', (tester) async {
      await pumpPlayer(tester, songCollection: collection);
      expect(find.byKey(const Key('player-add-favorite')), findsOneWidget);
      expect(find.byKey(const Key('player-add-playlist')), findsOneWidget);
      expect(find.byTooltip('添加到我喜欢'), findsOneWidget);
      expect(find.byTooltip('添加到歌单'), findsOneWidget);

      await pumpPlayer(tester);
      expect(find.byKey(const Key('player-add-favorite')), findsNothing);
      expect(find.byKey(const Key('player-add-playlist')), findsNothing);
    });

    testWidgets('点「添加到我喜欢」写入当前曲目并给出成功提示', (tester) async {
      await pumpPlayer(tester, songCollection: collection);

      await tester.tap(find.byKey(const Key('player-add-favorite')));
      await tester.pumpAndSettle();

      expect(collection.addedToFavorite.single.id, '7301');
      expect(find.text('已添加到我喜欢'), findsOneWidget);
      expect(tester.takeException(), isNull);
    });

    testWidgets('点「添加到歌单」列出可编辑歌单，选中后写入并关闭弹窗', (tester) async {
      await pumpPlayer(tester, songCollection: collection);

      await tester.tap(find.byKey(const Key('player-add-playlist')));
      await tester.pumpAndSettle();

      expect(find.byKey(const Key('add-to-playlist-sheet')), findsOneWidget);
      expect(find.text('添加到歌单'), findsOneWidget);
      expect(find.byKey(const Key('add-to-playlist-item-0')), findsOneWidget);
      expect(find.byKey(const Key('add-to-playlist-item-1')), findsOneWidget);
      expect(find.text('通勤'), findsOneWidget);
      expect(find.text('3 首'), findsOneWidget);
      expect(find.text('睡前'), findsOneWidget);
      expect(find.text('7 首'), findsOneWidget);

      await tester.tap(find.byKey(const Key('add-to-playlist-item-1')));
      await tester.pumpAndSettle();

      expect(collection.addedToPlaylists.single.id, '7301');
      expect(collection.lastTargetPlaylist!.cloudListId, 102);
      expect(find.byKey(const Key('add-to-playlist-sheet')), findsNothing);
      expect(find.text('已添加到「睡前」'), findsOneWidget);
    });

    testWidgets('收藏失败（未登录）不崩，提示登录且不记录成功', (tester) async {
      collection.error = const KugouApiException('authentication', '未登录');
      await pumpPlayer(tester, songCollection: collection);

      await tester.tap(find.byKey(const Key('player-add-favorite')));
      await tester.pumpAndSettle();

      expect(find.text('请先登录酷狗账号'), findsOneWidget);
      expect(collection.addedToFavorite, isEmpty);
      expect(tester.takeException(), isNull);
    });

    testWidgets('歌单加载失败显示「加载失败」，重试后恢复列表', (tester) async {
      collection.error = const KugouApiException('http', '网络异常');
      await pumpPlayer(tester, songCollection: collection);

      await tester.tap(find.byKey(const Key('player-add-playlist')));
      await tester.pumpAndSettle();

      expect(find.text('加载失败'), findsOneWidget);
      expect(find.byKey(const Key('add-to-playlist-retry')), findsOneWidget);

      collection.error = null;
      await tester.tap(find.byKey(const Key('add-to-playlist-retry')));
      await tester.pumpAndSettle();

      expect(find.text('加载失败'), findsNothing);
      expect(find.byKey(const Key('add-to-playlist-item-0')), findsOneWidget);
      expect(find.text('通勤'), findsOneWidget);
    });

    testWidgets('歌单为空时显示「暂无可添加的歌单」', (tester) async {
      collection.playlists = <MusicUserPlaylist>[];
      await pumpPlayer(tester, songCollection: collection);

      await tester.tap(find.byKey(const Key('player-add-playlist')));
      await tester.pumpAndSettle();

      expect(find.text('暂无可添加的歌单'), findsOneWidget);
      expect(find.byKey(const Key('add-to-playlist-list')), findsNothing);
    });

    testWidgets('加歌失败保留弹窗并提示，恢复后可重试成功', (tester) async {
      await pumpPlayer(tester, songCollection: collection);
      await tester.tap(find.byKey(const Key('player-add-playlist')));
      await tester.pumpAndSettle();

      collection.error = const KugouApiException('business', '风控拦截');
      await tester.tap(find.byKey(const Key('add-to-playlist-item-0')));
      await tester.pumpAndSettle();

      expect(find.text('操作失败：风控拦截'), findsOneWidget);
      expect(find.byKey(const Key('add-to-playlist-sheet')), findsOneWidget);
      expect(collection.addedToPlaylists, isEmpty);

      collection.error = null;
      await tester.tap(find.byKey(const Key('add-to-playlist-item-0')));
      await tester.pumpAndSettle();

      expect(collection.addedToPlaylists.single.id, '7301');
      expect(find.byKey(const Key('add-to-playlist-sheet')), findsNothing);
      // SnackBar 排队：先等失败提示的 4 秒展示结束，成功提示才轮到。
      await tester.pump(const Duration(seconds: 5));
      await tester.pumpAndSettle();
      expect(find.text('已添加到「通勤」'), findsOneWidget);
    });

    testWidgets('迷你条注入后出现心形收藏按钮，点击写入我喜欢', (tester) async {
      final miniStore = MusicPlayerStore(
        playbackApi: playback,
        engineFactory: () => engine,
      );
      addTearDown(miniStore.dispose);
      await miniStore.playSong(fakeSong());

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Align(
              alignment: Alignment.bottomCenter,
              child: MusicMiniPlayer(
                player: miniStore,
                songCollection: collection,
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.byKey(const Key('mini-add-favorite')), findsOneWidget);
      await tester.tap(find.byKey(const Key('mini-add-favorite')));
      await tester.pumpAndSettle();

      expect(collection.addedToFavorite.single.id, '7301');
      expect(find.text('已添加到我喜欢'), findsOneWidget);
    });

    testWidgets('迷你条未注入 songCollection 时不显示收藏按钮', (tester) async {
      final miniStore = MusicPlayerStore(
        playbackApi: playback,
        engineFactory: () => engine,
      );
      addTearDown(miniStore.dispose);
      await miniStore.playSong(fakeSong());

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Align(
              alignment: Alignment.bottomCenter,
              child: MusicMiniPlayer(player: miniStore),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.byKey(const Key('mini-add-favorite')), findsNothing);
    });
  });

  // ---- 播放倍速（0.5x–2x）----

  group('播放倍速', () {
    late FakeMusicSettings settings;
    late MusicPlayerStore speedStore;

    /// 直接挂播放页（不经过模块页搜索），带注入设置与 fake 引擎。
    Future<void> pumpPlayer(WidgetTester tester) async {
      await speedStore.playSong(fakeSong());
      await tester.pumpWidget(
        MaterialApp(home: MusicPlayerPage(player: speedStore)),
      );
      await tester.pumpAndSettle();
    }

    setUp(() {
      settings = FakeMusicSettings();
      speedStore = MusicPlayerStore(
        playbackApi: playback,
        engineFactory: () => engine,
        settings: settings,
      );
      addTearDown(speedStore.dispose);
    });

    testWidgets('倍速按钮弹出六档菜单，当前原速打勾', (tester) async {
      await pumpPlayer(tester);

      final button = find.byKey(const Key('player-playback-speed'));
      expect(button, findsOneWidget);
      expect(find.byTooltip('播放倍速 1x'), findsOneWidget);

      await tester.tap(button);
      await tester.pumpAndSettle();

      expect(find.byKey(const Key('music-speed-menu')), findsOneWidget);
      // 六档全部列出。
      for (final label in <String>[
        '0.5x',
        '0.75x',
        '1x',
        '1.25x',
        '1.5x',
        '2x',
      ]) {
        expect(find.byKey(Key('music-speed-option-$label')), findsOneWidget);
      }
      expect(find.text('0.5x'), findsOneWidget);
      expect(find.text('2x'), findsOneWidget);
      // 当前原速档打勾（一个有对勾图标）。
      expect(find.byIcon(Icons.check), findsOneWidget);
    });

    testWidgets('选中 1.5x 调用 setSpeed 且持久化到设置', (tester) async {
      await pumpPlayer(tester);
      await tester.tap(find.byKey(const Key('player-playback-speed')));
      await tester.pumpAndSettle();

      await tester.tap(find.byKey(const Key('music-speed-option-1.5x')));
      await tester.pumpAndSettle();

      expect(speedStore.playbackSpeed, 1.5);
      // 引擎收到了新倍速（构造期恢复也调了一次 setSpeed(1.0)，取最后一次）。
      expect(engine.speeds, isNotEmpty);
      expect(engine.speeds.last, 1.5);
      // 设置被持久化。
      expect(settings.savedSpeeds, contains(1.5));
      expect(settings.playbackSpeed, 1.5);
      // 菜单关闭且图标角标显示当前倍速。
      expect(find.byKey(const Key('music-speed-menu')), findsNothing);
      expect(find.byTooltip('播放倍速 1.5x'), findsOneWidget);
    });

    testWidgets('每档都能选：0.5x / 2x 的文案与调用', (tester) async {
      await pumpPlayer(tester);

      for (final label in <String>['0.5x', '2x']) {
        await tester.tap(find.byKey(const Key('player-playback-speed')));
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(Key('music-speed-option-$label')));
        await tester.pumpAndSettle();
      }

      expect(engine.speeds.last, 2.0);
      expect(settings.playbackSpeed, 2.0);
    });

    testWidgets('进播放页时按设置恢复倍速并应用到引擎', (tester) async {
      // 预置持久化倍速 1.25x；引擎首次构造时 restore 应读到并应用。
      settings = FakeMusicSettings(playbackSpeed: 1.25);
      speedStore = MusicPlayerStore(
        playbackApi: playback,
        engineFactory: () => engine,
        settings: settings,
      );
      addTearDown(speedStore.dispose);

      await pumpPlayer(tester);

      expect(speedStore.playbackSpeed, 1.25);
      expect(engine.speeds, contains(1.25));
      expect(find.byTooltip('播放倍速 1.25x'), findsOneWidget);
    });

    testWidgets('用户先选倍速后读盘完成：不被恢复值覆盖', (tester) async {
      final slowSettings = FakeMusicSettings(playbackSpeed: 1.5);
      // 构造期读盘前内存值就是 1.5，模拟读盘完成后仍应尊重用户已选倍速。
      final store = MusicPlayerStore(
        playbackApi: playback,
        engineFactory: () => engine,
        settings: slowSettings,
      );
      addTearDown(store.dispose);
      await store.setPlaybackSpeed(0.5); // 用户主动选 0.5x
      expect(store.playbackSpeed, 0.5);

      await store.playSong(fakeSong());
      await tester.pumpWidget(
        MaterialApp(home: MusicPlayerPage(player: store)),
      );
      await tester.pumpAndSettle();

      expect(store.playbackSpeed, 0.5, reason: '用户选择优先于惰性恢复');
      expect(slowSettings.playbackSpeed, 0.5);
    });
  });
}
