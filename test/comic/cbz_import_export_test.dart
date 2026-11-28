// CBZ 导入/导回测试：档案检查（结构识别/自然排序/封面/ComicInfo）、导入落盘、
// 导出打包、导入→导出→再导入闭环。全部走内存 db + 系统临时目录 + 内存闸门，
// 不碰 file_picker。
//
// ignore_for_file: deprecated_member_use

import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:archive/archive.dart';
import 'package:drift/native.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mimao/comic/cbz/cbz_archive.dart';
import 'package:mimao/comic/cbz/cbz_export_service.dart';
import 'package:mimao/comic/cbz/cbz_file_gate.dart';
import 'package:mimao/comic/cbz/cbz_import_service.dart';
import 'package:mimao/comic/comic_db.dart';
import 'package:mimao/comic/data/comic_models.dart';
import 'package:mimao/comic/local_comic_content.dart';
import 'package:mimao/comic/local_comic_manifest.dart';
import 'package:mimao/comic/local_comic_service.dart';
import 'package:mimao/core/db.dart';
import 'package:mimao/core/library.dart';

// ── 测试工具 ─────────────────────────────────────────────────────────────

Uint8List _bytes(String tag) =>
    Uint8List.fromList(<int>[tag.codeUnitAt(0) ^ 0x3f, 1, 2]);

/// 内存造 zip：entryName → bytes。
Uint8List _zip(Map<String, Uint8List> entries) {
  final archive = Archive();
  entries.forEach((name, bytes) {
    archive.add(ArchiveFile.bytes(name, bytes));
  });
  return Uint8List.fromList(ZipEncoder().encode(archive));
}

Uint8List _comicInfoXml({String series = '', String summary = ''}) =>
    Uint8List.fromList(
      utf8.encode(
        '<ComicInfo><Series>$series</Series><Summary>$summary</Summary>'
        '</ComicInfo>',
      ),
    );

/// 内存 CBZ 文件闸门：pick 返回预设文件，save 只记录。
class MemoryCbzGate implements ComicCbzFileGate {
  MemoryCbzGate([List<CbzPickedFile>? files]) : _files = files ?? const [];

  final List<CbzPickedFile> _files;
  final List<(String, Uint8List)> saved = <(String, Uint8List)>[];

  @override
  Future<List<CbzPickedFile>> pick({String dialogTitle = '选择 CBZ 文件'}) async =>
      _files;

  @override
  Future<String?> save(
    String suggestedName,
    Uint8List bytes, {
    String dialogTitle = '导出 CBZ',
  }) async {
    saved.add((suggestedName, bytes));
    return '/fake-out/$suggestedName';
  }
}

class _Env {
  _Env(this.dir)
    : appDb = AppDb.forTesting(NativeDatabase.memory()),
      comicDb = ComicDb.forTesting(NativeDatabase.memory()) {
    local = ComicLocalService(comicDb, LibraryRepository(appDb));
    content = ComicLocalContent(local);
  }

  final Directory dir;
  final AppDb appDb;
  final ComicDb comicDb;
  late final ComicLocalService local;
  late final ComicLocalContent content;

  Directory get root => Directory('${dir.path}${Platform.pathSeparator}dl');

  Future<ComicCbzImportService> importService([
    List<CbzPickedFile>? files,
  ]) async {
    await root.create(recursive: true);
    return ComicCbzImportService(
      local: local,
      rootDirectory: () async => root,
      gate: MemoryCbzGate(files),
    );
  }

  ComicCbzExportService exportService([MemoryCbzGate? gate]) =>
      ComicCbzExportService(
        localContent: content,
        gate: gate ?? MemoryCbzGate(),
      );

  Future<void> close() async {
    await appDb.close();
    await comicDb.close();
  }
}

