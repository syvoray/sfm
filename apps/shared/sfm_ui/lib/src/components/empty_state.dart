// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import 'notice.dart';

/// What a place shows when it has nothing yet: an icon, a title, a message and an action.
class SfmEmptyState extends StatelessWidget {
  const SfmEmptyState({
    super.key,
    required this.icon,
    required this.title,
    this.message,
    this.action,
  });

  final IconData icon;
  final String title;
  final String? message;
  final Widget? action;

  @override
  Widget build(BuildContext context) =>
      Notice(icon: icon, title: title, message: message, action: action);
}
