// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:math';

import 'fake_router.dart';
import 'fake_server.dart';

/// The five roles, in the order the server lists them.
const _roles = ['chat', 'vision', 'asr', 'embed', 'rerank'];

/// What each role sends to its model (P04's preview).
const _sends = {
  'chat': ['file_text', 'notes', 'questions_with_passages'],
  'vision': ['images', 'video_frames'],
  'asr': ['audio'],
  'embed': ['passages', 'queries'],
  'rerank': ['queries', 'candidate_passages'],
};

/// The unit of the estimate of pending work, by role.
const _units = {
  'chat': 'tokens',
  'vision': 'tokens',
  'embed': 'tokens',
  'asr': 'audio_seconds',
  'rerank': 'documents',
};

const _openaiRoles = [
  {'role': 'chat', 'adapter': 'openai'},
  {'role': 'vision', 'adapter': 'openai'},
  {'role': 'embed', 'adapter': 'openai'},
  {'role': 'asr', 'adapter': 'openai'},
];

/// The presets GET /v1/admin/ai/presets lists by default, as AiPreset JSON.
const List<Map<String, Object?>> fakeAiPresets = [
  {
    'id': 'vllm',
    'name': 'vLLM',
    'tier': 1,
    'kind': 'local',
    'base_url': 'http://localhost:8000/v1',
    'auth': 'bearer',
    'roles': [
      ..._openaiRoles,
      {'role': 'rerank', 'adapter': 'rerank-http'},
    ],
    'discovers_models': true,
    'load_on_demand': false,
  },
  {
    'id': 'ollama',
    'name': 'Ollama',
    'tier': 1,
    'kind': 'local',
    'base_url': 'http://localhost:11434/v1',
    'auth': 'none',
    'roles': [
      ..._openaiRoles,
      {'role': 'rerank', 'adapter': 'rerank-llm'},
    ],
    'discovers_models': true,
    'load_on_demand': true,
  },
  {
    'id': 'whispercpp',
    'name': 'whisper.cpp server',
    'tier': 2,
    'kind': 'local',
    'base_url': 'http://localhost:8003',
    'auth': 'none',
    'roles': [
      {'role': 'asr', 'adapter': 'openai'},
    ],
    'discovers_models': false,
    'load_on_demand': false,
  },
  {
    'id': 'openrouter',
    'name': 'OpenRouter',
    'tier': 1,
    'kind': 'cloud',
    'base_url': 'https://openrouter.ai/api/v1',
    'auth': 'bearer',
    'roles': [
      ..._openaiRoles,
      {'role': 'rerank', 'adapter': 'rerank-http'},
    ],
    'discovers_models': true,
    'load_on_demand': false,
    'privacy_note':
        'Requests are routed only to providers that do not store or train on your data.',
  },
  {
    'id': 'openai-compatible',
    'name': 'OpenAI-compatible',
    'tier': 0,
    'kind': 'local',
    'base_url': '',
    'auth': 'bearer',
    'roles': [
      ..._openaiRoles,
      {'role': 'rerank', 'adapter': 'rerank-llm'},
    ],
    'discovers_models': true,
    'load_on_demand': false,
  },
];

