// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../extension_points.dart';
import '../incoming/incoming_shares.dart';
import '../l10n/sfm_localizations.dart';
import 'commands.dart';
import 'live_refresh.dart';

/// The adaptive frame around the signed-in screens: navigation by width, the status area,
/// Ctrl+K (⌘K) for the command palette, shares from other apps and the lists kept current.
class AppShell extends ConsumerStatefulWidget {
  const AppShell({super.key, required this.shell});

  final StatefulNavigationShell shell;

  @override
  ConsumerState<AppShell> createState() => _AppShellState();
}

class _AppShellState extends ConsumerState<AppShell> {
  /// Under the shortcuts. A destination built before takes no focus when it shows again, and
  /// the focus would stay on the shell's route, above them: it comes here instead (the browser
  /// then asks for its own).
  final _body = FocusNode(debugLabel: 'shell', skipTraversal: true);
  int? _shown;

  @override
  void dispose() {
    _body.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final shell = widget.shell;
    if (_shown != shell.currentIndex) {
      _shown = shell.currentIndex;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && !_body.hasFocus) {
          _body.requestFocus();
        }
      });
    }
    final l10n = SfmLocalizations.of(context);
    final session = ref.watch(sessionControllerProvider).value;
    final admin = session is SignedIn && session.user.isAdmin;
    final status = [for (final build in ref.watch(shellStatusBuildersProvider)) build(context)];
    return IncomingSharesListener(
      child: LiveRefresh(
        child: LayoutBuilder(
          builder: (context, constraints) {
            final visible = visibleBranches(
              compact: constraints.maxWidth < SfmBreakpoints.medium,
              admin: admin,
            );
            void go(int branch) =>
                shell.goBranch(branch, initialLocation: branch == shell.currentIndex);
            Future<void> palette() => SfmCommandPalette.show(
              context,
              hintText: l10n.commandPaletteHint,
              emptyText: l10n.commandPaletteEmpty,
              commands: shellCommands(
                l10n: l10n,
                visible: visible,
                go: go,
                signOut: () => ref.read(sessionControllerProvider.notifier).signOut(),
              ),
            );
            return CallbackShortcuts(
              bindings: {
                const SingleActivator(LogicalKeyboardKey.keyK, control: true): palette,
                const SingleActivator(LogicalKeyboardKey.keyK, meta: true): palette,
              },
              child: Focus(
                focusNode: _body,
                child: SfmAdaptiveScaffold(
                  destinations: [for (final b in visible) b.destination(l10n)],
                  selectedIndex: highlightFor(shell.currentIndex, visible),
                  onDestinationSelected: (i) => go(visible[i].index),
                  status: status,
                  body: shell,
                ),
              ),
            );
          },
        ),
      ),
    );
  }
}
