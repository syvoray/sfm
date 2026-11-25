// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_api/models.dart';
import 'package:sfm_core/sfm_core.dart';

import 'fixtures.dart';

void main() {
  final base = Uri.parse('http://nas.local:8080');

  test('files map to SfmFile with an absolute signed content URL', () {
    final file = fileFromApi(ApiFile.fromJson(contractFileJson()), base);
    expect(
      file.contentUrl.toString(),
      'http://nas.local:8080/v1/files/018f3b5e-7c1a-7000-8000-000000000010/content?t=abc',
    );
    expect(file.tags, const [
      SfmTag(name: 'aluguel', source: SfmTagSource.user),
      SfmTag(name: 'reajuste', source: SfmTagSource.ai),
    ]);
    expect(file.pipeline!.status, SfmPipelineStatus.partial);
    expect(
      file.pipeline!.stages['describe'],
      SfmPipelineStage(
        state: 'waiting_model',
        reason: 'model:vision',
        updatedAt: DateTime.utc(2026, 11, 22, 10, 2),
      ),
    );
    expect((file.mediaKind, file.clientMTime, file.category), (null, null, null));
  });

  test('a folder listing entry carries its file when given the base URL', () {
    final node = ApiNode.fromJson({
      'id': '018f3b5e-7c1a-7000-8000-000000000010',
      'space_id': '018f3b5e-7c1a-7000-8000-000000000001',
      'parent_id': '018f3b5e-7c1a-7000-8000-000000000002',
      'kind': 'file',
      'name': 'contract.pdf',
      'size': 12,
      'mime': 'application/pdf',
      'current_version_id': '018f3b5e-7c1a-7000-8000-000000000003',
      'created_by': '018f3b5e-7c1a-7000-8000-000000000004',
      'created_at': '2026-11-22T10:00:00Z',
      'updated_at': '2026-11-22T10:05:00Z',
      'trashed_at': null,
      'file': contractFileJson(),
    });
    final listed = nodeFromApi(node, baseUrl: base).file!;
    expect(
      listed.contentUrl.toString(),
      'http://nas.local:8080/v1/files/018f3b5e-7c1a-7000-8000-000000000010/content?t=abc',
    );
    expect(listed.pipeline!.status, SfmPipelineStatus.partial);
    expect(nodeFromApi(node).file, isNull);
  });

  test('values this app does not know map to safe defaults', () {
    final json = contractFileJson()
      ..['media_kind'] = 'hologram'
      ..['pipeline'] = {'version_id': 'v', 'status': 'paused', 'stages': <String, Object?>{}};
    final file = fileFromApi(ApiFile.fromJson(json), base);
    expect(file.mediaKind, SfmMediaKind.other);
    expect(file.pipeline!.status, isNull);
  });

  test('server-info features become a set and the upload limit an int', () {
    final info = serverInfoFromApi(
      ApiServerInfo.fromJson({
        'name': 'Syvoray File Master',
        'version': '0.1.0',
        'commit': 'abc',
        'api_version': 'v1',
        'instance_id': '018f3b5e-7c1a-7000-8000-000000000001',
        'min_client_version': '0.1.0',
        'features': ['files', 'search'],
        'limits': {'max_upload_bytes': 53687091200},
      }),
    );
    expect(info.features, {'files', 'search'});
    expect((info.maxUploadBytes, info.minClientVersion), (53687091200, '0.1.0'));
  });

  test('sorts, media kinds and tags map to the contract values', () {
    expect(nodeSortToApi(SfmNodeSort.recent), ApiNodeSort.recent);
    expect(fileSortToApi(SfmFileSort.size), ApiFileSort.size);
    expect(mediaKindToApi(SfmMediaKind.image), ApiMediaKind.image);
    expect(userRoleToApi(SfmUserRole.admin), ApiUserRole.admin);
    expect(userRoleToApi(SfmUserRole.user), ApiUserRole.user);
    final input = tagToApi(const SfmTag(name: 'x', source: SfmTagSource.ai));
    expect((input.name, input.source), ('x', ApiTagSource.ai));
  });

  test('spaces, users, sessions, versions and tag counts map field by field', () {
    Map<String, Object?> space(String kind, String role) => {
      'id': 's1',
      'kind': kind,
      'name': 'Personal',
      'role': role,
      'root_id': 'r1',
      'metadata_language': 'pt-BR',
    };
    expect(
      spaceFromApi(ApiSpace.fromJson(space('personal', 'owner'))),
      const SfmSpace(
        id: 's1',
        kind: 'personal',
        name: 'Personal',
        role: 'owner',
        rootId: 'r1',
        metadataLanguage: 'pt-BR',
      ),
    );
    final odd = spaceFromApi(ApiSpace.fromJson(space('team', 'guest')));
    expect((odd.kind, odd.role), ('unknown', 'unknown'));
    Map<String, Object?> user(String role) => {
      'id': 'u1',
      'email': 'a@example.com',
      'name': 'Ana',
      'role': role,
      'locale': 'pt-BR',
      'disabled': true,
      'created_at': '2026-11-22T10:00:00-03:00',
    };
    final ana = userFromApi(ApiUser.fromJson(user('owner')));
    expect(
      ana,
      SfmUser(
        id: 'u1',
        email: 'a@example.com',
        name: 'Ana',
        role: SfmUserRole.user, // a role this app does not know
        locale: 'pt-BR',
        disabled: true,
        createdAt: DateTime.utc(2026, 11, 22, 13),
      ),
    );
    expect((ana.createdAt.isUtc, ana.isAdmin), (true, false));
    expect(userFromApi(ApiUser.fromJson(user('admin'))).isAdmin, isTrue);
    Map<String, Object?> session(String platform) => {
      'id': 'x1',
      'device_name': 'Pixel',
      'platform': platform,
      'created_at': '2026-11-22T10:00:00Z',
      'last_used_at': '2026-11-22T11:00:00Z',
      'expires_at': '2026-12-22T10:00:00Z',
      'current': true,
    };
    expect(
      sessionFromApi(ApiSession.fromJson(session('android'))),
      SfmSession(
        id: 'x1',
        deviceName: 'Pixel',
        platform: 'android',
        createdAt: DateTime.utc(2026, 11, 22, 10),
        lastUsedAt: DateTime.utc(2026, 11, 22, 11),
        expiresAt: DateTime.utc(2026, 12, 22, 10),
        current: true,
      ),
    );
    expect(sessionFromApi(ApiSession.fromJson(session('tv'))).platform, 'other');
    final version = versionFromApi(
      ApiFileVersion.fromJson({
        'id': 'v1',
        'version_no': 3,
        'size': 12,
        'mime': 'text/plain',
        'sha256': 'ab',
        'client_mtime': '2023-05-01T12:00:00Z',
        'device': 'Pixel',
        'created_by': 'u1',
        'created_at': '2026-11-22T10:00:00Z',
        'current': false,
      }),
    );
    expect(
      version,
      SfmVersion(
        id: 'v1',
        versionNo: 3,
        size: 12,
        mime: 'text/plain',
        sha256: 'ab',
        clientMTime: DateTime.utc(2023, 5, 1, 12),
        device: 'Pixel',
        createdAt: DateTime.utc(2026, 11, 22, 10),
        current: false,
      ),
    );
    expect(
      tagCountFromApi(ApiTagCount(name: 'x', files: 3)),
      const SfmTagCount(name: 'x', files: 3),
    );
  });

  test('nodes keep their ancestors and an unknown kind is a file', () {
    final node = nodeFromApi(
      ApiNode.fromJson({
        'id': 'n1',
        'space_id': 's1',
        'parent_id': 'p1',
        'kind': 'symlink',
        'name': 'x',
        'size': 0,
        'mime': '',
        'current_version_id': null,
        'created_by': 'u1',
        'created_at': '2026-11-22T10:00:00Z',
        'updated_at': '2026-11-22T10:05:00Z',
        'trashed_at': '2026-11-23T08:00:00+01:00',
        'ancestors': [
          {'id': 'r1', 'name': ''},
          {'id': 'p1', 'name': 'Docs'},
        ],
      }),
    );
    expect((node.kind, node.isFolder), (SfmNodeKind.file, false));
    expect(node.ancestors, const [
      SfmNodeRef(id: 'r1', name: ''),
      SfmNodeRef(id: 'p1', name: 'Docs'),
    ]);
    expect(node.trashedAt, DateTime.utc(2026, 11, 23, 7));
    expect(node.trashedAt!.isUtc, isTrue);
  });

  test('values compare field by field, dates by instant', () {
    final at = DateTime.utc(2026, 11, 22, 10);
    SfmPipeline pipeline(String state, DateTime when) => SfmPipeline(
      versionId: 'v',
      status: SfmPipelineStatus.ready,
      stages: {'probe': SfmPipelineStage(state: state, updatedAt: when)},
    );
    expect(pipeline('done', at), pipeline('done', at.toLocal()));
    expect(pipeline('done', at).hashCode, pipeline('done', at.toLocal()).hashCode);
    expect(pipeline('done', at), isNot(pipeline('failed', at)));
    final twoStages = SfmPipeline(
      versionId: 'v',
      status: SfmPipelineStatus.ready,
      stages: {
        'probe': SfmPipelineStage(state: 'done', updatedAt: at),
        'extract': SfmPipelineStage(state: 'done', updatedAt: at),
      },
    );
    expect((pipeline('done', at) == twoStages, twoStages == pipeline('done', at)), (false, false));
    const page = SfmPage([SfmTag(name: 'x', source: SfmTagSource.ai)], 'c');
    expect(page, const SfmPage([SfmTag(name: 'x', source: SfmTagSource.ai)], 'c'));
    expect(page, isNot(const SfmPage([SfmTag(name: 'x', source: SfmTagSource.user)], 'c')));
    expect(page, isNot(const SfmPage(<SfmTag>[], 'c')));
    const info = SfmServerInfo(
      name: 'SFM',
      version: '1',
      instanceId: 'i',
      minClientVersion: '0',
      features: {'files', 'search'},
    );
    expect(
      info,
      const SfmServerInfo(
        name: 'SFM',
        version: '1',
        instanceId: 'i',
        minClientVersion: '0',
        features: {'search', 'files'},
      ),
    );
    expect(info, isNot(info.copyFeatures({'files'})));
    expect(info == info.copyFeatures({'files', 'ask'}), isFalse);
    expect(
      const SfmTag(name: 'x', source: SfmTagSource.ai).toString(),
      'SfmTag(name: x, source: SfmTagSource.ai)',
    );
  });

  test('dates come out in UTC, also from objects built with local ones', () {
    final local = DateTime(2026, 11, 22, 10);
    final node = nodeFromApi(
      ApiNode(
        id: 'n',
        spaceId: 's',
        parentId: null,
        kind: ApiNodeKind.folder,
        name: '',
        size: 0,
        mime: '',
        currentVersionId: null,
        createdBy: 'u',
        createdAt: local,
        updatedAt: local,
        trashedAt: local,
      ),
    );
    final file = fileFromApi(
      ApiFile(
        id: 'f',
        spaceId: 's',
        parentId: 'p',
        name: 'a',
        path: '/a',
        size: 1,
        mime: 'text/plain',
        sha256: 'ab',
        versionId: 'v',
        versionNo: 1,
        clientMtime: local,
        mediaKind: ApiMediaKind.document,
        category: null,
        createdBy: 'u',
        createdAt: local,
        updatedAt: local,
        favorite: false,
        tags: const [],
        contentUrl: '/c',
        pipeline: ApiPipelineStatus(
          versionId: 'v',
          status: ApiPipelineStatusStatusEnum.PipelineReady,
          stages: {
            'probe': ApiPipelineStage(state: ApiPipelineStageStateEnum.StageDone, updatedAt: local),
          },
        ),
      ),
      base,
    );
    final user = userFromApi(
      ApiUser(
        id: 'u',
        email: 'a@x',
        name: 'A',
        role: ApiUserRole.user,
        locale: 'en',
        disabled: false,
        createdAt: local,
      ),
    );
    final session = sessionFromApi(
      ApiSession(
        id: 'x',
        deviceName: 'd',
        platform: ApiPlatform.linux,
        createdAt: local,
        lastUsedAt: local,
        expiresAt: local,
        current: false,
      ),
    );
    final version = versionFromApi(
      ApiFileVersion(
        id: 'v',
        versionNo: 1,
        size: 1,
        mime: 'text/plain',
        sha256: 'ab',
        clientMtime: local,
        device: '',
        createdBy: 'u',
        createdAt: local,
        current: true,
      ),
    );
    final dates = [
      node.createdAt,
      node.updatedAt,
      node.trashedAt!,
      file.clientMTime!,
      file.createdAt,
      file.updatedAt,
      file.pipeline!.stages['probe']!.updatedAt,
      user.createdAt,
      session.createdAt,
      session.lastUsedAt,
      session.expiresAt,
      version.clientMTime!,
      version.createdAt,
    ];
    expect(dates.map((d) => (d.isUtc, d.isAtSameMomentAs(local))), everyElement((true, true)));
  });
}

extension on SfmServerInfo {
  SfmServerInfo copyFeatures(Set<String> features) => SfmServerInfo(
    name: name,
    version: version,
    instanceId: instanceId,
    minClientVersion: minClientVersion,
    features: features,
    maxUploadBytes: maxUploadBytes,
  );
}