/// What POST .../discover lists by default, by preset id, as AiDiscoveredModel JSON without
/// "registered" (the fake fills it in).
const Map<String, List<Map<String, Object?>>> fakeDiscoverable = {
  'vllm': [
    {
      'name': 'Qwen/Qwen3.8-27B',
      'roles': ['chat', 'vision'],
      'family': 'qwen',
      'profile': {},
    },
    {
      'name': 'Qwen/Qwen3-Embedding-8B',
      'roles': ['embed'],
      'family': 'qwen',
      'profile': {},
    },
    {
      'name': 'Qwen/Qwen3-Reranker-8B',
      'roles': ['rerank'],
      'family': 'qwen',
      'profile': {},
    },
    {
      'name': 'Qwen/Qwen3-ASR-1.7B',
      'roles': ['asr'],
      'family': 'qwen',
      'profile': {},
    },
  ],
  'ollama': [
    {
      'name': 'qwen3.5:9b',
      'roles': ['chat', 'vision'],
      'family': 'qwen',
      'profile': {},
    },
    {
      'name': 'qwen3-embedding:8b',
      'roles': ['embed'],
      'family': 'qwen',
      'profile': {},
    },
  ],
  'openrouter': [
    {
      'name': 'qwen/qwen3.8-27b',
      'roles': ['chat', 'vision'],
      'family': 'qwen',
      'profile': {},
    },
    {
      'name': 'qwen/qwen3-embedding-8b',
      'roles': ['embed'],
      'family': 'qwen',
      'profile': {},
    },
    {
      'name': 'cohere/rerank-v3.5',
      'roles': ['rerank'],
      'family': 'cohere',
      'profile': {},
    },
    {
      'name': 'openai/whisper-large-v3',
      'roles': ['asr'],
      'family': 'whisper',
      'profile': {},
    },
  ],
  'openai-compatible': [],
};

class _Connection {
  _Connection({
    required this.id,
    required this.name,
    required this.preset,
    required this.baseUrl,
    required this.createdAt,
  }) : updatedAt = createdAt;

  final String id;
  String name;
  final String preset;
  String baseUrl;
  bool hasCredential = false;
  List<String> extraHeaderNames = const [];
  Map<String, Object?> options = const {};
  int maxConcurrency = 2;
  int requestsPerMinute = 0;
  Map<String, Object?> budgets = const {};
  bool enabled = true;
  bool externalConfirmed = false;
  final DateTime createdAt;
  DateTime updatedAt;
}

class _Model {
  _Model({
    required this.id,
    required this.connectionId,
    required this.name,
    required this.roles,
    required this.createdAt,
  }) : updatedAt = createdAt;

  final String id;
  final String connectionId;
  final String name;
  List<String> roles;
  final Map<String, Map<String, Object?>> probes = {}; // the latest test of each role
  final DateTime createdAt;
  DateTime updatedAt;
}

class _Binding {
  _Binding({
    required this.modelId,
    required this.concurrency,
    required this.uses,
    required this.updatedAt,
  });

  final String modelId;
  final int concurrency;
  final Map<String, Object?> uses;
  final DateTime updatedAt;
}

/// The AI of the fake server: its status, connections, models, bindings, tests, usage and
/// settings, as P04 serves them where the apps' tests reach.
class FakeAi {
  FakeAi(this._server);

  final SfmFakeServer _server;
  final Random _random = Random();

  /// What GET /v1/admin/ai/presets lists, as AiPreset JSON.
  List<Map<String, Object?>> presets = fakeAiPresets;

  /// What POST .../discover lists, by preset id.
  Map<String, List<Map<String, Object?>>> discoverable = fakeDiscoverable;

  /// Calls the binding preview estimates for a role; a role with calls needs confirm_estimate.
  final Map<String, int> pendingCalls = {};

  /// Model names whose capability tests fail with "fake probe failure".
  final Set<String> failingModels = {};

  /// Model names that carry a price for every unit; P04 refuses a budget in US dollars for a role
  /// whose model has none (422 price_unknown), at binding and when the budgets change.
  final Set<String> pricedModels = {};

  /// SFM_AI_EXTERNAL=deny.
  bool externalDenied = false;

  String _queryUnderstanding = 'auto';
  final Map<String, _Connection> _connections = {}; // in creation order
  final Map<String, _Model> _models = {};
  final Map<String, _Binding> _bindings = {}; // by role
  List<Map<String, Object?>> _usage = const [];
  List<Map<String, Object?>> _budgetStates = const [];

