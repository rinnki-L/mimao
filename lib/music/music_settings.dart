/// 音乐模块的少量本地设置（听歌上报开关 + 歌词开关/显示模式 + 播放模式 +
/// 播放倍速）。
///
/// 与身份文件同款：JSON 落盘在应用支持目录、构造不碰 path_provider（工厂
/// [MusicFileSettings.openDefault] 才解析），读取失败回默认值，写盘失败只
/// 影响持久化、本次会话的开关仍然生效。测试注入内存 fake 即可，不碰插件。
library;

import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:mimao/music/lyric/lyric_models.dart';
import 'package:mimao/music/player/play_mode.dart';
import 'package:path_provider/path_provider.dart';

/// 播放倍速菜单档位（播放页菜单与设置落盘共用，避免两处漂移）。
const List<double> musicPlaybackSpeeds = <double>[
  0.5,
  0.75,
  1.0,
  1.25,
  1.5,
  2.0,
];

/// 播放倍速默认值（原速）；设置缺失/损坏时回这个值。
const double musicPlaybackSpeedDefault = 1.0;

/// 倍速文案：整数档显示 `1x` / `2x`，其余显示 `0.5x` / `1.25x`。
String formatPlaybackSpeed(double speed) =>
    speed == speed.roundToDouble() ? '${speed.round()}x' : '${speed}x';

/// 音乐本地设置读取/写入缝。
abstract interface class MusicSettings {
  /// 是否允许听歌上报（CSCC）。默认 true；[ensureLoaded] 之前返回内存值。
  bool get listenReportEnabled;

  /// 播放页是否显示歌词。默认 true；[ensureLoaded] 之前返回内存值。
  bool get lyricEnabled;

  /// 歌词显示模式（原文 / 原文+中翻 / 原文+音译）。默认原文。
  LyricMode get lyricMode;

  /// 播放模式（随机 / 单曲循环 / 列表循环）。默认列表循环。
  PlayMode get playMode;

  /// 播放倍速（见 [musicPlaybackSpeeds]）。默认 [musicPlaybackSpeedDefault]。
  double get playbackSpeed;

  /// 首次读盘（单次并发合并；失败吞掉回默认值）。
  Future<void> ensureLoaded();

  /// 写入听歌上报开关（先改内存，再尽力落盘）。
  Future<void> setListenReportEnabled(bool value);

  /// 写入歌词开关（先改内存，再尽力落盘）。
  Future<void> setLyricEnabled(bool value);

  /// 写入歌词显示模式（先改内存，再尽力落盘）。
  Future<void> setLyricMode(LyricMode mode);

  /// 写入播放模式（先改内存，再尽力落盘）。
  Future<void> setPlayMode(PlayMode mode);

  /// 写入播放倍速（先改内存，再尽力落盘）。
  Future<void> setPlaybackSpeed(double speed);
}

/// 合法的倍速值：不在档位表里的值回默认原速（防损坏设置/旧数据）。
double normalizePlaybackSpeed(Object? value) =>
    value is double && musicPlaybackSpeeds.contains(value)
    ? value
    : musicPlaybackSpeedDefault;

/// 惰性解析的生产设置：模块注册期不能碰 path_provider，首个读写再构造
/// [MusicFileSettings]；解析前的读取一律走默认值（与「默认开启」一致）。
class LazyMusicSettings implements MusicSettings {
  LazyMusicSettings(this._factory);

  /// 生产传 `MusicFileSettings.openDefault`；测试可传内存 fake。
  final Future<MusicSettings> Function() _factory;

  MusicSettings? _delegate;
  Future<MusicSettings>? _resolving;

  Future<MusicSettings> _resolve() async {
    final existing = _delegate;
    if (existing != null) return existing;
    final resolving = _resolving ??= _factory().then(
      (settings) => _delegate = settings,
    );
    try {
      return await resolving;
    } finally {
      _resolving = null;
    }
  }

  @override
  bool get listenReportEnabled => _delegate?.listenReportEnabled ?? true;

  @override
  bool get lyricEnabled => _delegate?.lyricEnabled ?? true;

  @override
  LyricMode get lyricMode => _delegate?.lyricMode ?? LyricMode.original;

  @override
  PlayMode get playMode => _delegate?.playMode ?? PlayMode.listLoop;

  @override
  double get playbackSpeed =>
      _delegate?.playbackSpeed ?? musicPlaybackSpeedDefault;

  @override
  Future<void> ensureLoaded() async => (await _resolve()).ensureLoaded();

  @override
  Future<void> setListenReportEnabled(bool value) async =>
      (await _resolve()).setListenReportEnabled(value);

