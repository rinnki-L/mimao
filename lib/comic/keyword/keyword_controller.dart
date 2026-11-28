// 关键词屏蔽的会话控制器——把存储端口与列表页 / 设置页接起来。
//
// 不是全局单例：由 ComicModule 构造一个实例注入各页面；测试注入
// MemoryKeywordSettingsStore + 本控制器即可，不碰插件与文件。
// 纯匹配逻辑仍在 keyword_filter.dart，这里只做「读快照 → 通知重建」。

import 'dart:async';

import 'package:flutter/foundation.dart';

import 'keyword_filter.dart';
import 'keyword_settings_store.dart';

class ComicKeywordController extends ChangeNotifier {
  ComicKeywordController(this.store, {bool autoLoad = true})
    : _loaded = !autoLoad {
    if (autoLoad) unawaited(load());
  }

  final KeywordSettingsStore store;

  bool _loaded;
  bool get loaded => _loaded;

  List<KeywordRule> _rules = const <KeywordRule>[];
  List<KeywordRule> get rules => _rules;

  bool _filterPersonal = false;
  bool get filterPersonal => _filterPersonal;

  Future<void> load() async {
    final results = await Future.wait(<Future<Object>>[
      store.loadRules(),
      store.loadFilterPersonal(),
    ]);
    _rules = results[0] as List<KeywordRule>;
    _filterPersonal = results[1] as bool;
    _loaded = true;
    notifyListeners();
  }

  /// 当前列表用的过滤器。[personalList] 为 true 时只应用作用域为「全部列表」的规则。
  ComicKeywordFilter filterFor({required bool personalList}) =>
      ComicKeywordFilter.forScope(
        _rules,
        personalList: personalList && _filterPersonal,
      );

  Future<bool> upsert(KeywordRule rule, {KeywordRule? replacing}) async {
    final ok = await store.upsert(rule, replacing: replacing);
    if (ok) await load();
    return ok;
  }

  Future<void> remove(String keyword) async {
    await store.remove(keyword);
    await load();
  }

  Future<void> setFilterPersonal(bool value) async {
    await store.saveFilterPersonal(value);
    await load();
  }
}
