// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../l10n/sfm_localizations.dart';
import '../../widgets/form_column.dart';
import '../../widgets/system_back.dart';
import '../error_messages.dart';

/// The server's address and HTTPS or HTTP; the session then decides between /setup and /login.
/// With ?add=1 (from Settings) a back button returns to /settings.
class ConnectScreen extends ConsumerStatefulWidget {
  const ConnectScreen({super.key});

  @override
  ConsumerState<ConnectScreen> createState() => _ConnectScreenState();
}

class _ConnectScreenState extends ConsumerState<ConnectScreen> {
  final _address = TextEditingController();
  var _https = true;
  var _busy = false;
  String? _error;

  /// "http://" or "https://" at the start of the address (it wins over the switch).
  static final _typedScheme = RegExp(r'^\s*(https?)://', caseSensitive: false);

  @override
  void initState() {
    super.initState();
    _address.addListener(_followTypedScheme);
  }

  @override
  void dispose() {
    _address.dispose();
    super.dispose();
  }

  /// A scheme typed in the address is the one used, so the switch, and the warning under it,
  /// follow it.
  void _followTypedScheme() {
    final typed = _typedScheme.firstMatch(_address.text)?[1]?.toLowerCase();
    if (typed != null && (typed == 'https') != _https) {
      setState(() => _https = typed == 'https');
    }
  }

  /// The switch also rewrites a typed scheme, which would otherwise win over it.
  void _chooseScheme(bool https) {
    setState(() => _https = https);
    final typed = _typedScheme.firstMatch(_address.text);
    if (typed != null) {
      _address.text = '${https ? 'https' : 'http'}://${_address.text.substring(typed.end)}';
    }
  }

  Future<void> _connect() async {
    final l10n = SfmLocalizations.of(context);
    final Uri baseUrl;
    try {
      baseUrl = parseServerAddress(_address.text, https: _https); // no network yet
    } on ConnectionFailure catch (failure) {
      setState(() => _error = messageForConnection(l10n, failure));
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await ref.read(sessionControllerProvider.notifier).connect(baseUrl);
      if (mounted) {
        context.go('/home'); // the session sends it on to /setup or /login
      }
    } on Exception catch (e) {
      if (mounted) {
        setState(() => _error = messageForError(l10n, e));
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final adding = GoRouterState.of(context).uri.queryParameters['add'] == '1';
    return SystemBack(
      onBack: adding ? () => context.go('/settings') : null,
      child: Scaffold(
        appBar: AppBar(
          automaticallyImplyLeading: false,
          leading: adding ? BackButton(onPressed: () => context.go('/settings')) : null,
          title: Text(l10n.connectTitle),
        ),
        body: FormColumn(
          children: [
            TextField(
              key: const Key('connect.address'),
              controller: _address,
              enabled: !_busy,
              autofocus: true,
              autocorrect: false,
              keyboardType: TextInputType.url,
              textInputAction: TextInputAction.go,
              onSubmitted: (_) => _connect(),
              decoration: InputDecoration(
                labelText: l10n.connectAddressLabel,
                hintText: l10n.connectAddressHint,
              ),
            ),
            SegmentedButton<bool>(
              key: const Key('connect.scheme'),
              segments: [
                ButtonSegment(
                  value: true,
                  icon: const Icon(Icons.lock_outline),
                  label: Text(l10n.connectSecure),
                ),
                ButtonSegment(
                  value: false,
                  icon: const Icon(Icons.lock_open),
                  label: Text(l10n.connectInsecure),
                ),
              ],
              selected: {_https},
              onSelectionChanged: _busy ? null : (selection) => _chooseScheme(selection.single),
            ),
            if (!_https)
              SfmBanner(
                message: l10n.connectHttpWarning,
                tone: SfmTone.warning,
                icon: Icons.warning_amber,
              ),
            if (_error case final error?) ErrorBanner(error),
            BusyButton(
              key: const Key('connect.submit'),
              label: l10n.connectSubmit,
              busy: _busy,
              onPressed: _connect,
            ),
          ],
        ),
      ),
    );
  }
}
