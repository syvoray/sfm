// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

enum SfmLayout { compact, medium, expanded }

/// The widths at which the navigation and the list-detail split change.
abstract final class SfmBreakpoints {
  static const double medium = 600; // navigation rail from here
  static const double expanded = 1200; // labelled sidebar from here
  static const double listDetail = 900; // list and detail side by side from here

  static SfmLayout layoutFor(double width) => width >= expanded
      ? SfmLayout.expanded
      : width >= medium
      ? SfmLayout.medium
      : SfmLayout.compact;

  static bool showsListAndDetail(double width) => width >= listDetail;
}
