// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// The only place outside sfm_api that sees generated types: Api* in, Sfm* out, and back for
/// what the app sends. Values a newer server added map to safe defaults.
library;

import 'package:sfm_api/models.dart';

import '../platform.dart';
import 'ai_mapping.dart';
import 'models.dart';

/// An unknown kind maps to file. The listing's file is mapped when baseUrl is given (it makes
/// content_url absolute); without it, file is null.
SfmNode nodeFromApi(ApiNode node, {Uri? baseUrl}) => SfmNode(
  id: node.id,
  spaceId: node.spaceId,
  parentId: node.parentId,
  kind: node.kind == ApiNodeKind.folder ? SfmNodeKind.folder : SfmNodeKind.file,
  name: node.name,
  size: node.size,
  mime: node.mime,
  currentVersionId: node.currentVersionId,
  createdAt: node.createdAt.toUtc(),
  updatedAt: node.updatedAt.toUtc(),
  trashedAt: node.trashedAt?.toUtc(),
  ancestors: [
    for (final a in node.ancestors ?? const <ApiNodeRef>[]) SfmNodeRef(id: a.id, name: a.name),
  ],
  file: baseUrl == null || node.file == null ? null : fileFromApi(node.file!, baseUrl),
);

/// contentUrl is content_url resolved against baseUrl; an unknown media kind maps to other, an
/// unknown tag source to user and an unknown pipeline status to null.
SfmFile fileFromApi(ApiFile file, Uri baseUrl) => SfmFile(
  id: file.id,
  spaceId: file.spaceId,
  parentId: file.parentId,
  name: file.name,
  path: file.path,
  size: file.size,
  mime: file.mime,
  sha256: file.sha256,
  versionId: file.versionId,
  versionNo: file.versionNo,
  clientMTime: file.clientMtime?.toUtc(),
  mediaKind: switch (file.mediaKind) {
    null => null,
    final kind => SfmMediaKind.values.asNameMap()[kind.name] ?? SfmMediaKind.other,
  },
  category: file.category,
  createdAt: file.createdAt.toUtc(),
  updatedAt: file.updatedAt.toUtc(),
  favorite: file.favorite,
  tags: [
    for (final t in file.tags)
      SfmTag(
        name: t.name,
        source: t.source == ApiTagSource.ai ? SfmTagSource.ai : SfmTagSource.user,
      ),
  ],
  contentUrl: baseUrl.resolve(file.contentUrl),
  pipeline: file.pipeline == null ? null : pipelineFromApi(file.pipeline!),
  analysis: file.analysis == null ? null : analysisFromApi(file.analysis!),
  notesCount: file.notesCount ?? 0,
);

/// The pipeline of a file's current version (also what pipeline.progress carries).
SfmPipeline pipelineFromApi(ApiPipelineStatus p) => SfmPipeline(
  versionId: p.versionId,
  status: SfmPipelineStatus.values.asNameMap()[_contractValue(p.status.value)],
  stages: {
    for (final MapEntry(:key, :value) in p.stages.entries)
      key: SfmPipelineStage(
        state: _contractValue(value.state.value),
        reason: value.reason,
        updatedAt: value.updatedAt.toUtc(),
      ),
  },
);

SfmSpace spaceFromApi(ApiSpace space) => SfmSpace(
  id: space.id,
  kind: _contractValue(space.kind.value),
  name: space.name,
  role: _contractValue(space.role.value),
  rootId: space.rootId,
  metadataLanguage: space.metadataLanguage,
);

/// An unknown role maps to user.
SfmUser userFromApi(ApiUser user) => SfmUser(
  id: user.id,
  email: user.email,
  name: user.name,
  role: user.role == ApiUserRole.admin ? SfmUserRole.admin : SfmUserRole.user,
  locale: user.locale,
  disabled: user.disabled,
  createdAt: user.createdAt.toUtc(),
);

/// An unknown platform maps to other.
SfmSession sessionFromApi(ApiSession session) => SfmSession(
  id: session.id,
  deviceName: session.deviceName,
  platform: session.platform == ApiPlatform.unknownDefaultOpenApi
      ? 'other'
      : session.platform.value,
  createdAt: session.createdAt.toUtc(),
  lastUsedAt: session.lastUsedAt.toUtc(),
  expiresAt: session.expiresAt.toUtc(),
  current: session.current,
);

SfmVersion versionFromApi(ApiFileVersion version) => SfmVersion(
  id: version.id,
  versionNo: version.versionNo,
  size: version.size,
  mime: version.mime,
  sha256: version.sha256,
  clientMTime: version.clientMtime?.toUtc(),
  device: version.device,
  createdAt: version.createdAt.toUtc(),
  current: version.current,
);

SfmTagCount tagCountFromApi(ApiTagCount tag) => SfmTagCount(name: tag.name, files: tag.files);