  void register(FakeRouter router) {
    FakeHandler admin(FakeResponse Function(FakeRequest request, Map<String, String> p) handle) =>
        (request, params) =>
            _server.authorized(request, (_) => handle(request, params), admin: true);
    router
      ..add(
        'GET',
        '/v1/ai/status',
        (request, _) => _server.authorized(request, (_) => FakeResponse.json(200, aiStatusJson())),
      )
      ..add('GET', '/v1/admin/ai/presets', admin((_, _) => _items(presets)))
      ..add('GET', '/v1/admin/ai/connections', admin((_, _) => _items(_connectionList())))
      ..add('POST', '/v1/admin/ai/connections', admin(_createConnection))
      ..add('GET', '/v1/admin/ai/connections/{connection_id}', admin(_getConnection))
      ..add('PATCH', '/v1/admin/ai/connections/{connection_id}', admin(_updateConnection))
      ..add('DELETE', '/v1/admin/ai/connections/{connection_id}', admin(_deleteConnection))
      ..add('POST', '/v1/admin/ai/connections/{connection_id}/discover', admin(_discover))
      ..add('GET', '/v1/admin/ai/models', admin(_listModels))
      ..add('POST', '/v1/admin/ai/models', admin(_createModel))
      ..add('PATCH', '/v1/admin/ai/models/{model_id}', admin(_updateModel))
      ..add('DELETE', '/v1/admin/ai/models/{model_id}', admin(_deleteModel))
      ..add('POST', '/v1/admin/ai/models/{model_id}/probe', admin(_probe))
      ..add('GET', '/v1/admin/ai/roles', admin((_, _) => _items(_roleList())))
      ..add('PUT', '/v1/admin/ai/roles/{role}', admin(_bind))
      ..add('DELETE', '/v1/admin/ai/roles/{role}', admin(_unbind))
      ..add('POST', '/v1/admin/ai/roles/{role}/preview', admin(_preview))
      ..add('GET', '/v1/admin/ai/usage', admin(_usageReport))
      ..add('GET', '/v1/admin/ai/settings', admin((_, _) => FakeResponse.json(200, _settings())))
      ..add('PUT', '/v1/admin/ai/settings', admin(_updateSettings));
  }

  /// One local connection "Local AI" (preset vllm, http://192.168.1.20:8000/v1) with the models
  /// fake-chat (chat, vision), fake-asr, fake-embed and fake-rerank, every role bound and tested;
  /// emits ai.status.
  void bindAllRolesLocally() {
    final now = _server.now;
    final c = _Connection(
      id: _uuid(),
      name: 'Local AI',
      preset: 'vllm',
      baseUrl: 'http://192.168.1.20:8000/v1',
      createdAt: now,
    );
    _connections[c.id] = c;
    for (final (name, roles) in [
      ('fake-chat', ['chat', 'vision']),
      ('fake-asr', ['asr']),
      ('fake-embed', ['embed']),
      ('fake-rerank', ['rerank']),
    ]) {
      final m = _Model(id: _uuid(), connectionId: c.id, name: name, roles: roles, createdAt: now);
      _models[m.id] = m;
      for (final role in roles) {
        _test(m, role);
        _bindings[role] = _Binding(modelId: m.id, concurrency: 1, uses: const {}, updatedAt: now);
      }
    }
    _changed();
  }

  void setUsage({
    required List<Map<String, Object?>> items,
    List<Map<String, Object?>> budgets = const [],
  }) {
    _usage = items;
    _budgetStates = budgets;
  }

  /// The body GET /v1/ai/status answers now (the ai.status event carries the same).
  Map<String, Object?> aiStatusJson() => {
    'roles': [for (final role in _roles) _roleStatus(role)],
    'query_understanding': _queryUnderstandingOn(),
  };

  // Connections.

