// 阅读设置的纯数据模型——可序列化到 SettingsRepository 的 kv，不认识 Widget。
//
// 对齐 Venera Next 的设置项，但只保留"用 Flutter 原生能力就能做、且用户
// 肉眼可见价值高"的那些。长按/双击缩放、每屏图数、翻页动画等全部覆盖，
// 避免依赖 photo_view / scrollable_positioned_list 等第三方库。

import 'dart:convert';

import 'reader_view_mode.dart';

/// 快速收藏图片的触发方式（对齐 Venera「quickCollectImage」三档）。
///
/// 图片收藏本身已有完整链路（服务 / 表 / 收藏页 / 阅读器按钮），本枚举只
/// 决定"用什么手势触发"；缺省 [off] 保持改造前的双击缩放行为。
enum QuickCollectImage {
  off('关闭'),
  doubleTap('双击收藏'),
  swipe('划动收藏');

  const QuickCollectImage(this.label);

  final String label;
}

/// 一次阅读设置的完整快照（不可变；改设置用 copyWith 产生新对象）。
class ReaderSettings {
  const ReaderSettings({
    this.mode = ReaderViewMode.waterfallTopToBottom,
    this.autoLayout = false,
    this.imagesPerPage = 1,
    this.singleImageOnFirstPage = true,
    this.tapToTurnPages = true,
    this.reverseTapToTurnPages = false,
    this.pageAnimation = true,
    this.doubleTapToZoom = true,
    this.quickCollectImage = QuickCollectImage.off,
    this.longPressToZoom = true,
    this.showPageNumber = true,
    this.scrollSpeed = 1.0,
    this.preloadCount = 3,
    this.limitImageWidth = true,
    this.cropWhiteBorders = false,
    this.splitWideImages = false,
    this.invertSplit = false,
    this.einkRefresh = false,
    this.einkRefreshInterval = 3,
    this.einkRefreshStyle = 'black',
    this.sideMargin = 0,
    this.volumeKeys = true,
    this.autoReadingInterval = 8,
    this.dimBrightness = 100,
    this.saveImageDir = '',
  });

  final ReaderViewMode mode;

  /// 按图片宽高比自动切换阅读模式（只影响本次打开，不改保存的默认模式）。
  final bool autoLayout;
  final int imagesPerPage; // 分页模式每屏图数 1~5；连续/瀑布强制为 1
  final bool singleImageOnFirstPage;
  final bool tapToTurnPages;
  final bool reverseTapToTurnPages;
  final bool pageAnimation;
  final bool doubleTapToZoom;

  /// 快速收藏手势；off 时双击仍是缩放。
  final QuickCollectImage quickCollectImage;
  final bool longPressToZoom;
  final bool showPageNumber;
  final double scrollSpeed; // 连续模式滚轮/自动滚速度系数 0.5~3
  final int preloadCount; // 预加载图片数 1~16
  final bool limitImageWidth; // 纵向连续/瀑布限制长条图宽度
  final bool cropWhiteBorders; // 纵向连续/瀑布裁掉左右白边
  final bool splitWideImages; // 纵向模式把横向跨页图拆成上下两半
  final bool invertSplit; // 拆分的两半反序（左半在上）
  final bool einkRefresh; // 翻页模式每隔 N 页闪一次（墨水屏）
  final int einkRefreshInterval; // 闪屏间隔页数 1~10
  final String einkRefreshStyle; // black / white / whiteThenBlack
  final int sideMargin; // 纵向条漫左右留白百分比 0~30（每侧）
  final bool volumeKeys; // Android：音量键翻页
  final int autoReadingInterval; // 自动翻页秒数 1~20
  final int dimBrightness; // 阅读内遮罩亮度 20~100（100 = 不压暗）

  /// 存图默认保存目录；空串 = 没设，保存时走「另存为」对话框。
  /// 设置后存图直接写 `<目录>/<漫画标题>/<章名>_<页码3位>.<扩展名>`，
  /// 不再每次弹窗；右键菜单「另存为」永远保留弹窗路径。
  final String saveImageDir;

