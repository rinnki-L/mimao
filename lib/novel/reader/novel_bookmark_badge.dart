// 书签角标：这一页有书签时，在页顶画一枚书签形角标（对照 legado
// `ReaderBookmarkBadge`）。纯函数放这里，页面只负责摆进 Stack。
//
// 滚动模式不显示：上游同样在 isScroll 时返回 null——滚动没有「页」，
// 角标钉在哪一段上都会跟着滚动跑，没有锚定的意义。

import 'dart:math' as math;
import 'dart:ui' show Offset, Size;

/// 角标锚点（对照 legado `ReaderBookmarkBadgePosition`）。
///
/// - [topStart] / [topEnd]：正文区左上/右上的两个角（贴页眉下边）；
/// - [custom]：从正文区左上角按设置里的 dp 偏移自由摆放，绘制时夹取在
///   页面范围内，越界不会把角标裁掉。
enum NovelBookmarkBadgePosition {
  topStart('topStart'),
  topEnd('topEnd'),
  custom('custom');

  const NovelBookmarkBadgePosition(this.key);

  /// 存进设置 JSON 的键；与上游的 preferenceValue 同名。
  final String key;

  String get label => switch (this) {
    NovelBookmarkBadgePosition.topStart => '左上',
    NovelBookmarkBadgePosition.topEnd => '右上',
    NovelBookmarkBadgePosition.custom => '自定义',
  };

  /// 旧配置里没有这个键、或值被改坏时回落到历史位置（右上）。
  static NovelBookmarkBadgePosition fromKey(String? value) =>
      NovelBookmarkBadgePosition.values.firstWhere(
        (position) => position.key == value,
        orElse: () => NovelBookmarkBadgePosition.topEnd,
      );
}

/// 角标与正文区左右边界的留白（对照上游 `GAP_DP = 6`）。
const double novelBookmarkBadgeGap = 6;

/// 角标在正文区里的左上角坐标（正文区原点 = 左上角）。
///
/// 上游 c6625f58 的语义：
/// - topStart：`(gap, 0)`；topEnd：`(宽 - gap - 角标宽, 0)`；
/// - custom：`(offsetX, offsetY)`，但**夹取在页面范围内**——自定义可以
///   越过内边距，不能跑到页面外被裁掉。
Offset novelBookmarkBadgeOffset({
  required NovelBookmarkBadgePosition position,
  required Size pageSize,
  required Size badgeSize,
  required int offsetXDp,
  required int offsetYDp,
  double gap = novelBookmarkBadgeGap,
}) {
  double clampX(double value) =>
      value.clamp(0.0, math.max(0.0, pageSize.width - badgeSize.width));
  double clampY(double value) =>
      value.clamp(0.0, math.max(0.0, pageSize.height - badgeSize.height));
  switch (position) {
    case NovelBookmarkBadgePosition.topStart:
      return Offset(clampX(gap), 0);
    case NovelBookmarkBadgePosition.topEnd:
      return Offset(clampX(pageSize.width - gap - badgeSize.width), 0);
    case NovelBookmarkBadgePosition.custom:
      return Offset(clampX(offsetXDp.toDouble()), clampY(offsetYDp.toDouble()));
  }
}

/// 这一页是否含有书签锚点：书签挂在 `(段落, 段内偏移)` 上，
/// 页由切片（段落 + 子串范围）组成，切片区间盖住锚点即在页上。
///
/// 偏移为 null（整段书签）按「段落在页上即命中」处理。
bool novelPageHasBookmark({
  required List<({int paragraph, int start, int end})> slices,
  required Iterable<({int paragraph, int? offset})> bookmarks,
}) {
  for (final bookmark in bookmarks) {
    for (final slice in slices) {
      if (slice.paragraph != bookmark.paragraph) continue;
      final offset = bookmark.offset;
      if (offset == null || (offset >= slice.start && offset < slice.end)) {
        return true;
      }
    }
  }
  return false;
}