  FakeResponse _createConnection(FakeRequest request, Map<String, String> _) {
    final body = request.jsonObject();
    final name = body?['name'];
    final presetId = body?['preset'];
    if (name is! String || name.trim().isEmpty || presetId is! String) {
      return FakeResponse.badRequest();
    }
    final preset = _preset(presetId);
    if (preset == null) {
      return FakeResponse.problem(422, 'unknown_preset');
    }
    if (_nameTaken(name)) {
      return FakeResponse.problem(409, 'name_conflict');
    }
    final given = body!['base_url'];
    final baseUrl = given is String && given.isNotEmpty ? given : preset['base_url']! as String;
    if (baseUrl.isEmpty) {
      return FakeResponse.problem(422, 'invalid_base_url');
    }
    if (!_isLocal(baseUrl) && externalDenied) {
      return FakeResponse.problem(422, 'external_denied');
    }
    final c = _Connection(
      id: _uuid(),
      name: name.trim(),
      preset: presetId,
      baseUrl: baseUrl,
      createdAt: _server.now,
    );
    _apply(c, body);
    _connections[c.id] = c;
    _changed();
    return FakeResponse.json(201, _connectionJson(c));
  }

  FakeResponse _getConnection(FakeRequest _, Map<String, String> p) {
    final c = _connections[p['connection_id']];
    return c == null
        ? FakeResponse.problem(404, 'connection_not_found')
        : FakeResponse.json(200, _connectionJson(c));
  }

  FakeResponse _updateConnection(FakeRequest request, Map<String, String> p) {
    final c = _connections[p['connection_id']];
    if (c == null) {
      return FakeResponse.problem(404, 'connection_not_found');
    }
    final body = request.jsonObject();
    if (body == null) {
      return FakeResponse.badRequest();
    }
    final name = body['name'];
    if (name is String && name.toLowerCase() != c.name.toLowerCase() && _nameTaken(name)) {
      return FakeResponse.problem(409, 'name_conflict');
    }
    final baseUrl = body['base_url'];
    if (baseUrl is String && baseUrl.isNotEmpty && !_isLocal(baseUrl) && externalDenied) {
      return FakeResponse.problem(422, 'external_denied');
    }
    final confirm = body['confirm_external'] == true;
    final url = baseUrl is String && baseUrl.isNotEmpty ? baseUrl : c.baseUrl;
    if (confirm && !_isLocal(url)) {
      // A budget for each role of the preset, in this request.
      final budgets = body['budgets'];
      final needed = _presetRoles(c.preset);
      if (budgets is! Map<String, Object?> || !needed.every((r) => budgets[r] != null)) {
        return FakeResponse.problem(
          422,
          'budget_required',
          detail: 'an external connection needs a budget for each role: ${needed.join(', ')}',
        );
      }
    }
    if (body['budgets'] case final Map<String, Object?> budgets) {
      for (final MapEntry(key: role, value: budget) in budgets.entries) {
        final m = _models[_bindings[role]?.modelId];
        if (m != null && m.connectionId == c.id && _unmeasurable(budget, m)) {
          return FakeResponse.problem(422, 'price_unknown');
        }
      }
    }
    if (name is String) {
      c.name = name.trim();
    }
    if (url != c.baseUrl) {
      c
        ..baseUrl = url
        ..externalConfirmed = false; // another address must be confirmed again
    }
    _apply(c, body);
    if (confirm && !_isLocal(c.baseUrl)) {
      c.externalConfirmed = true;
    }
    c.updatedAt = _server.now;
    _changed();
    return FakeResponse.json(200, _connectionJson(c));
  }

  FakeResponse _deleteConnection(FakeRequest _, Map<String, String> p) {
    final c = _connections[p['connection_id']];
    if (c == null) {
      return FakeResponse.problem(404, 'connection_not_found');
    }
    final models = _models.values.where((m) => m.connectionId == c.id).map((m) => m.id).toSet();
    if (_bindings.values.any((b) => models.contains(b.modelId))) {
      return FakeResponse.problem(409, 'connection_in_use');
    }
    _models.removeWhere((id, _) => models.contains(id));
    _connections.remove(c.id);
    _changed();
    return FakeResponse(204);
  }

  FakeResponse _discover(FakeRequest _, Map<String, String> p) {
    final c = _connections[p['connection_id']];
    if (c == null) {
      return FakeResponse.problem(404, 'connection_not_found');
    }
    if (_preset(c.preset)?['discovers_models'] != true) {
      return FakeResponse.problem(422, 'discovery_unsupported');
    }
    final registered = {
      for (final m in _models.values)
        if (m.connectionId == c.id) m.name,
    };
    return _items([
      for (final d in discoverable[c.preset] ?? const <Map<String, Object?>>[])
        {...d, 'registered': registered.contains(d['name'])},
    ]);
  }

