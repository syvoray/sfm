// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

/// Submits the trimmed text; a blank submission does nothing.
class SfmSearchField extends StatefulWidget {
  const SfmSearchField({
    super.key,
    required this.hintText,
    this.onSubmitted,
    this.onChanged,
    this.controller,
    this.autofocus = false,
  });

  final String hintText;
  final ValueChanged<String>? onSubmitted;
  final ValueChanged<String>? onChanged;
  final TextEditingController? controller;
  final bool autofocus;

  @override
  State<SfmSearchField> createState() => _SfmSearchFieldState();
}

class _SfmSearchFieldState extends State<SfmSearchField> {
  @override
  Widget build(BuildContext context) => TextField(
    controller: widget.controller,
    autofocus: widget.autofocus,
    textInputAction: TextInputAction.search,
    decoration: InputDecoration(
      hintText: widget.hintText,
      prefixIcon: const Icon(Icons.search),
      border: const OutlineInputBorder(
        borderRadius: BorderRadius.all(Radius.circular(28)),
        borderSide: BorderSide.none,
      ),
    ),
    onChanged: widget.onChanged,
    onSubmitted: (text) {
      final query = text.trim();
      if (query.isNotEmpty) {
        widget.onSubmitted?.call(query);
      }
    },
  );
}
