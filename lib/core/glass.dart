// 液态玻璃共享面板与门面（2026-11-29 由 doc/demos/liquid-glass-demo 选型定稿）。
// token 在 lib/core/theme.dart 的 MimaoGlass；这里只消费 token 与 ColorScheme——
// 页面不许自建 BackdropFilter 链，玻璃观感全库只有这一套（AGENTS.md「UI：一套 token」）。
// ignore_for_file: deprecated_member_use — Flutter 3.50 弃用整个 material.dart，
// 与 lib/core/theme.dart 同款说明：上游镜像全部用它，保持类型一致。
import 'dart:ui' show ImageFilter;

import 'package:flutter/material.dart';

import 'theme.dart';

/// 描边画在哪一侧。通栏浮层贴着屏幕边，只有朝媒体的一侧才有「玻璃边缘」可言。
enum MimaoGlassBorder {
  /// 四边全环 + 顶部内高光（浮动面板、抽屉、对话框、底板）。
  all,

  /// 只画下边缘：通栏顶栏，媒体在玻璃下方。
  mediaBottom,

  /// 只画上边缘（含顶部内高光）：通栏底栏，媒体在玻璃上方。
  mediaTop,
}

/// 液态玻璃面板：背景模糊 + 饱和度增益 + 半透明 tint + 1px 渐变描边 + 顶部内高光。
///
/// tint 默认运行时从 [ColorScheme] 取（浅色 surfaceContainer / 深色 surfaceLow），
/// [tintOverride] 只给「覆盖在自绘画布上」的既有例外场景用（小说阅读器的每书
/// 背景派生色），普通页面不要传。
class MimaoGlassPanel extends StatelessWidget {
  const MimaoGlassPanel({
    super.key,
    required this.child,
    this.radius,
    this.border = MimaoGlassBorder.all,
    this.padding,
    this.tintOverride,
  });

  final Widget child;

  /// 圆角沿用 MimaoRadii 阶梯（sm/md/lg/xl），通栏条传 [BorderRadius.zero]；
  /// 缺省 MimaoShapes.md（字段不能 const 默认，build 里兜底）。
  final BorderRadius? radius;

  final MimaoGlassBorder border;
  final EdgeInsetsGeometry? padding;

