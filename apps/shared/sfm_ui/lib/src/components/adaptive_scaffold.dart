// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import '../breakpoints.dart';
import '../tokens.dart';

class SfmDestination {
  const SfmDestination({required this.icon, required this.selectedIcon, required this.label});

  final IconData icon;
  final IconData selectedIcon;
  final String label;
}

/// NavigationBar below 600 px, NavigationRail from 600, a labelled sidebar (Key('sfm.sidebar'))
/// from 1200. [status] widgets go just above the bottom bar (compact), or under the rail or at
/// the sidebar's foot, where they stay in sight while the destinations scroll on a short screen
/// (a phone turned sideways is 600 px wide and under 400 high). The app bar appears only with a
/// title or actions, so that screens with app bars of their own are not stacked under another.
/// The width is the space the scaffold gets, not the screen's.
class SfmAdaptiveScaffold extends StatelessWidget {
  const SfmAdaptiveScaffold({
    super.key,
    required this.destinations,
    required this.selectedIndex,
    required this.onDestinationSelected,
    required this.body,
    this.title,
    this.actions = const [],
    this.status = const [],
    this.floatingActionButton,
  });

  final List<SfmDestination> destinations;
  final int selectedIndex;
  final ValueChanged<int> onDestinationSelected;
  final Widget body;
  final String? title;
  final List<Widget> actions;
  final List<Widget> status;
  final Widget? floatingActionButton;

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, constraints) => switch (SfmBreakpoints.layoutFor(constraints.maxWidth)) {
      SfmLayout.compact => _compact(context),
      SfmLayout.medium => _medium(context),
      SfmLayout.expanded => _expanded(context),
    },
  );

  AppBar? _appBar() => title == null && actions.isEmpty
      ? null
      : AppBar(title: title == null ? null : Text(title!), actions: actions);

  Widget _compact(BuildContext context) => Scaffold(
    appBar: _appBar(),
    body: body,
    floatingActionButton: floatingActionButton,
    bottomNavigationBar: Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        // No padding of its own: a status that shows nothing takes no room. A Wrap, so that
        // several statuses (not encrypted, the AI origin) take two lines rather than overflow.
        Wrap(
          alignment: WrapAlignment.center,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: status,
        ),
        NavigationBar(
          selectedIndex: selectedIndex,
          onDestinationSelected: onDestinationSelected,
          destinations: [
            for (final d in destinations)
              NavigationDestination(
                icon: Icon(d.icon),
                selectedIcon: Icon(d.selectedIcon),
                label: d.label,
              ),
          ],
        ),
      ],
    ),
  );

  Widget _medium(BuildContext context) => Scaffold(
    appBar: _appBar(),
    floatingActionButton: floatingActionButton,
    body: Row(
      children: [
        Column(
          children: [
            Expanded(
              child: _scrolling(
                NavigationRail(
                  selectedIndex: selectedIndex,
                  onDestinationSelected: onDestinationSelected,
                  labelType: NavigationRailLabelType.all,
                  destinations: [
                    for (final d in destinations)
                      NavigationRailDestination(
                        icon: Icon(d.icon),
                        selectedIcon: Icon(d.selectedIcon),
                        label: Text(d.label),
                      ),
                  ],
                ),
              ),
            ),
            ...status,
          ],
        ),
        const VerticalDivider(width: 1),
        Expanded(child: body),
      ],
    ),
  );

  /// child at least as high as the space it gets, scrolling when it needs more.
  Widget _scrolling(Widget child) => LayoutBuilder(
    builder: (context, constraints) => SingleChildScrollView(
      child: ConstrainedBox(
        constraints: BoxConstraints(minHeight: constraints.maxHeight),
        child: IntrinsicHeight(child: child),
      ),
    ),
  );

  Widget _expanded(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return Scaffold(
      appBar: _appBar(),
      floatingActionButton: floatingActionButton,
      body: Row(
        children: [
          Material(
            key: const Key('sfm.sidebar'),
            color: scheme.surfaceContainerLow,
            child: SizedBox(
              width: 264,
              child: Column(
                children: [
                  Expanded(
                    child: ListView(
                      padding: const EdgeInsets.only(top: SfmTokens.space3),
                      children: [
                        for (final (i, d) in destinations.indexed)
                          Padding(
                            padding: const EdgeInsets.symmetric(
                              horizontal: SfmTokens.space3,
                              vertical: 2,
                            ),
                            child: ListTile(
                              leading: Icon(i == selectedIndex ? d.selectedIcon : d.icon),
                              title: Text(d.label),
                              selected: i == selectedIndex,
                              selectedTileColor: scheme.secondaryContainer,
                              selectedColor: scheme.onSecondaryContainer,
                              shape: const StadiumBorder(),
                              onTap: () => onDestinationSelected(i),
                            ),
                          ),
                      ],
                    ),
                  ),
                  ...status,
                  const SizedBox(height: SfmTokens.space3),
                ],
              ),
            ),
          ),
          const VerticalDivider(width: 1),
          Expanded(child: body),
        ],
      ),
    );
  }
}
