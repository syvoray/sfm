// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:ui' as ui;

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import 'file_icons.dart';

/// An ImageProvider that loads through FilesRepository.thumbnail (bearer token, refresh, memory
/// cache). A file without a thumbnail is an error, which SfmThumbnail shows as the kind's icon.
@immutable
class RepositoryThumbnail extends ImageProvider<RepositoryThumbnail> {
  const RepositoryThumbnail(this.repository, this.nodeId, {this.versionId, this.size = 256});

  final FilesRepository repository;
  final String nodeId;
  final String? versionId;
  final int size;

  @override
  Future<RepositoryThumbnail> obtainKey(ImageConfiguration configuration) =>
      SynchronousFuture(this);

  @override
  ImageStreamCompleter loadImage(RepositoryThumbnail key, ImageDecoderCallback decode) =>
      MultiFrameImageStreamCompleter(
        codec: _load(decode),
        scale: 1,
        debugLabel: 'thumbnail $nodeId',
      );

  Future<ui.Codec> _load(ImageDecoderCallback decode) async {
    final bytes = await repository.thumbnail(nodeId, versionId: versionId, size: size);
    if (bytes == null) {
      throw StateError('$nodeId has no thumbnail');
    }
    return decode(await ui.ImmutableBuffer.fromUint8List(bytes));
  }

  @override
  bool operator ==(Object other) =>
      other is RepositoryThumbnail &&
      identical(other.repository, repository) &&
      other.nodeId == nodeId &&
      other.versionId == versionId &&
      other.size == size;

  @override
  int get hashCode => Object.hash(identityHashCode(repository), nodeId, versionId, size);
}

/// SfmThumbnail with RepositoryThumbnail for images and videos, and the kind's icon otherwise.
class FileThumbnail extends ConsumerWidget {
  const FileThumbnail({
    super.key,
    required this.nodeId,
    this.versionId,
    this.mediaKind,
    required this.mime,
    this.isFolder = false,
    this.size = 48,
  });

  final String nodeId;
  final String? versionId;
  final SfmMediaKind? mediaKind;
  final String mime;
  final bool isFolder;
  final double size;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final kind = mediaKind ?? kindFromMime(mime);
    final pictured = !isFolder && (kind == SfmMediaKind.image || kind == SfmMediaKind.video);
    return SfmThumbnail(
      image: pictured
          ? RepositoryThumbnail(ref.watch(filesRepositoryProvider), nodeId, versionId: versionId)
          : null,
      icon: iconForFile(isFolder: isFolder, mediaKind: mediaKind, mime: mime),
      size: size,
    );
  }
}
