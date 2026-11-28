/// 书源级变量表：legado `source.put`/`source.get`（JS 里的 `java.put` /
/// `java.get`）跨请求持久化的唯一事实源。
///
/// 上游把变量挂在 `BookSource.temporaryVariable` 上，同一个源在 search →
/// detail → toc 阶段共用一张表；本类按 `sourceKey` 隔离，生命周期跟
/// [LegadoNovelEngine] 实例走（不落库、不跨进程）。每张表是一个普通 map，
/// 写同值幂等，便于 JS 网络重放时安全重做。
library;

/// 按书源隔离的变量表。
class NovelSourceVariables {
  final Map<String, Map<String, String>> _bySource =
      <String, Map<String, String>>{};

  /// 读取某源的变量；不存在返回空串（对齐 legado `get` 的行为）。
  String get(String sourceKey, String key) => _bySource[sourceKey]?[key] ?? '';

  /// 写入某源的变量。写同值是幂等的。
  void put(String sourceKey, String key, String value) {
    if (sourceKey.isEmpty || key.isEmpty) return;
    (_bySource[sourceKey] ??= <String, String>{})[key] = value;
  }

  /// 取某源当前变量的快照（拷贝，调用方改它不影响持久表）。
  ///
  /// 每次 `evaluate` 开头用快照作为重放基准：重放期间 `java.put` 同值幂等，
  /// `java.get` 读到的仍是本次调用开始时的值，不会被上一次重放的写入扰动。
  Map<String, String> snapshot(String sourceKey) => Map<String, String>.from(
    _bySource[sourceKey] ?? const <String, String>{},
  );

  /// 清空某源的全部变量（换源/重置调试会话时用）。
  void clear(String sourceKey) => _bySource.remove(sourceKey);

  /// 清空所有源的变量。
  void clearAll() => _bySource.clear();
}