  /// The settings of a create or an update that the tests do not check further.
  void _apply(_Connection c, Map<String, Object?> body) {
    final key = body['api_key'];
    if (key is String) {
      c.hasCredential = key.isNotEmpty;
    }
    final headers = body['extra_headers'];
    if (headers is Map<String, Object?>) {
      c.extraHeaderNames = headers.keys.toList()..sort();
    }
    if (body['options'] case final Map<String, Object?> options) {
      c.options = options;
    }
    if (body['max_concurrency'] case final int n) {
      c.maxConcurrency = n;
    }
    if (body['requests_per_minute'] case final int n) {
      c.requestsPerMinute = n;
    }
    if (body['budgets'] case final Map<String, Object?> budgets) {
      c.budgets = {...c.budgets, ...budgets};
    }
    if (body['enabled'] case final bool enabled) {
      c.enabled = enabled;
    }
  }

  // Models.

  FakeResponse _listModels(FakeRequest request, Map<String, String> _) {
    final connection = request.uri.queryParameters['connection_id'];
    return _items([
      for (final m in _models.values)
        if (connection == null || m.connectionId == connection) _modelJson(m),
    ]);
  }

  FakeResponse _createModel(FakeRequest request, Map<String, String> _) {
    final body = request.jsonObject();
    final connectionId = body?['connection_id'];
    final name = body?['name'];
    final roles = body?['roles'];
    if (connectionId is! String || name is! String || name.isEmpty || roles is! List<Object?>) {
      return FakeResponse.badRequest();
    }
    final c = _connections[connectionId];
    if (c == null) {
      return FakeResponse.problem(404, 'connection_not_found');
    }
    if (_models.values.any((m) => m.connectionId == c.id && m.name == name)) {
      return FakeResponse.problem(409, 'model_conflict');
    }
    final wanted = roles.whereType<String>().toList();
    final served = _presetRoles(c.preset);
    if (wanted.isEmpty || wanted.any((r) => !served.contains(r))) {
      return FakeResponse.problem(422, 'role_not_served');
    }
    final m = _Model(
      id: _uuid(),
      connectionId: c.id,
      name: name,
      roles: wanted,
      createdAt: _server.now,
    );
    _models[m.id] = m;
    _changed();
    return FakeResponse.json(201, _modelJson(m));
  }

  FakeResponse _updateModel(FakeRequest request, Map<String, String> p) {
    final m = _models[p['model_id']];
    if (m == null) {
      return FakeResponse.problem(404, 'model_not_found');
    }
    final roles = request.jsonObject()?['roles'];
    if (roles is List<Object?>) {
      final wanted = roles.whereType<String>().toList();
      final served = _presetRoles(_connections[m.connectionId]!.preset);
      if (wanted.isEmpty || wanted.any((r) => !served.contains(r))) {
        return FakeResponse.problem(422, 'role_not_served');
      }
      m.roles = wanted;
    }
    m.updatedAt = _server.now;
    _changed();
    return FakeResponse.json(200, _modelJson(m));
  }

  FakeResponse _deleteModel(FakeRequest _, Map<String, String> p) {
    final m = _models[p['model_id']];
    if (m == null) {
      return FakeResponse.problem(404, 'model_not_found');
    }
    if (_bindings.values.any((b) => b.modelId == m.id)) {
      return FakeResponse.problem(409, 'model_in_use');
    }
    _models.remove(m.id);
    _changed();
    return FakeResponse(204);
  }

  FakeResponse _probe(FakeRequest request, Map<String, String> p) {
    final m = _models[p['model_id']];
    if (m == null) {
      return FakeResponse.problem(404, 'model_not_found');
    }
    final role = request.jsonObject()?['role'];
    if (role is! String || !_roles.contains(role)) {
      return FakeResponse.badRequest();
    }
    if (!m.roles.contains(role)) {
      return FakeResponse.problem(422, 'role_not_served');
    }
    final probe = _test(m, role);
    _changed();
    return FakeResponse.json(200, probe);
  }

