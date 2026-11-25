// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:sfm_core/sfm_core.dart';

/// One connection of a recipe.
class AiRecipeSlot {
  const AiRecipeSlot({required this.presets, required this.roles, this.port});

  /// Preset ids offered, the first is the default; ids the server does not list are dropped.
  final List<String> presets;

  /// The roles this connection serves in the recipe.
  final Set<SfmAiRole> roles;

  /// For local runtimes: the port of the local AI kit (chat 8000, embed 8001, rerank 8002, asr
  /// 8003).
  final int? port;
}

/// A way to set the AI up (spec §9.9).
class AiRecipe {
  const AiRecipe({required this.id, required this.slots, this.modelHints = const {}});

  /// reference | single_machine | cloud_only | hybrid | none | custom
  final String id;
  final List<AiRecipeSlot> slots;

  /// Lowercase pieces of a model name that pick it for a role.
  final Map<SfmAiRole, List<String>> modelHints;
}

const _all = {SfmAiRole.chat, SfmAiRole.vision, SfmAiRole.embed, SfmAiRole.rerank, SfmAiRole.asr};

const _referenceHints = {
  SfmAiRole.chat: ['qwen3.8'],
  SfmAiRole.vision: ['qwen3.8'],
  SfmAiRole.embed: ['embedding'],
  SfmAiRole.rerank: ['reranker'],
  SfmAiRole.asr: ['asr', 'whisper'],
};

const _cloudHints = {
  SfmAiRole.chat: ['qwen3.8', 'gpt'],
  SfmAiRole.vision: ['qwen3.8', 'gpt'],
  SfmAiRole.embed: ['embedding'],
  SfmAiRole.rerank: ['rerank'],
  SfmAiRole.asr: ['whisper', 'transcribe'],
};

/// The five recipes of spec §9.9 and custom, in that order (preset ids of P04).
const List<AiRecipe> aiRecipes = [
  AiRecipe(
    id: 'reference',
    slots: [
      AiRecipeSlot(
        presets: ['vllm', 'llamacpp'],
        roles: {SfmAiRole.chat, SfmAiRole.vision},
        port: 8000,
      ),
      AiRecipeSlot(presets: ['vllm', 'llamacpp'], roles: {SfmAiRole.embed}, port: 8001),
      AiRecipeSlot(presets: ['vllm', 'llamacpp'], roles: {SfmAiRole.rerank}, port: 8002),
      AiRecipeSlot(presets: ['vllm', 'whispercpp'], roles: {SfmAiRole.asr}, port: 8003),
    ],
    modelHints: _referenceHints,
  ),
  AiRecipe(
    id: 'single_machine',
    slots: [
      AiRecipeSlot(
        presets: ['ollama', 'lmstudio'],
        roles: {SfmAiRole.chat, SfmAiRole.vision, SfmAiRole.embed, SfmAiRole.rerank},
      ),
      AiRecipeSlot(presets: ['whispercpp'], roles: {SfmAiRole.asr}, port: 8003),
    ],
    modelHints: {
      SfmAiRole.chat: ['vl', 'vision', 'qwen'],
      SfmAiRole.vision: ['vl', 'vision', 'qwen'],
      SfmAiRole.rerank: ['vl', 'vision', 'qwen'],
      SfmAiRole.embed: ['embed'],
      SfmAiRole.asr: ['whisper', 'ggml'],
    },
  ),
  AiRecipe(
    id: 'cloud_only',
    slots: [
      AiRecipeSlot(presets: ['openrouter', 'openai'], roles: _all),
    ],
    modelHints: _cloudHints,
  ),
  AiRecipe(
    id: 'hybrid',
    slots: [
      AiRecipeSlot(presets: ['vllm', 'llamacpp'], roles: {SfmAiRole.embed}, port: 8001),
      AiRecipeSlot(presets: ['vllm', 'llamacpp'], roles: {SfmAiRole.rerank}, port: 8002),
      AiRecipeSlot(
        presets: ['openrouter'],
        roles: {SfmAiRole.chat, SfmAiRole.vision, SfmAiRole.asr},
      ),
    ],
    modelHints: {
      SfmAiRole.chat: ['qwen3.8', 'gpt'],
      SfmAiRole.vision: ['qwen3.8', 'gpt'],
      SfmAiRole.embed: ['embedding'],
      SfmAiRole.rerank: ['reranker', 'rerank'],
      SfmAiRole.asr: ['asr', 'whisper', 'transcribe'],
    },
  ),
  AiRecipe(id: 'none', slots: []),
  AiRecipe(id: 'custom', slots: []),
];

/// The model of [models] that suits [role]: one that lists it and whose lowercase name holds a
/// hint, else one that lists it, else one whose name holds a hint; null when none does.
String? pickModel(SfmAiRole role, List<SfmAiDiscoveredModel> models, List<String> hints) {
  bool hinted(SfmAiDiscoveredModel m) => hints.any((h) => m.name.toLowerCase().contains(h));
  bool serves(SfmAiDiscoveredModel m) => m.roles.contains(role);
  return (models.where((m) => serves(m) && hinted(m)).firstOrNull ??
          models.where(serves).firstOrNull ??
          models.where(hinted).firstOrNull)
      ?.name;
}

/// The preset's default URL on the slot's port (unchanged without a port).
String slotBaseUrl(String presetDefault, int? port) =>
    port == null ? presetDefault : Uri.parse(presetDefault).replace(port: port).toString();