List<String> _fileNames(Directory dir) =>
    dir
        .listSync()
        .map((entity) => entity.path.split(Platform.pathSeparator).last)
        .toList()
      ..sort();

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;

  setUp(() async {
    dir = await Directory.systemTemp.createTemp('mimao-cbz-');
  });
  tearDown(() async {
    if (await dir.exists()) await dir.delete(recursive: true);
  });

  group('inspectCbzArchive 结构识别', () {
    test('全平铺：整个 zip 是一章，页按自然序（2 在 10 前）', () {
      final bytes = _zip(<String, Uint8List>{
        '10.jpg': _bytes('a'),
        '2.jpg': _bytes('b'),
        '1.jpg': _bytes('c'),
      });
      final inspection = inspectCbzArchive(bytes, fallbackTitle: '平铺漫画');
      expect(inspection.chapters, hasLength(1));
      expect(inspection.chapters.single.title, '平铺漫画');
      expect(
        inspection.chapters.single.pages.map((page) => page.entryName),
        <String>['1.jpg', '2.jpg', '10.jpg'],
      );
      expect(inspection.pageCount, 3);
    });

    test('子目录：每个顶层目录一章，目录名自然排序', () {
      final bytes = _zip(<String, Uint8List>{
        '第02话/a.jpg': _bytes('a'),
        '第10话/a.jpg': _bytes('b'),
        '第02话/b.jpg': _bytes('c'),
        '第1话/x.jpg': _bytes('d'),
      });
      final inspection = inspectCbzArchive(bytes);
      expect(inspection.chapters.map((chapter) => chapter.title), <String>[
        '第1话',
        '第02话',
        '第10话',
      ]);
      expect(inspection.chapters[1].pages, hasLength(2));
      expect(inspection.pageCount, 4);
    });

    test('ComicInfo.xml 不算页且能读出 series；cover.* 只作封面候选', () {
      final bytes = _zip(<String, Uint8List>{
        'ComicInfo.xml': _comicInfoXml(series: '星空系列', summary: '测试简介'),
        'cover.png': _bytes('c'),
        '卷1/1.jpg': _bytes('a'),
        '卷1/2.jpg': _bytes('b'),
      });
      final inspection = inspectCbzArchive(bytes, fallbackTitle: '文件名');
      expect(inspection.chapters, hasLength(1));
      expect(inspection.chapters.single.pages, hasLength(2)); // cover 不算页
      expect(inspection.comicInfo?.series, '星空系列');
      expect(inspection.comicInfo?.summary, '测试简介');
      expect(inspection.cover?.entryName, 'cover.png');
      // 目录式结构的章名来自目录；fallbackTitle 只用于全平铺 zip。
      expect(inspection.chapters.single.title, '卷1');
    });

    test('全平铺 + ComicInfo：章名优先 fallbackTitle，其次 series', () {
      final bytes = _zip(<String, Uint8List>{
        'ComicInfo.xml': _comicInfoXml(series: '星空系列'),
        'cover.png': _bytes('c'),
        '1.jpg': _bytes('a'),
        '2.jpg': _bytes('b'),
      });
      final withFallback = inspectCbzArchive(bytes, fallbackTitle: '文件名');
      expect(withFallback.chapters.single.title, '文件名');

      final noFallback = inspectCbzArchive(bytes);
      expect(noFallback.chapters.single.title, '星空系列');
    });

    test('嵌套目录收进同一章；__MACOSX 与点文件跳过；非图片跳过', () {
      final bytes = _zip(<String, Uint8List>{
        'vol1/ch1/2.jpg': _bytes('a'),
        'vol1/ch1/1.jpg': _bytes('b'),
        '__MACOSX/vol1/._1.jpg': _bytes('c'),
        '.DS_Store': _bytes('d'),
        'vol1/notes.txt': _bytes('e'),
      });
      final inspection = inspectCbzArchive(bytes);
      expect(inspection.chapters, hasLength(1));
      expect(inspection.chapters.single.title, 'vol1');
      expect(inspection.chapters.single.pages, hasLength(2));
    });

    test('坏 zip / 空 zip / 无图片 zip 抛 CbzFormatException', () {
      expect(
        () => inspectCbzArchive(Uint8List.fromList(<int>[1, 2, 3, 4])),
        throwsA(isA<CbzFormatException>()),
      );
      expect(
        () => inspectCbzArchive(Uint8List(0)),
        throwsA(isA<CbzFormatException>()),
      );
      expect(
        () =>
            inspectCbzArchive(_zip(<String, Uint8List>{'a.txt': _bytes('a')})),
        throwsA(isA<CbzFormatException>()),
      );
    });
  });

  group('ComicCbzImportService 导入', () {
    test('多章 CBZ：落盘结构与清单、封面、元数据齐全', () async {
      final env = _Env(dir);
      final service = await env.importService();
      final bytes = _zip(<String, Uint8List>{
        'ComicInfo.xml': _comicInfoXml(series: '银河英雄', summary: '简介文字'),
        'cover.jpg': _bytes('c'),
        '第1话/1.jpg': _bytes('a'),
        '第1话/2.jpg': _bytes('b'),
        '第2话/1.png': _bytes('d'),
      });

      final entry = await service.importFile('银河英雄合集.cbz', bytes);

      // 元数据：标题取 ComicInfo series，payload 是清单。
      expect(entry.title, '银河英雄');
      expect(entry.pageCount, 3);
      expect(entry.coverPath, isNotNull);
      expect(File(entry.coverPath!).existsSync(), isTrue);

      // 落盘：001-第1话/0001.jpg … 页文件重新编号，封面在根。
      final comicDir = Directory(
        '${env.root.path}${Platform.pathSeparator}${entry.ref.id}',
      );
      final chapter1 = Directory(
        '${comicDir.path}${Platform.pathSeparator}001-第1话',
      );
      expect(chapter1.existsSync(), isTrue);
      expect(_fileNames(chapter1), <String>['0001.jpg', '0002.jpg']);
      final chapter2 = Directory(
        '${comicDir.path}${Platform.pathSeparator}002-第2话',
      );
      expect(_fileNames(chapter2), <String>['0001.png']);
      expect(_fileNames(comicDir), contains('cover.jpg'));

      // 清单章节标题/页数。
      final manifest = LocalComicManifest.tryParse(entry.payload);
      expect(manifest, isNotNull);
      expect(manifest!.chapters, hasLength(2));
      expect(manifest.chapters[0].title, '第1话');
      expect(manifest.chapters[0].pages, 2);
      expect(manifest.chapters[1].pages, 1);
      expect(manifest.cover, 'cover.jpg');
      expect(manifest.description, '简介文字');

      await env.close();
    });

    test('重复导入同名文件：幂等刷新，不产生第二个条目', () async {
      final env = _Env(dir);
      final service = await env.importService();
      final bytes = _zip(<String, Uint8List>{'1.jpg': _bytes('a')});

      final first = await service.importFile('同名.cbz', bytes);
      final second = await service.importFile('同名.cbz', bytes);

      expect(second.ref.id, first.ref.id);
      expect(await env.local.all(), hasLength(1));

      await env.close();
    });

    test('批量导入聚合失败：单个坏文件不影响其它', () async {
      final env = _Env(dir);
      final service = await env.importService([
        CbzPickedFile(
          name: '好.cbz',
          bytes: _zip(<String, Uint8List>{'1.jpg': _bytes('a')}),
        ),
        CbzPickedFile(name: '坏.cbz', bytes: Uint8List.fromList(<int>[9, 9])),
        CbzPickedFile(name: '空.cbz', bytes: _zip(<String, Uint8List>{})),
      ]);

      final outcome = await service.importPicked();

      expect(outcome.imported, 1);
      expect(outcome.failures, hasLength(2));
      expect(outcome.failures.first, contains('坏.cbz'));
      expect(outcome.summary, contains('导入 1 部'));

      await env.close();
    });
  });

  group('ComicCbzExportService 导出与闭环', () {
    test('导入 → buildFor → 再导入：结构与元数据往返一致', () async {
      final env = _Env(dir);
      final importService = await env.importService();
      final source = _zip(<String, Uint8List>{
        'ComicInfo.xml': _comicInfoXml(series: '往返漫画', summary: '描述内容'),
        'cover.png': _bytes('c'),
        '01卷/a.jpg': _bytes('a'),
        '01卷/b.jpg': _bytes('b'),
        '02卷/a.jpg': _bytes('d'),
      });
      final entry = await importService.importFile('往返.cbz', source);

      final exported = await env.exportService().buildFor(entry);

      // 导出的 zip：2 章（001-、002- 前缀）+ cover.png + ComicInfo.xml。
      final inspection = inspectCbzArchive(exported);
      expect(inspection.chapters, hasLength(2));
      expect(inspection.chapters.map((chapter) => chapter.title), <String>[
        '001-01卷',
        '002-02卷',
      ]);
      expect(inspection.chapters[0].pages, hasLength(2));
      expect(inspection.chapters[1].pages, hasLength(1));
      expect(inspection.comicInfo?.series, '往返漫画');
      expect(inspection.comicInfo?.summary, '描述内容');
      expect(inspection.cover?.entryName, 'cover.png');

      // 导出的包再导入一次：还是 2 章同页数（闭环），同 id 幂等。
      final reimported = await importService.importFile('往返.cbz', exported);
      expect(reimported.ref.id, entry.ref.id);
      expect(reimported.pageCount, 3);

      await env.close();
    });

    test('单章本地漫画导出：图片平铺 zip 根', () async {
      final env = _Env(dir);
      final importService = await env.importService();
      final entry = await importService.importFile(
        '单章.cbz',
        _zip(<String, Uint8List>{'1.jpg': _bytes('a'), '2.jpg': _bytes('b')}),
      );

      final exported = await env.exportService().buildFor(entry);

      final inspection = inspectCbzArchive(exported);
      expect(inspection.chapters, hasLength(1));
      expect(inspection.chapters.single.pages, hasLength(2));
      expect(
        inspection.chapters.single.pages.every(
          (page) => !page.entryName.contains('/'),
        ),
        isTrue,
      );

      await env.close();
    });

    test('exportFor 走闸门保存并返回路径；找不到条目抛错', () async {
      final env = _Env(dir);
      final importService = await env.importService();
      await importService.importFile(
        '保存.cbz',
        _zip(<String, Uint8List>{'1.jpg': _bytes('a')}),
      );

      final gate = MemoryCbzGate();
      final exportService = env.exportService(gate);
      final all = await env.local.all();
      final entry = all.single;
      final path = await exportService.exportFor(
        ComicSummary(
          id: entry.ref.id,
          title: entry.title,
          coverUrl: entry.coverPath ?? '',
          detailUrl: '',
          sourceName: 'local',
        ),
      );
      expect(path, '/fake-out/保存.cbz');
      expect(gate.saved, hasLength(1));
      expect(gate.saved.single.$1, '保存.cbz');

      const missing = ComicSummary(
        id: '不存在',
        title: '不存在',
        coverUrl: '',
        detailUrl: '',
        sourceName: 'local',
      );
      await expectLater(
        exportService.exportFor(missing),
        throwsA(isA<CbzExportException>()),
      );

      await env.close();
    });

    test('本地文件被移走后导出：全空报错，不产出空包', () async {
      final env = _Env(dir);
      final importService = await env.importService();
      final entry = await importService.importFile(
        '消失.cbz',
        _zip(<String, Uint8List>{'1.jpg': _bytes('a')}),
      );

      // 删掉整个漫画目录模拟文件丢失。
      await Directory(
        '${env.root.path}${Platform.pathSeparator}${entry.ref.id}',
      ).delete(recursive: true);

      await expectLater(
        env.exportService().buildFor(entry),
        throwsA(isA<CbzExportException>()),
      );

      await env.close();
    });
  });
}
