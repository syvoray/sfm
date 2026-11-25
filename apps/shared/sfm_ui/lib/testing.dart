// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// Helpers for the reference images of sfm_ui and sfm_app: a golden comparator that tolerates
/// antialiasing noise and the SDK's Roboto and Material icons.
library;

export 'src/testing/reference_fonts.dart' show loadReferenceFonts, referenceFontsDirectory;
export 'src/testing/tolerant_comparator.dart' show TolerantGoldenComparator;
