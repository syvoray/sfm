// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Maps in the contract's shape, for the mapping tests.

const fileId = '018f3b5e-7c1a-7000-8000-000000000010';
final base = Uri.parse('http://nas.local:8080');

Map<String, Object?> analysisJson() => {
  'version_id': 'v1',
  'title': 'Contrato de locação',
  'summary': 'Aluguel do apartamento da praia.',
  'category': 'legal',
  'doc_type': 'contrato',
  'language': 'pt-BR',
  'entities': {
    'people': ['Ana Souza'],
    'organizations': <Object?>[],
    'places': ['Santos'],
    'products': <Object?>[],
  },
  'key_dates': [
    {'date': '2024-03-15', 'label': 'assinatura'},
  ],
  'amounts': [
    {'value': 2500.0, 'currency': 'BRL', 'label': 'aluguel'},
  ],
  'sensitivity': 'personal',
  'suggested_name': 'contrato-locacao.pdf',
  'confidence': 0.92,
  'model': 'fake-chat',
  'user_fields': ['title'],
  'updated_at': '2026-11-22T10:06:00Z',
};

Map<String, Object?> fileJson({Map<String, Object?>? analysis}) => {
  'id': fileId,
  'space_id': 's1',
  'parent_id': 'p1',
  'name': 'contrato.pdf',
  'path': '/contrato.pdf',
  'size': 12,
  'mime': 'application/pdf',
  'sha256': 'ab12',
  'version_id': 'v1',
  'version_no': 1,
  'client_mtime': null,
  'media_kind': 'document',
  'category': 'legal',
  'created_by': 'u1',
  'created_at': '2026-11-22T10:00:00Z',
  'updated_at': '2026-11-22T10:05:00Z',
  'favorite': false,
  'tags': <Object?>[],
  'content_url': '/v1/files/$fileId/content?t=abc',
  'analysis': ?analysis,
};

Map<String, Object?> nodeJson({Map<String, Object?>? file}) => {
  'id': fileId,
  'space_id': 's1',
  'parent_id': 'p1',
  'kind': 'file',
  'name': 'contrato.pdf',
  'size': 12,
  'mime': 'application/pdf',
  'current_version_id': 'v1',
  'created_by': 'u1',
  'created_at': '2026-11-22T10:00:00Z',
  'updated_at': '2026-11-22T10:05:00Z',
  'trashed_at': null,
  'file': ?file,
};

Map<String, Object?> roleJson(
  String role, {
  bool bound = true,
  bool available = true,
  String? locality = 'local',
  String provider = 'Local AI',
  String model = 'fake-model',
  String? reason,
}) => {
  'role': role,
  'bound': bound,
  'available': available,
  'locality': ?locality,
  'provider': provider,
  'model': model,
  'reason': ?reason,
};
