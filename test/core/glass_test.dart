// 液态玻璃面板/门面冒烟测试：tint 取色、AlertDialog 透明化、玻璃底存在。
// 视觉观感走 mimao-dev /shot 真机验收，这里只锁机制不锁像素。
// ignore_for_file: deprecated_member_use — Flutter 3.50 弃用整个 material.dart（仓库约定）。
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/core/glass.dart';
import 'package:mimao/core/theme.dart';

Widget _host(Widget child, Brightness brightness) => MaterialApp(
  theme: buildMimaoTheme(
    seedColor: const Color(0xFF6750A4),
    brightness: brightness,
  ),
  home: Scaffold(body: Center(child: child)),
);

void main() {
  testWidgets('浅色 tint = surfaceContainer @ tintAlpha，模糊层存在', (tester) async {
    await tester.pumpWidget(
      _host(
        const MimaoGlassPanel(child: SizedBox(width: 80, height: 40)),
        Brightness.light,
      ),
    );
    final context = tester.element(find.byType(MimaoGlassPanel));
    final scheme = Theme.of(context).colorScheme;
    final tint = tester.widget<ColoredBox>(
      find
          .descendant(
            of: find.byType(MimaoGlassPanel),
            matching: find.byType(ColoredBox),
          )
          .first,
    );
    expect(
      tint.color,
      scheme.surfaceContainer.withValues(alpha: MimaoGlass.tintAlpha),
    );
    expect(find.byType(BackdropFilter), findsOneWidget);
  });

  testWidgets('深色 tint 换 surfaceLow', (tester) async {
    await tester.pumpWidget(
      _host(
        const MimaoGlassPanel(child: SizedBox(width: 80, height: 40)),
        Brightness.dark,
      ),
    );
    final context = tester.element(find.byType(MimaoGlassPanel));
    final scheme = Theme.of(context).colorScheme;
    final tint = tester.widget<ColoredBox>(
      find
          .descendant(
            of: find.byType(MimaoGlassPanel),
            matching: find.byType(ColoredBox),
          )
          .first,
    );
    expect(
      tint.color,
      scheme.surfaceContainerLow.withValues(alpha: MimaoGlass.tintAlpha),
    );
  });

  testWidgets('tintOverride 直接作为 tint（小说每书派生色通路）', (tester) async {
    const override = Color(0x66ABCDEF);
    await tester.pumpWidget(
      _host(
        MimaoGlassPanel(
          tintOverride: override,
          child: const SizedBox(width: 80),
        ),
        Brightness.light,
      ),
    );
    final tint = tester.widget<ColoredBox>(
      find
          .descendant(
            of: find.byType(MimaoGlassPanel),
            matching: find.byType(ColoredBox),
          )
          .first,
    );
    expect(tint.color, override);
  });

  testWidgets('showMimaoDialog 让 AlertDialog 背景透明', (tester) async {
    await tester.pumpWidget(
      _host(
        Builder(
          builder: (context) => TextButton(
            onPressed: () => showMimaoDialog<void>(
              context: context,
              builder: (_) => const AlertDialog(title: Text('玻璃对话框')),
            ),
            child: const Text('打开'),
          ),
        ),
        Brightness.light,
      ),
    );
    await tester.tap(find.text('打开'));
    await tester.pumpAndSettle();
    final material = tester.widget<Material>(
      find
          .descendant(
            of: find.byType(AlertDialog),
            matching: find.byType(Material),
          )
          .first,
    );
    expect(material.color, Colors.transparent);
    expect(find.byType(MimaoGlassPanel), findsOneWidget);
  });

  testWidgets('mimaoGlassSnackBar 背景透明、玻璃底贴 snackbar 边界', (tester) async {
    await tester.pumpWidget(
      _host(
        Builder(
          builder: (context) => TextButton(
            onPressed: () => ScaffoldMessenger.of(
              context,
            ).showSnackBar(mimaoGlassSnackBar(content: const Text('已加入收藏'))),
            child: const Text('弹'),
          ),
        ),
        Brightness.light,
      ),
    );
    await tester.tap(find.text('弹'));
    await tester.pumpAndSettle();
    final snackBar = tester.widget<SnackBar>(find.byType(SnackBar));
    expect(snackBar.backgroundColor, Colors.transparent);
    expect(snackBar.padding, EdgeInsets.zero);
    expect(find.byType(MimaoGlassPanel), findsOneWidget);
  });

  testWidgets('snackBarTheme 文字/动作色接 onSurface / primary（玻璃底可读）', (
    tester,
  ) async {
    await tester.pumpWidget(_host(const SizedBox.shrink(), Brightness.light));
    final context = tester.element(find.byType(Scaffold));
    final theme = Theme.of(context);
    final style = theme.snackBarTheme.contentTextStyle;
    expect(style?.color, theme.colorScheme.onSurface);
    expect(style?.fontFamily, MimaoFonts.family);
    expect(style?.fontWeight, MimaoFonts.regular);
    expect(theme.snackBarTheme.actionTextColor, theme.colorScheme.primary);
  });
}