  ReaderSettings copyWith({
    ReaderViewMode? mode,
    bool? autoLayout,
    int? imagesPerPage,
    bool? singleImageOnFirstPage,
    bool? tapToTurnPages,
    bool? reverseTapToTurnPages,
    bool? pageAnimation,
    bool? doubleTapToZoom,
    QuickCollectImage? quickCollectImage,
    bool? longPressToZoom,
    bool? showPageNumber,
    double? scrollSpeed,
    int? preloadCount,
    bool? limitImageWidth,
    bool? cropWhiteBorders,
    bool? splitWideImages,
    bool? invertSplit,
    bool? einkRefresh,
    int? einkRefreshInterval,
    String? einkRefreshStyle,
    int? sideMargin,
    bool? volumeKeys,
    int? autoReadingInterval,
    int? dimBrightness,
    String? saveImageDir,
  }) => ReaderSettings(
    mode: mode ?? this.mode,
    autoLayout: autoLayout ?? this.autoLayout,
    imagesPerPage: imagesPerPage ?? this.imagesPerPage,
    singleImageOnFirstPage:
        singleImageOnFirstPage ?? this.singleImageOnFirstPage,
    tapToTurnPages: tapToTurnPages ?? this.tapToTurnPages,
    reverseTapToTurnPages: reverseTapToTurnPages ?? this.reverseTapToTurnPages,
    pageAnimation: pageAnimation ?? this.pageAnimation,
    doubleTapToZoom: doubleTapToZoom ?? this.doubleTapToZoom,
    quickCollectImage: quickCollectImage ?? this.quickCollectImage,
    longPressToZoom: longPressToZoom ?? this.longPressToZoom,
    showPageNumber: showPageNumber ?? this.showPageNumber,
    scrollSpeed: scrollSpeed ?? this.scrollSpeed,
    preloadCount: preloadCount ?? this.preloadCount,
    limitImageWidth: limitImageWidth ?? this.limitImageWidth,
    cropWhiteBorders: cropWhiteBorders ?? this.cropWhiteBorders,
    splitWideImages: splitWideImages ?? this.splitWideImages,
    invertSplit: invertSplit ?? this.invertSplit,
    einkRefresh: einkRefresh ?? this.einkRefresh,
    einkRefreshInterval: einkRefreshInterval ?? this.einkRefreshInterval,
    einkRefreshStyle: einkRefreshStyle ?? this.einkRefreshStyle,
    sideMargin: sideMargin ?? this.sideMargin,
    volumeKeys: volumeKeys ?? this.volumeKeys,
    autoReadingInterval: autoReadingInterval ?? this.autoReadingInterval,
    dimBrightness: dimBrightness ?? this.dimBrightness,
    saveImageDir: saveImageDir ?? this.saveImageDir,
  );

  /// 该模式下每屏实际图数：连续/瀑布恒为 1。
  int get effectiveImagesPerPage =>
      mode.isContinuous || mode.isWaterfall ? 1 : imagesPerPage.clamp(1, 5);

  Map<String, Object?> toJson() => <String, Object?>{
    'mode': mode.name,
    'autoLayout': autoLayout,
    'imagesPerPage': imagesPerPage,
    'singleImageOnFirstPage': singleImageOnFirstPage,
    'tapToTurnPages': tapToTurnPages,
    'reverseTapToTurnPages': reverseTapToTurnPages,
    'pageAnimation': pageAnimation,
    'doubleTapToZoom': doubleTapToZoom,
    'quickCollectImage': quickCollectImage.name,
    'longPressToZoom': longPressToZoom,
    'showPageNumber': showPageNumber,
    'scrollSpeed': scrollSpeed,
    'preloadCount': preloadCount,
    'limitImageWidth': limitImageWidth,
    'cropWhiteBorders': cropWhiteBorders,
    'splitWideImages': splitWideImages,
    'invertSplit': invertSplit,
    'einkRefresh': einkRefresh,
    'einkRefreshInterval': einkRefreshInterval,
    'einkRefreshStyle': einkRefreshStyle,
    'sideMargin': sideMargin,
    'volumeKeys': volumeKeys,
    'autoReadingInterval': autoReadingInterval,
    'dimBrightness': dimBrightness,
    'saveImageDir': saveImageDir,
  };

