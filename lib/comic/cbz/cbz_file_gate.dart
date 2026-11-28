/// CBZ 文件选择 / 保存缝（本地页导入导出用）。
///
/// 与 `lib/novel/file_gate.dart` 同思路：页面与服务只认窄接口，测试注入
/// 内存实现；生产走 file_picker 的静态 API（13.x 没有 `FilePicker.platform`）。
library;

import 'dart:io';
import 'dart:typed_data';

import 'package:file_picker/file_picker.dart';

/// 用户选中的 CBZ 文件（字节已读入内存）。
class CbzPickedFile {
  const CbzPickedFile({required this.name, required this.bytes});

  /// 带扩展名的文件名（不含目录）。
  final String name;
  final Uint8List bytes;
}

/// 文件闸门窄接口。
abstract interface class ComicCbzFileGate {
  /// 让用户选一个或多个 .cbz / .zip 文件；取消返回空列表。
  Future<List<CbzPickedFile>> pick({String dialogTitle = '选择 CBZ 文件'});

  /// 让用户选保存位置并写入；取消返回 null，成功返回路径。
  Future<String?> save(
    String suggestedName,
    Uint8List bytes, {
    String dialogTitle = '导出 CBZ',
  });
}

/// file_picker 生产实现。
class FilePickerCbzFileGate implements ComicCbzFileGate {
  const FilePickerCbzFileGate();

  @override
  Future<List<CbzPickedFile>> pick({String dialogTitle = '选择 CBZ 文件'}) async {
    final files = await FilePicker.pickFiles(
      dialogTitle: dialogTitle,
      type: FileType.custom,
      allowedExtensions: const <String>['cbz', 'zip'],
    );
    if (files.isEmpty) return const <CbzPickedFile>[];
    final picked = <CbzPickedFile>[];
    for (final file in files) {
      final path = file.path;
      if (path == null) continue;
      try {
        picked.add(
          CbzPickedFile(name: file.name, bytes: await File(path).readAsBytes()),
        );
      } on Object {
        // 单个文件读不出（被移走 / 权限）跳过，由调用方汇总提示。
      }
    }
    return picked;
  }

  @override
  Future<String?> save(
    String suggestedName,
    Uint8List bytes, {
    String dialogTitle = '导出 CBZ',
  }) async {
    final uri = await FilePicker.saveFile(
      dialogTitle: dialogTitle,
      fileName: suggestedName,
      bytes: bytes,
      mimeType: 'application/zip',
    );
    if (uri == null) return null;
    return uri.scheme == 'file' ? uri.toFilePath() : uri.toString();
  }
}
