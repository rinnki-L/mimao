// 阅读器存图命名纯逻辑测试：清洗、章节/页码命名、目录分层。

import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/comic/reader/reader_save_image.dart';

void main() {
  group('sanitizeReaderFileName', () {
    test('Windows 保留字符与控制符换下划线，去结尾点与空格', () {
      expect(sanitizeReaderFileName('第1话: 下?* | "x"'), '第1话_ 下__ _ _x_');
      expect(sanitizeReaderFileName('标题. '), '标题');
      expect(sanitizeReaderFileName('a\x01b'), 'a_b');
    });

    test('全空退回空串（由命名函数兜底，不在这里改名）', () {
      expect(sanitizeReaderFileName('   '), '');
    });
  });

  group('readerSaveImageFileName', () {
    test('章名 + 页码 3 位补零 + 原扩展名', () {
      expect(
        readerSaveImageFileName(
          chapterTitle: '第3话 银河',
          page: 7,
          extension: '.jpg',
        ),
        '第3话 银河_007.jpg',
      );
      expect(
        readerSaveImageFileName(
          chapterTitle: '第12话',
          page: 128,
          extension: 'png',
        ),
        '第12话_128.png',
      );
    });

    test('不安全章名先清洗；空章名退回 chapter', () {
      expect(
        readerSaveImageFileName(
          chapterTitle: '终章/最终话',
          page: 1,
          extension: '.webp',
        ),
        '终章_最终话_001.webp',
      );
      expect(
        readerSaveImageFileName(chapterTitle: '  ', page: 2, extension: '.jpg'),
        'chapter_002.jpg',
      );
      expect(
        readerSaveImageFileName(chapterTitle: '', page: 0, extension: ''),
        'chapter_000.jpg',
      );
    });

    test('页码补零保证字典序即阅读顺序', () {
      final names = <String>[
        for (var page = 1; page <= 12; page++)
          readerSaveImageFileName(
            chapterTitle: '第1话',
            page: page,
            extension: '.jpg',
          ),
      ];
      final sorted = List<String>.from(names)..sort();
      expect(sorted, names);
    });
  });

  group('readerSaveImagePathSegments', () {
    test('saveDir / 漫画标题 / 文件名 三段，标题清洗', () {
      expect(
        readerSaveImagePathSegments(
          saveDir: 'D:/pics',
          comicTitle: '星舟: 银河漫游',
          fileName: '第1话_001.jpg',
        ),
        <String>['D:/pics', '星舟_ 银河漫游', '第1话_001.jpg'],
      );
    });

    test('漫画标题清洗后为空时退回 comic，不产生空段', () {
      expect(
        readerSaveImagePathSegments(
          saveDir: 'D:/pics',
          comicTitle: ' . ',
          fileName: 'a.jpg',
        ),
        <String>['D:/pics', 'comic', 'a.jpg'],
      );
    });
  });
}