  static ReaderSettings fromJson(Map<String, Object?> json) {
    ReaderViewMode mode;
    try {
      mode = ReaderViewMode.values.byName(
        (json['mode'] as String?) ?? ReaderViewMode.waterfallTopToBottom.name,
      );
    } on ArgumentError {
      mode = ReaderViewMode.waterfallTopToBottom;
    }
    return ReaderSettings(
      mode: mode,
      autoLayout: _bool(json['autoLayout'], false),
      imagesPerPage: _int(json['imagesPerPage'], 1, 1, 5),
      singleImageOnFirstPage: _bool(json['singleImageOnFirstPage'], true),
      tapToTurnPages: _bool(json['tapToTurnPages'], true),
      reverseTapToTurnPages: _bool(json['reverseTapToTurnPages'], false),
      pageAnimation: _bool(json['pageAnimation'], true),
      doubleTapToZoom: _bool(json['doubleTapToZoom'], true),
      quickCollectImage: _enumByName(
        QuickCollectImage.values,
        json['quickCollectImage'],
        QuickCollectImage.off,
      ),
      longPressToZoom: _bool(json['longPressToZoom'], true),
      showPageNumber: _bool(json['showPageNumber'], true),
      scrollSpeed: _double(json['scrollSpeed'], 1.0, 0.5, 3),
      preloadCount: _int(json['preloadCount'], 3, 1, 16),
      limitImageWidth: _bool(json['limitImageWidth'], true),
      cropWhiteBorders: _bool(json['cropWhiteBorders'], false),
      splitWideImages: _bool(json['splitWideImages'], false),
      invertSplit: _bool(json['invertSplit'], false),
      einkRefresh: _bool(json['einkRefresh'], false),
      einkRefreshInterval: _int(json['einkRefreshInterval'], 3, 1, 10),
      einkRefreshStyle: _einkStyle(json['einkRefreshStyle']),
      sideMargin: _int(json['sideMargin'], 0, 0, 30),
      volumeKeys: _bool(json['volumeKeys'], true),
      autoReadingInterval: _int(json['autoReadingInterval'], 8, 1, 20),
      dimBrightness: _int(json['dimBrightness'], 100, 20, 100),
      saveImageDir: json['saveImageDir']?.toString() ?? '',
    );
  }

  String serialize() => jsonEncode(toJson());

  static ReaderSettings deserialize(String raw) {
    try {
      final decoded = jsonDecode(raw);
      if (decoded is Map<String, dynamic>) return fromJson(decoded);
    } on Object {
      // 坏数据回退默认值，不让设置把阅读器卡死。
    }
    return const ReaderSettings();
  }

  static String _einkStyle(Object? value) => switch (value) {
    'white' => 'white',
    'whiteThenBlack' => 'whiteThenBlack',
    _ => 'black',
  };

  /// 未知 / 缺字段一律回退 [fallback]，不认识旧版本写下的任意字符串。
  static T _enumByName<T extends Enum>(
    List<T> values,
    Object? raw,
    T fallback,
  ) {
    if (raw is String) {
      for (final value in values) {
        if (value.name == raw) return value;
      }
    }
    return fallback;
  }

  static bool _bool(Object? value, bool fallback) =>
      value is bool ? value : fallback;

  static int _int(Object? value, int fallback, int min, int max) {
    final v = value is num ? value.round() : fallback;
    return v.clamp(min, max);
  }

  static double _double(
    Object? value,
    double fallback,
    double min,
    double max,
  ) {
    final v = value is num ? value.toDouble() : fallback;
    return v.clamp(min, max);
  }
}

/// 设置读写端口：由集成层用 SettingsRepository 实现，测试可用内存实现。
abstract interface class ReaderSettingsStore {
  Future<ReaderSettings> load();
  Future<void> save(ReaderSettings settings);
}

/// 内存版（测试用）。
class MemoryReaderSettingsStore implements ReaderSettingsStore {
  MemoryReaderSettingsStore([this._settings = const ReaderSettings()]);

  ReaderSettings _settings;

  @override
  Future<ReaderSettings> load() async => _settings;

  @override
  Future<void> save(ReaderSettings settings) async => _settings = settings;
}
