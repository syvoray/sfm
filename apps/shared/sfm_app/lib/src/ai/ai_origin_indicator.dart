// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../l10n/sfm_localizations.dart';
import 'labels.dart';

/// Where the AI runs, always in sight (spec §9.7, §14.2); nothing while there is no status.
class AiOriginIndicator extends ConsumerWidget {
  const AiOriginIndicator({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final status = ref.watch(aiStatusProvider).value;
    if (status == null) {
      return const SizedBox.shrink();
    }
    final l10n = SfmLocalizations.of(context);
    final origin = summarizeAiOrigin(status);
    return Padding(
      padding: const EdgeInsets.all(SfmTokens.space1),
      child: SfmAiOriginBadge(
        origin: switch (origin.kind) {
          SfmAiOriginKind.off => SfmAiOrigin.off,
          SfmAiOriginKind.local => SfmAiOrigin.local,
          SfmAiOriginKind.external => SfmAiOrigin.external,
          SfmAiOriginKind.mixed => SfmAiOrigin.mixed,
        },
        label: originText(l10n, origin),
        tooltip: l10n.aiOriginTooltip,
        attention: origin.attention,
        onPressed: () => unawaited(AiStatusSheet.show(context)),
      ),
    );
  }
}

/// Each role: what it does, where it runs, its provider and model, and whether it is available;
/// whether searches go to the text model; Manage AI for admins.
class AiStatusSheet extends ConsumerWidget {
  const AiStatusSheet({super.key});

  /// A bottom sheet below 600 px, a dialog from there.
  static Future<void> show(BuildContext context) =>
      MediaQuery.sizeOf(context).width < SfmBreakpoints.medium
      ? showModalBottomSheet<void>(
          context: context,
          showDragHandle: true,
          isScrollControlled: true,
          builder: (context) => const AiStatusSheet(),
        )
      : showDialog<void>(
          context: context,
          builder: (context) => Dialog(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 560),
              child: const AiStatusSheet(),
            ),
          ),
        );

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final status = ref.watch(aiStatusProvider).value;
    final session = ref.watch(sessionControllerProvider).value;
    final admin = session is SignedIn && session.user.isAdmin;
    return SafeArea(
      child: ListView(
        shrinkWrap: true,
        padding: const EdgeInsets.fromLTRB(
          SfmTokens.space6,
          SfmTokens.space2,
          SfmTokens.space6,
          SfmTokens.space6,
        ),
        children: [
          Text(l10n.aiStatusTitle, style: theme.textTheme.titleLarge),
          const SizedBox(height: SfmTokens.space2),
          if (status != null) ...[
            for (final role in SfmAiRole.values) _RoleTile(status: status.role(role)),
            if (status.queryUnderstanding)
              ListTile(
                contentPadding: EdgeInsets.zero,
                leading: const Icon(Icons.travel_explore),
                title: Text(l10n.aiStatusQueryUnderstanding),
              ),
          ],
          if (admin)
            Align(
              alignment: AlignmentDirectional.centerEnd,
              child: FilledButton.tonal(
                onPressed: () {
                  Navigator.of(context).pop();
                  context.go('/admin/ai');
                },
                child: Text(l10n.aiStatusManage),
              ),
            ),
        ],
      ),
    );
  }
}

class _RoleTile extends StatelessWidget {
  const _RoleTile({required this.status});

  final SfmAiRoleStatus status;

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final locality = status.bound ? status.locality : null;
    final reason = status.reason;
    return ListTile(
      contentPadding: EdgeInsets.zero,
      leading: Icon(switch (locality) {
        SfmAiLocality.local => Icons.lan_outlined,
        SfmAiLocality.external => Icons.cloud_outlined,
        null => Icons.cloud_off_outlined,
      }),
      title: Text(roleTitle(l10n, status.role)),
      subtitle: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (status.bound) Text(l10n.aiStatusProviderModel(status.provider, status.model)),
          const SizedBox(height: SfmTokens.space1),
          Wrap(
            spacing: SfmTokens.space2,
            runSpacing: SfmTokens.space1,
            children: [
              if (locality != null)
                SfmStatusBadge(
                  label: locality == SfmAiLocality.local
                      ? l10n.aiStatusLocal
                      : l10n.aiStatusExternal,
                  tone: locality == SfmAiLocality.local ? SfmTone.success : SfmTone.warning,
                ),
              SfmStatusBadge(
                label: status.available
                    ? l10n.aiStatusAvailable
                    : roleReasonText(l10n, reason ?? ''),
                tone: status.available
                    ? SfmTone.success
                    : status.bound
                    ? SfmTone.danger
                    : SfmTone.neutral,
              ),
            ],
          ),
        ],
      ),
    );
  }
}
