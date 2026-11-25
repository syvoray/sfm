// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';

import 'package:sfm_api/sfm_api.dart';

import '../ai_mapping.dart';
import '../ai_models.dart';
import '../cache/local_cache.dart';
import '../mapping.dart';
import '../models.dart';
import '../repositories/fresh.dart';

/// What the AI understood of the files, the corrections, the reanalysis and the taxonomy.
class AnalysisRepository {
  AnalysisRepository({required this._api, required this._cache, required this._serverId});

  final SfmApi _api;
  final LocalCache _cache;
  final String _serverId;

  Future<SfmAnalysis> correct(String fileId, SfmAnalysisCorrection correction) async =>
      analysisFromApi(await _api.ai.correctAnalysis(fileId, analysisCorrectionToApi(correction)));

  Future<void> reanalyze(String fileId, {bool everything = false}) =>
      _api.ai.reanalyze(fileId, everything: everything);

  /// POST /v1/admin/reanalyze (admins; contract §4.14): the estimate with dryRun, else queues the
  /// analysis of the matching files (every live file without category) and returns the estimate
  /// with queued.
  Future<SfmReanalyzeEstimate> reanalyzeFiles({String? category, required bool dryRun}) async =>
      reanalyzeEstimateFromApi(await _api.ai.reanalyzeFiles(category: category, dryRun: dryRun));

  Future<SfmExtractedText?> text(String fileId) async {
    final text = await _api.ai.fileText(fileId);
    return text == null ? null : extractedTextFromApi(text);
  }

  Future<SfmTranscript?> transcript(String fileId) async {
    final transcript = await _api.ai.transcript(fileId);
    return transcript == null ? null : transcriptFromApi(transcript);
  }

  /// Renames the file to analysis.suggestedName (api.nodes.rename), dismisses the suggestion and
  /// returns the file as it is now. StateError without a suggestion.
  Future<SfmFile> acceptSuggestedName(SfmFile file) async {
    final name = file.analysis?.suggestedName ?? '';
    if (name.isEmpty) {
      throw StateError('${file.name} has no suggested name');
    }
    await _api.nodes.rename(file.id, name);
    await dismissSuggestedName(file.id);
    return fileFromApi(await _api.files.file(file.id), _api.baseUrl);
  }

  Future<void> dismissSuggestedName(String fileId) =>
      correct(fileId, const SfmAnalysisCorrection(dismissSuggestedName: true));

  /// GET /v1/taxonomy, kept in the cache entry "taxonomy"; a transient error with a cached copy
  /// gives the copy.
  Future<List<SfmTaxonomyCategory>> taxonomy() async => (await freshOrCached(
    cache: _cache,
    serverId: _serverId,
    key: 'taxonomy',
    fetch: _api.ai.taxonomy,
    fromApi: _categories,
    fromJson: (json) => _categories(ApiTaxonomy.fromJson(json)),
  )).value;

  Future<List<SfmTaxonomyCategory>> replaceTaxonomy(List<SfmTaxonomyCategory> categories) async {
    final stored = await _api.ai.replaceTaxonomy(taxonomyToApi(categories));
    await _cache.putEntry(_serverId, 'taxonomy', jsonEncode(stored.toJson()));
    return _categories(stored);
  }

  static List<SfmTaxonomyCategory> _categories(ApiTaxonomy taxonomy) => [
    for (final c in taxonomy.categories) taxonomyCategoryFromApi(c),
  ];
}
