// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import '../../platform.dart';

/// Folders of a picked folder in creation order (the folder itself first, as ""), then its files.
class FolderPlan {
  const FolderPlan(this.folders, this.files);

  final List<String> folders; // relative paths: "", "2023", "2023/Q1", ...
  final List<PickedFolderEntry> files;
}

/// Every folder comes after the one that holds it, also when the listing names only the files
/// inside it; files keep the listing's order.
FolderPlan planFolderUpload(PickedFolder folder) {
  final folders = <String>[''];
  final seen = {''};
  void add(String path) {
    final slash = path.lastIndexOf('/');
    if (slash > 0) {
      add(path.substring(0, slash));
    }
    if (seen.add(path)) {
      folders.add(path);
    }
  }

  final files = <PickedFolderEntry>[];
  for (final entry in folder.entries) {
    if (entry.isDirectory) {
      add(entry.relativePath);
    } else {
      final slash = entry.relativePath.lastIndexOf('/');
      if (slash > 0) {
        add(entry.relativePath.substring(0, slash));
      }
      files.add(entry);
    }
  }
  return FolderPlan(folders, files);
}