  /// 覆盖 tint 颜色（应为「基色 + MimaoGlass.tintAlpha」的成品色）。
  final Color? tintOverride;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final dark = scheme.brightness == Brightness.dark;
    final effectiveRadius = radius ?? MimaoShapes.md;
    final tint =
        tintOverride ??
        (dark ? scheme.surfaceContainerLow : scheme.surfaceContainer)
            .withValues(alpha: MimaoGlass.tintAlpha);
    return DecoratedBox(
      // 阴影画在裁剪外——放进 ClipRRect 会被吃掉。
      decoration: BoxDecoration(
        borderRadius: effectiveRadius,
        boxShadow: [
          BoxShadow(
            color: scheme.shadow.withValues(
              alpha: dark
                  ? MimaoGlass.shadowAlphaDark
                  : MimaoGlass.shadowAlphaLight,
            ),
            offset: const Offset(0, 12),
            blurRadius: 40,
          ),
        ],
      ),
      child: Stack(
        children: [
          ClipRRect(
            borderRadius: effectiveRadius,
            child: BackdropFilter(
              // 纯 blur。MimaoGlass.saturation（增饱和）暂缺 dart:ui 的
              // colorFilter 工厂，引擎支持后在此接 ImageFilter.compose。
              filter: ImageFilter.blur(
                sigmaX: MimaoGlass.blurSigma,
                sigmaY: MimaoGlass.blurSigma,
              ),
              // tint 必须由 Material 承担：ListTile/InkWell 的墨水效应画在
              // 最近的 Material 祖先上，中间隔一层 ColoredBox 会让水波纹
              // 与 ListTile 背景不可见（player_ui_test 抓到的框架断言）。
              child: Material(
                color: tint,
                shape: RoundedRectangleBorder(borderRadius: effectiveRadius),
                clipBehavior: Clip.antiAlias,
                child: Padding(
                  padding: padding ?? EdgeInsets.zero,
                  child: child,
                ),
              ),
            ),
          ),
          Positioned.fill(
            child: IgnorePointer(
              child: CustomPaint(
                painter: _GlassEdgePainter(
                  radius: effectiveRadius,
                  border: border,
                  edgeAlpha: dark
                      ? MimaoGlass.edgeAlphaDark
                      : MimaoGlass.edgeAlphaLight,
                  topAlpha: dark
                      ? MimaoGlass.topAlphaDark
                      : MimaoGlass.topAlphaLight,
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

/// 描边环 + 顶部内高光，画在裁剪层之上（不参与命中测试）。
class _GlassEdgePainter extends CustomPainter {
  _GlassEdgePainter({
    required this.radius,
    required this.border,
    required this.edgeAlpha,
    required this.topAlpha,
  });

  final BorderRadius radius;
  final MimaoGlassBorder border;
  final double edgeAlpha;
  final double topAlpha;

  @override
  void paint(Canvas canvas, Size size) {
    if (size.isEmpty) return;
    final rect = Offset.zero & size;
    final gradient = LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      // 左上最亮 → 中段几乎消失 → 右下微亮，苹果玻璃的「聚光边」。
      stops: const [0.0, 0.34, 0.56, 1.0],
      colors: [
        Colors.white.withValues(alpha: edgeAlpha),
        Colors.white.withValues(alpha: edgeAlpha * 0.25),
        Colors.white.withValues(alpha: edgeAlpha * 0.08),
        Colors.white.withValues(alpha: edgeAlpha * 0.5),
      ],
    );
    final ring = Paint()
      ..shader = gradient.createShader(rect)
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1;
    switch (border) {
      case MimaoGlassBorder.all:
        canvas.drawRRect(radius.toRRect(rect.deflate(0.5)), ring);
        _drawLine(canvas, rect.top + 0.5, topAlpha, size);
      case MimaoGlassBorder.mediaBottom:
        _drawLine(canvas, rect.bottom - 0.5, edgeAlpha * 0.5, size);
      case MimaoGlassBorder.mediaTop:
        _drawLine(canvas, rect.top + 0.5, edgeAlpha, size);
    }
  }

  void _drawLine(Canvas canvas, double y, double alpha, Size size) {
    canvas.drawLine(
      Offset(0, y),
      Offset(size.width, y),
      Paint()..color = Colors.white.withValues(alpha: alpha),
    );
  }

  @override
  bool shouldRepaint(_GlassEdgePainter oldDelegate) =>
      oldDelegate.radius != radius ||
      oldDelegate.border != border ||
      oldDelegate.edgeAlpha != edgeAlpha ||
      oldDelegate.topAlpha != topAlpha;
}

/// 对话框玻璃门面：与 SDK [showDialog] 同参，builder 结果包进 r28 玻璃面板，
/// 并把 dialogTheme 背景压成透明——AlertDialog 的 Material 不再挡在玻璃前面。
/// 迁移即改名，调用点结构不动；builder 里自绘背景的组件迁移时去掉自家背景色。
///
/// 结构必须是 Dialog(透明宿主) → 玻璃面板 → AlertDialog：DialogRoute 的 page
/// 拿到的是全屏 tight 约束，玻璃面板直接当 page 会撑满整屏把整个页面霜化；
/// 套一层 Dialog 后面板贴住 AlertDialog 的实际内容尺寸。
Future<T?> showMimaoDialog<T>({
  required BuildContext context,
  required WidgetBuilder builder,
  bool barrierDismissible = true,
  Color? barrierColor,
  String? barrierLabel,
  bool useSafeArea = true,
  RouteSettings? routeSettings,
  Offset? anchorPoint,
  TraversalEdgeBehavior? traversalEdgeBehavior,
}) {
  return showDialog<T>(
    context: context,
    barrierDismissible: barrierDismissible,
    barrierColor: barrierColor,
    barrierLabel: barrierLabel,
    useSafeArea: useSafeArea,
    routeSettings: routeSettings,
    anchorPoint: anchorPoint,
    traversalEdgeBehavior: traversalEdgeBehavior,
    builder: (context) => Dialog(
      backgroundColor: Colors.transparent,
      elevation: 0,
      child: MimaoGlassPanel(
        radius: MimaoShapes.xl,
        child: Builder(
          builder: (context) => Theme(
            data: Theme.of(context).copyWith(
              dialogTheme: Theme.of(
                context,
              ).dialogTheme.copyWith(backgroundColor: Colors.transparent),
            ),
            child: Builder(builder: builder),
          ),
        ),
      ),
    ),
  );
}

/// 底部面板玻璃门面：与 SDK [showModalBottomSheet] 同参，背景强制透明，
/// builder 结果包进顶部 r28 的玻璃面板。
Future<T?> showMimaoModalSheet<T>({
  required BuildContext context,
  required WidgetBuilder builder,
  bool isScrollControlled = false,
  bool isDismissible = true,
  bool enableDrag = true,
  bool? showDragHandle,
  bool useSafeArea = true,
  BoxConstraints? constraints,
  Color? barrierColor,
  String? barrierLabel,
  RouteSettings? routeSettings,
  Offset? anchorPoint,
}) {
  return showModalBottomSheet<T>(
    context: context,
    builder: (context) => MimaoGlassPanel(
      radius: const BorderRadius.vertical(top: Radius.circular(MimaoRadii.xl)),
      child: Builder(builder: builder),
    ),
    backgroundColor: Colors.transparent,
    isScrollControlled: isScrollControlled,
    isDismissible: isDismissible,
    enableDrag: enableDrag,
    showDragHandle: showDragHandle,
    useSafeArea: useSafeArea,
    constraints: constraints,
    barrierColor: barrierColor,
    barrierLabel: barrierLabel,
    routeSettings: routeSettings,
    anchorPoint: anchorPoint,
  );
}

/// 玻璃 snackbar 门面：与 [SnackBar] 常用参数同形。背景透明 + r14 玻璃底，
/// 文字/动作色由 theme.dart 的 snackBarTheme（onSurface / primary）统一接管。
/// [tintOverride] 给有语义色的变体（如失败提示的 errorContainer 底），普通
/// 成功/中性提示不要传。
SnackBar mimaoGlassSnackBar({
  required Widget content,
  SnackBarAction? action,
  SnackBarBehavior? behavior = SnackBarBehavior.floating,
  Duration? duration,
  EdgeInsetsGeometry? margin,
  double? width,
  Color? tintOverride,
}) {
  return SnackBar(
    content: MimaoGlassPanel(
      radius: MimaoShapes.md,
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 14),
      tintOverride: tintOverride,
      child: content,
    ),
    action: action,
    behavior: behavior,
    duration: duration ?? const Duration(seconds: 4),
    backgroundColor: Colors.transparent,
    elevation: 0,
    // 去掉 SnackBar 自带的 content 内边距，玻璃底直接贴到 snackbar 边界，
    // 文字与玻璃边的间距由面板自己的 padding 提供。
    padding: EdgeInsets.zero,
    margin: margin,
    width: width,
  );
}