  @override
  Future<void> setLyricEnabled(bool value) async =>
      (await _resolve()).setLyricEnabled(value);

  @override
  Future<void> setLyricMode(LyricMode mode) async =>
      (await _resolve()).setLyricMode(mode);

  @override
  Future<void> setPlayMode(PlayMode mode) async =>
      (await _resolve()).setPlayMode(mode);

  @override
  Future<void> setPlaybackSpeed(double speed) async =>
      (await _resolve()).setPlaybackSpeed(speed);
}

/// 生产实现：`<应用支持目录>/music_settings/settings.json`。
class MusicFileSettings implements MusicSettings {
  MusicFileSettings(this.directory);

  /// 默认位置；与音乐身份文件同根（应用支持目录）。
  static Future<MusicFileSettings> openDefault() async {
    final support = await getApplicationSupportDirectory();
    return MusicFileSettings(
      Directory('${support.path}${Platform.pathSeparator}music_settings'),
    );
  }

  final Directory directory;

  File get _file =>
      File('${directory.path}${Platform.pathSeparator}settings.json');

  bool _listenReportEnabled = true;
  bool _lyricEnabled = true;
  LyricMode _lyricMode = LyricMode.original;
  PlayMode _playMode = PlayMode.listLoop;
  double _playbackSpeed = musicPlaybackSpeedDefault;
  bool _loaded = false;
  Future<void>? _loading;

  @override
  bool get listenReportEnabled => _listenReportEnabled;

  @override
  bool get lyricEnabled => _lyricEnabled;

  @override
  LyricMode get lyricMode => _lyricMode;

  @override
  PlayMode get playMode => _playMode;

  @override
  double get playbackSpeed => _playbackSpeed;

  @override
  Future<void> ensureLoaded() {
    if (_loaded) return Future<void>.value();
    return _loading ??= _load();
  }

  Future<void> _load() async {
    try {
      if (await _file.exists()) {
        final decoded = jsonDecode(await _file.readAsString());
        if (decoded is Map) {
          final listenReport = decoded['listenReportEnabled'];
          if (listenReport is bool) _listenReportEnabled = listenReport;
          final lyricEnabled = decoded['lyricEnabled'];
          if (lyricEnabled is bool) _lyricEnabled = lyricEnabled;
          final lyricMode = decoded['lyricMode'];
          if (lyricMode is String) {
            // 未知/损坏的模式名回默认原文；枚举名与落盘字符串一一对应。
            for (final mode in LyricMode.values) {
              if (mode.name == lyricMode) {
                _lyricMode = mode;
                break;
              }
            }
          }
          final playMode = decoded['playMode'];
          if (playMode is String) {
            // 未知/损坏的模式名回默认列表循环。
            for (final mode in PlayMode.values) {
              if (mode.name == playMode) {
                _playMode = mode;
                break;
              }
            }
          }
          // 倍速只接受档位表里的值；JSON num 都读成 double，int 也接受。
          final speedValue = decoded['playbackSpeed'];
          _playbackSpeed = normalizePlaybackSpeed(
            speedValue is int ? speedValue.toDouble() : speedValue,
          );
        }
      }
    } on Object {
      // 设置文件损坏/不可读：回默认值，不影响模块启动。
    } finally {
      _loaded = true;
    }
  }

  @override
  Future<void> setListenReportEnabled(bool value) async {
    _listenReportEnabled = value;
    await _persist();
  }

  @override
  Future<void> setLyricEnabled(bool value) async {
    _lyricEnabled = value;
    await _persist();
  }

  @override
  Future<void> setLyricMode(LyricMode mode) async {
    _lyricMode = mode;
    await _persist();
  }

  @override
  Future<void> setPlayMode(PlayMode mode) async {
    _playMode = mode;
    await _persist();
  }

  @override
  Future<void> setPlaybackSpeed(double speed) async {
    _playbackSpeed = normalizePlaybackSpeed(speed);
    await _persist();
  }

  /// 整文件重写（五个键同级写入，任一 setter 都不会丢其它偏好）。
  Future<void> _persist() async {
    try {
      if (!await directory.exists()) {
        await directory.create(recursive: true);
      }
      const encoder = JsonEncoder.withIndent('  ');
      await _file.writeAsString(
        '${encoder.convert(<String, Object?>{'listenReportEnabled': _listenReportEnabled, 'lyricEnabled': _lyricEnabled, 'lyricMode': _lyricMode.name, 'playMode': _playMode.name, 'playbackSpeed': _playbackSpeed})}\n',
        flush: true,
      );
    } on Object {
      // 写盘失败不挡开关；下次启动回默认值。
    }
  }
}
