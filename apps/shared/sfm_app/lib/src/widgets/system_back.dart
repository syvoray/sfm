// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

/// Android's back (the gesture or the button) does what the screen's own back arrow does: every
/// location is reached with go, so there is no page under it to pop, and without this back would
/// close the app from any screen. It acts only while the screen is the one on show (the shell
/// keeps every destination built) and nothing is open over it: a dialog, a sheet or a menu
/// closes first, as usual. Without [onBack], back is left alone (on Home it leaves the app).
class SystemBack extends StatelessWidget {
  const SystemBack({super.key, required this.onBack, required this.child});

  final VoidCallback? onBack;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final back = onBack;
    if (back == null || Router.maybeOf(context) == null) {
      return child;
    }
    final shown = TickerMode.valuesOf(context).enabled;
    return BackButtonListener(
      onBackButtonPressed: () async {
        if (!shown || !context.mounted) {
          return false;
        }
        final covered =
            !(ModalRoute.isCurrentOf(context) ?? true) ||
            Navigator.of(context, rootNavigator: true).canPop();
        if (covered) {
          return false;
        }
        back();
        return true;
      },
      child: child,
    );
  }
}