  /// Runs the capability test of [role] on [m] and keeps it as the role's latest.
  Map<String, Object?> _test(_Model m, String role) {
    final failed = failingModels.contains(m.name);
    return m.probes[role] = {
      'id': _uuid(),
      'model_id': m.id,
      'role': role,
      'outcome': failed ? 'failed' : 'passed',
      'latency_ms': 120,
      'error': failed ? 'fake probe failure' : '',
      'checks': [
        {'name': 'roundtrip', 'ok': !failed},
      ],
      'created_at': _server.now.toIso8601String(),
    };
  }

  // Roles.

  FakeResponse _preview(FakeRequest request, Map<String, String> p) {
    final role = p['role']!;
    final modelId = request.jsonObject()?['model_id'];
    if (!_roles.contains(role) || modelId is! String) {
      return FakeResponse.badRequest();
    }
    final m = _models[modelId];
    if (m == null) {
      return FakeResponse.problem(404, 'model_not_found');
    }
    final c = _connections[m.connectionId]!;
    final external = !_isLocal(c.baseUrl);
    final calls = pendingCalls[role] ?? 0;
    return FakeResponse.json(200, {
      'role': role,
      'model_id': m.id,
      'external': external,
      'provider': c.name,
      'sends': _sends[role],
      'needs_external_confirmation': external,
      'needs_estimate_confirmation': calls > 0,
      'estimate': {
        'calls': calls,
        'units': calls * 1000.0,
        'unit': _units[role],
        'cost': calls * 0.002,
        'exceeds_budget': false,
      },
    });
  }

  FakeResponse _bind(FakeRequest request, Map<String, String> p) {
    final role = p['role']!;
    final body = request.jsonObject();
    final modelId = body?['model_id'];
    if (!_roles.contains(role) || modelId is! String) {
      return FakeResponse.badRequest();
    }
    final m = _models[modelId];
    if (m == null) {
      return FakeResponse.problem(404, 'model_not_found');
    }
    final c = _connections[m.connectionId]!;
    final external = !_isLocal(c.baseUrl);
    if (!m.roles.contains(role) || !_presetRoles(c.preset).contains(role)) {
      return FakeResponse.problem(422, 'role_not_served');
    }
    if (external && !c.externalConfirmed) {
      return FakeResponse.problem(409, 'connection_not_confirmed');
    }
    if (external && body!['confirm_external'] != true) {
      return FakeResponse.problem(409, 'external_confirmation_required');
    }
    if (_unmeasurable(c.budgets[role], m)) {
      return FakeResponse.problem(422, 'price_unknown');
    }
    if ((pendingCalls[role] ?? 0) > 0 && body!['confirm_estimate'] != true) {
      return FakeResponse.problem(409, 'estimate_confirmation_required');
    }
    final probe = _test(m, role);
    if (probe['outcome'] == 'failed') {
      _changed();
      return FakeResponse.problem(409, 'probe_failed', detail: probe['error']! as String);
    }
    _bindings[role] = _Binding(
      modelId: m.id,
      concurrency: body!['concurrency'] as int? ?? 1,
      uses: body['uses'] as Map<String, Object?>? ?? const {},
      updatedAt: _server.now,
    );
    _changed();
    return FakeResponse.json(200, _bindingJson(role));
  }

  /// A budget in US dollars for a model without a price: what its work costs cannot be counted.
  bool _unmeasurable(Object? budget, _Model m) =>
      budget is Map<String, Object?> && budget['mode'] == 'cost' && !pricedModels.contains(m.name);

  FakeResponse _unbind(FakeRequest _, Map<String, String> p) {
    final role = p['role']!;
    if (!_roles.contains(role)) {
      return FakeResponse.badRequest();
    }
    _bindings.remove(role);
    _changed();
    return FakeResponse(204);
  }

