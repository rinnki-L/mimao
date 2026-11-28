// ignore_for_file: deprecated_member_use — 见同目录 playback_engine.dart 说明。
/// 播放倍速选择菜单：从倍速按钮上方（空间不足时下方）弹出，列出全部档位，
/// 当前档位打勾高亮。点选返回倍速值，点遮罩/返回键返回 null。
///
/// 与播放模式卡片同款用 [showGeneralDialog] 挂根 Overlay，不受宿主裁剪；
/// 动画有限，widget 测试 `pumpAndSettle` 可收敛。样式只取 ColorScheme 角色
/// 与 [MimaoShapes]，不引入第二套美术。
library;

import 'package:flutter/material.dart';
import 'package:mimao/core/theme.dart';
import 'package:mimao/music/music_settings.dart';

const double _cardWidth = 144;
const double _rowHeight = 48;
const double _cardPadding = 8;

/// 在 [anchor]（倍速按钮的顶部中点，全局坐标）附近弹出倍速菜单。
/// 上方空间不足时落到下方；矮窗下再夹回屏幕内，避免溢出。
Future<double?> showMusicSpeedMenu(
  BuildContext context,
  Offset anchor,
  double current,
) {
  const speeds = musicPlaybackSpeeds;
  final cardHeight = _cardPadding * 2 + _rowHeight * speeds.length;
  final screen = MediaQuery.sizeOf(context);
  final topInset = MediaQuery.paddingOf(context).top;
  // 水平方向以按钮中心对齐并夹紧在屏幕内（按钮贴近右边）。
  final left = (anchor.dx - _cardWidth / 2).clamp(
    8.0,
    screen.width - _cardWidth - 8.0,
  );
  var top = anchor.dy - cardHeight - 8;
  if (top < topInset + 8) top = anchor.dy + 44;
  if (top + cardHeight > screen.height - 8) {
    top = (screen.height - cardHeight - 8).clamp(topInset + 8, top);
  }

  return showGeneralDialog<double>(
    context: context,
    barrierDismissible: true,
    barrierLabel: '关闭播放倍速选择',
    barrierColor: Theme.of(context).colorScheme.scrim.withValues(alpha: 0.16),
    transitionDuration: const Duration(milliseconds: 120),
    pageBuilder: (dialogContext, animation, secondaryAnimation) {
      final colorScheme = Theme.of(dialogContext).colorScheme;
      final textTheme = Theme.of(dialogContext).textTheme;
      return Stack(
        children: <Widget>[
          Positioned(
            left: left,
            top: top,
            child: Material(
              key: const Key('music-speed-menu'),
              elevation: 8,
              color: colorScheme.surfaceContainerHigh,
              borderRadius: MimaoShapes.md,
              clipBehavior: Clip.antiAlias,
              child: SizedBox(
                width: _cardWidth,
                child: Padding(
                  padding: const EdgeInsets.symmetric(vertical: _cardPadding),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: <Widget>[
                      for (final speed in speeds)
                        _SpeedOption(
                          speed: speed,
                          selected: speed == current,
                          textTheme: textTheme,
                          colorScheme: colorScheme,
                          onTap: () => Navigator.of(dialogContext).pop(speed),
                        ),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ],
      );
    },
    transitionBuilder: (dialogContext, animation, secondaryAnimation, child) =>
        FadeTransition(
          opacity: CurvedAnimation(
            parent: animation,
            curve: Curves.easeOutCubic,
          ),
          child: child,
        ),
  );
}

class _SpeedOption extends StatelessWidget {
  const _SpeedOption({
    required this.speed,
    required this.selected,
    required this.textTheme,
    required this.colorScheme,
    required this.onTap,
  });

  final double speed;
  final bool selected;
  final TextTheme textTheme;
  final ColorScheme colorScheme;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final label = formatPlaybackSpeed(speed);
    return InkWell(
      key: Key('music-speed-option-$label'),
      onTap: onTap,
      child: SizedBox(
        height: _rowHeight,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 16),
          child: Row(
            children: <Widget>[
              if (selected)
                Icon(Icons.check, size: 20, color: colorScheme.primary)
              else
                const SizedBox(width: 20),
              const SizedBox(width: 12),
              Text(
                label,
                style: textTheme.bodyMedium?.copyWith(
                  color: selected ? colorScheme.primary : colorScheme.onSurface,
                  fontWeight: selected ? FontWeight.w700 : FontWeight.w400,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