/// maxUploadBytes is limits['max_upload_bytes'], noteMaxDuration limits['note_max_duration_ms'].
SfmServerInfo serverInfoFromApi(ApiServerInfo info) => SfmServerInfo(
  name: info.name,
  version: info.version,
  instanceId: info.instanceId,
  minClientVersion: info.minClientVersion,
  features: info.features.toSet(),
  maxUploadBytes: info.limits['max_upload_bytes'],
  noteMaxDuration: switch (info.limits['note_max_duration_ms']) {
    null => null,
    final ms => Duration(milliseconds: ms),
  },
);

ApiTagInput tagToApi(SfmTag tag) => ApiTagInput(
  name: tag.name,
  source: tag.source == SfmTagSource.ai ? ApiTagSource.ai : ApiTagSource.user,
);

/// The user as JSON for the cache: the contract's User shape.
Map<String, Object?> userToJson(SfmUser user) => ApiUser(
  id: user.id,
  email: user.email,
  name: user.name,
  role: user.isAdmin ? ApiUserRole.admin : ApiUserRole.user,
  locale: user.locale,
  disabled: user.disabled,
  createdAt: user.createdAt,
).toJson();

SfmUser userFromJson(Map<String, Object?> json) => userFromApi(ApiUser.fromJson(json));

/// The server info as JSON for the cache: the contract's ServerInfo shape (commit left empty).
Map<String, Object?> serverInfoToJson(SfmServerInfo info) => ApiServerInfo(
  name: info.name,
  version: info.version,
  commit: '',
  apiVersion: ApiServerInfoApiVersionEnum.v1,
  instanceId: info.instanceId,
  minClientVersion: info.minClientVersion,
  features: info.features.toList(),
  limits: {
    'max_upload_bytes': ?info.maxUploadBytes,
    'note_max_duration_ms': ?info.noteMaxDuration?.inMilliseconds,
  },
).toJson();

SfmServerInfo serverInfoFromJson(Map<String, Object?> json) =>
    serverInfoFromApi(ApiServerInfo.fromJson(json));

// What the repositories keep in the cache: the contract's JSON of what the server answered, read
// back through the same mappers.

/// The JSON of anything the API returned (generated types have toJson).
Map<String, Object?> apiToJson(Object answer) => switch (answer) {
  ApiNodePage() => answer.toJson(),
  ApiNode() => answer.toJson(),
  ApiFilePage() => answer.toJson(),
  ApiFile() => answer.toJson(),
  List<ApiSpace>() => ApiSpacePage(items: answer, nextCursor: null).toJson(),
  ApiAiStatus() => answer.toJson(),
  ApiTaxonomy() => answer.toJson(),
  List<ApiNote>() => ApiNotePage(items: answer, nextCursor: null).toJson(),
  _ => throw ArgumentError.value(answer, 'answer', 'not an API object the cache keeps'),
};

SfmPage<SfmNode> nodePageFromApi(ApiNodePage page, {Uri? baseUrl}) =>
    SfmPage([for (final n in page.items) nodeFromApi(n, baseUrl: baseUrl)], page.nextCursor);

SfmPage<SfmNode> nodePageFromJson(Map<String, Object?> json, {Uri? baseUrl}) =>
    nodePageFromApi(ApiNodePage.fromJson(json), baseUrl: baseUrl);

SfmNode nodeFromJson(Map<String, Object?> json) => nodeFromApi(ApiNode.fromJson(json));

SfmPage<SfmFile> filePageFromApi(ApiFilePage page, Uri baseUrl) =>
    SfmPage([for (final f in page.items) fileFromApi(f, baseUrl)], page.nextCursor);

SfmPage<SfmFile> filePageFromJson(Map<String, Object?> json, Uri baseUrl) =>
    filePageFromApi(ApiFilePage.fromJson(json), baseUrl);

SfmFile fileFromJson(Map<String, Object?> json, Uri baseUrl) =>
    fileFromApi(ApiFile.fromJson(json), baseUrl);

List<SfmSpace> spacesFromApi(List<ApiSpace> spaces) => [for (final s in spaces) spaceFromApi(s)];

List<SfmSpace> spacesFromJson(Map<String, Object?> json) =>
    spacesFromApi(ApiSpacePage.fromJson(json).items);

/// Whether the server speaks version 1 of the API, the one this app knows.
bool speaksApiV1(ApiServerInfo info) => info.apiVersion == ApiServerInfoApiVersionEnum.v1;

ApiPlatform platformToApi(SfmPlatform platform) => ApiPlatform.values.byName(platform.name);

ApiNodeSort nodeSortToApi(SfmNodeSort sort) => ApiNodeSort.values.byName(sort.name);

ApiFileSort fileSortToApi(SfmFileSort sort) => ApiFileSort.values.byName(sort.name);

ApiMediaKind mediaKindToApi(SfmMediaKind kind) => ApiMediaKind.values.byName(kind.name);

ApiUserRole userRoleToApi(SfmUserRole role) => ApiUserRole.values.byName(role.name);

/// The contract's spelling of a generated enum value; unknown for a value this app does not
/// know (the generator keeps no trace of it).
String _contractValue(String value) => value == 'unknown_default_open_api' ? 'unknown' : value;