  // Usage and settings.

  FakeResponse _usageReport(FakeRequest request, Map<String, String> _) {
    final query = request.uri.queryParameters;
    final dates = <String, DateTime?>{};
    for (final key in ['from', 'to']) {
      final value = query[key];
      if (value == null) {
        dates[key] = null;
        continue;
      }
      final parsed = RegExp(r'^\d{4}-\d{2}-\d{2}$').hasMatch(value)
          ? DateTime.tryParse('${value}T00:00:00Z')
          : null;
      if (parsed == null) {
        return FakeResponse.problem(400, 'bad_request', detail: '$key is not a YYYY-MM-DD date');
      }
      dates[key] = parsed;
    }
    final from = dates['from'];
    final to = dates['to'];
    if (from != null && to != null && from.isAfter(to)) {
      return FakeResponse.problem(422, 'invalid_range');
    }
    bool inRange(Map<String, Object?> item) {
      final day = DateTime.parse('${item['day']}T00:00:00Z');
      return (from == null || !day.isBefore(from)) && (to == null || !day.isAfter(to));
    }

    return FakeResponse.json(200, {
      'items': [
        for (final item in _usage)
          if (inRange(item)) item,
      ],
      'budgets': _budgetStates,
    });
  }

  Map<String, Object?> _settings() => {
    'query_understanding': _queryUnderstanding,
    'query_understanding_effective': _queryUnderstandingOn(),
  };

  FakeResponse _updateSettings(FakeRequest request, Map<String, String> _) {
    final mode = request.jsonObject()?['query_understanding'];
    if (mode is! String || !const {'auto', 'on', 'off'}.contains(mode)) {
      return FakeResponse.badRequest();
    }
    _queryUnderstanding = mode;
    _changed();
    return FakeResponse.json(200, _settings());
  }

  // JSON and state.

  Map<String, Object?> _roleStatus(String role) {
    final b = _bindings[role];
    final m = b == null ? null : _models[b.modelId];
    final c = m == null ? null : _connections[m.connectionId];
    if (m == null || c == null) {
      return {
        'role': role,
        'bound': false,
        'available': false,
        'provider': '',
        'model': '',
        'reason': 'not_configured',
      };
    }
    final external = !_isLocal(c.baseUrl);
    final reason = !c.enabled
        ? 'connection_disabled'
        : external && !c.externalConfirmed
        ? 'needs_confirmation'
        : m.probes[role]?['outcome'] == 'failed'
        ? 'probe_failed'
        : null;
    return {
      'role': role,
      'bound': true,
      'available': reason == null,
      'locality': external ? 'external' : 'local',
      'provider': c.name,
      'model': m.name,
      'reason': ?reason,
    };
  }

  bool _queryUnderstandingOn() => switch (_queryUnderstanding) {
    'on' => true,
    'off' => false,
    _ => _chatIsLocal(),
  };

  /// Whether chat is bound to a connection outside the local network (what mass reanalysis would
  /// send out).
  bool chatIsExternal() {
    final b = _bindings['chat'];
    final m = b == null ? null : _models[b.modelId];
    final c = m == null ? null : _connections[m.connectionId];
    return c != null && !_isLocal(c.baseUrl);
  }

  bool _chatIsLocal() {
    final b = _bindings['chat'];
    final m = b == null ? null : _models[b.modelId];
    final c = m == null ? null : _connections[m.connectionId];
    return c != null && _isLocal(c.baseUrl);
  }

  List<Map<String, Object?>> _connectionList() => [
    for (final c in _connections.values) _connectionJson(c),
  ];

  Map<String, Object?> _connectionJson(_Connection c) => {
    'id': c.id,
    'name': c.name,
    'preset': c.preset,
    'base_url': c.baseUrl,
    'has_credential': c.hasCredential,
    'extra_header_names': c.extraHeaderNames,
    'locality': _isLocal(c.baseUrl) ? 'local' : 'external',
    'external_confirmed': c.externalConfirmed,
    'options': c.options,
    'max_concurrency': c.maxConcurrency,
    'requests_per_minute': c.requestsPerMinute,
    'budgets': c.budgets,
    'enabled': c.enabled,
    'health': 'unknown',
    'created_at': c.createdAt.toIso8601String(),
    'updated_at': c.updatedAt.toIso8601String(),
  };

