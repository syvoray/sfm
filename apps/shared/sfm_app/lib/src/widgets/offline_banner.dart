// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../l10n/sfm_localizations.dart';

/// SfmBanner with offlineBanner when the data on screen came from the cache.
class OfflineBanner extends StatelessWidget {
  const OfflineBanner({super.key});

  @override
  Widget build(BuildContext context) => SfmBanner(
    message: SfmLocalizations.of(context).offlineBanner,
    tone: SfmTone.warning,
    icon: Icons.cloud_off,
  );
}
