// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../extension_points.dart';

/// The admin sections as a scrollable row of chips at the top of every admin page; current is the
/// selected route.
class AdminSectionsBar extends ConsumerWidget {
  const AdminSectionsBar({super.key, required this.current});

  final String current;

  @override
  Widget build(BuildContext context, WidgetRef ref) => SingleChildScrollView(
    scrollDirection: Axis.horizontal,
    padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space4, vertical: SfmTokens.space2),
    child: Row(
      spacing: SfmTokens.space2,
      children: [
        for (final section in ref.watch(adminSectionsProvider))
          SfmChip(
            label: section.label(context),
            icon: section.icon,
            selected: section.route == current,
            onPressed: section.route == current ? null : () => context.go(section.route),
          ),
      ],
    ),
  );
}