  Map<String, Object?> _modelJson(_Model m) {
    final adapters = {
      for (final r in _presetRoleList(_connections[m.connectionId]!.preset))
        if (m.roles.contains(r['role'])) r['role']! as String: r['adapter']! as String,
    };
    final failing = m.probes.values.where((p) => p['outcome'] == 'failed').firstOrNull;
    return {
      'id': m.id,
      'connection_id': m.connectionId,
      'name': m.name,
      'roles': m.roles,
      'adapters': adapters,
      'family': '',
      'profile': <String, Object?>{},
      'profile_sources': <String, Object?>{},
      'manual_profile': <String, Object?>{},
      'missing': false,
      'failing': failing != null,
      'failing_error': failing?['error'],
      'probes': [for (final role in _roles) ?m.probes[role]],
      'created_at': m.createdAt.toIso8601String(),
      'updated_at': m.updatedAt.toIso8601String(),
    };
  }

  List<Map<String, Object?>> _roleList() => [for (final role in _roles) _bindingJson(role)];

  Map<String, Object?> _bindingJson(String role) {
    final b = _bindings[role];
    return {
      'role': role,
      'model_id': b?.modelId,
      'concurrency': b?.concurrency ?? 1,
      'uses': b?.uses ?? const <String, Object?>{},
      'status': _roleStatus(role),
      'updated_at': b?.updatedAt.toIso8601String(),
    };
  }

  FakeResponse _items(List<Map<String, Object?>> items) => FakeResponse.json(200, {'items': items});

  Map<String, Object?>? _preset(String id) => presets.where((p) => p['id'] == id).firstOrNull;

  List<Map<String, Object?>> _presetRoleList(String presetId) => [
    for (final r in (_preset(presetId)?['roles'] as List<Object?>?) ?? const <Object?>[])
      r! as Map<String, Object?>,
  ];

  List<String> _presetRoles(String presetId) => [
    for (final r in _presetRoleList(presetId)) r['role']! as String,
  ];

  bool _nameTaken(String name) =>
      _connections.values.any((c) => c.name.toLowerCase() == name.trim().toLowerCase());

  /// Every administration write publishes the status to every open stream.
  void _changed() => _server.emit('ai.status', aiStatusJson());

  String _uuid() {
    final bytes = List<int>.generate(16, (_) => _random.nextInt(256));
    bytes[6] = (bytes[6] & 0x0f) | 0x40;
    bytes[8] = (bytes[8] & 0x3f) | 0x80;
    final hex = bytes.map((b) => b.toRadixString(16).padLeft(2, '0')).join();
    return '${hex.substring(0, 8)}-${hex.substring(8, 12)}-${hex.substring(12, 16)}-'
        '${hex.substring(16, 20)}-${hex.substring(20)}';
  }
}

/// Local as P04 decides it, by the host of the base URL: localhost, the loopback and private
/// IPv4 ranges, names without a dot and names under .local or .lan.
bool _isLocal(String baseUrl) {
  final host = (Uri.tryParse(baseUrl)?.host ?? '').toLowerCase();
  if (host == 'localhost' || !host.contains('.')) {
    return true; // a name without a dot (also an IPv6 address such as ::1)
  }
  if (host.endsWith('.local') || host.endsWith('.lan')) {
    return true;
  }
  final parts = host.split('.');
  final octets = parts.length == 4 ? parts.map(int.tryParse).toList() : const <int?>[];
  if (octets.length != 4 || octets.any((o) => o == null || o < 0 || o > 255)) {
    return false;
  }
  final a = octets[0]!;
  final b = octets[1]!;
  return a == 127 || a == 10 || (a == 172 && b >= 16 && b <= 31) || (a == 192 && b == 168);
}
