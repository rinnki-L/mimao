// 阅读设置序列化：新增字段（自动版式 / 条漫边距）能往返，坏数据回退默认。

import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/comic/reader/reader_settings.dart';

void main() {
  test('autoLayout / sideMargin 往返保留', () {
    const settings = ReaderSettings(
      autoLayout: true,
      sideMargin: 18,
      preloadCount: 5,
    );
    final restored = ReaderSettings.deserialize(settings.serialize());
    expect(restored.autoLayout, isTrue);
    expect(restored.sideMargin, 18);
    expect(restored.preloadCount, 5);
  });

  test('旧版设置没有 autoLayout 时按关闭处理', () {
    final restored = ReaderSettings.deserialize(
      '{"mode":"galleryLeftToRight"}',
    );
    expect(restored.autoLayout, isFalse);
    expect(restored.sideMargin, 0);
  });

  test('越界边距被钳制', () {
    final restored = ReaderSettings.deserialize('{"sideMargin":99}');
    expect(restored.sideMargin, 30);
  });

  test('quickCollectImage 三档往返保留', () {
    for (final option in QuickCollectImage.values) {
      final restored = ReaderSettings.deserialize(
        ReaderSettings(quickCollectImage: option).serialize(),
      );
      expect(restored.quickCollectImage, option);
    }
  });

  test('旧版设置缺 quickCollectImage 时按关闭处理', () {
    final restored = ReaderSettings.deserialize(
      '{"mode":"galleryLeftToRight","doubleTapToZoom":true}',
    );
    expect(restored.quickCollectImage, QuickCollectImage.off);
  });

  test('未知 quickCollectImage 名降级为关闭', () {
    final restored = ReaderSettings.deserialize(
      '{"quickCollectImage":"longPress"}',
    );
    expect(restored.quickCollectImage, QuickCollectImage.off);
  });

  test('saveImageDir 往返保留；缺字段按未设置处理', () {
    const settings = ReaderSettings(saveImageDir: 'D:/pics');
    final restored = ReaderSettings.deserialize(settings.serialize());
    expect(restored.saveImageDir, 'D:/pics');

    final legacy = ReaderSettings.deserialize('{"mode":"galleryLeftToRight"}');
    expect(legacy.saveImageDir, '');
  });
}
