// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:math';

import 'package:dio/dio.dart';
import 'package:sfm_api/sfm_api.dart';

import '../mapping.dart';
import '../models.dart';
import 'local_address.dart';

enum ConnectionProblem { invalidAddress, httpNotAllowed, unreachable, notSfm, appTooOld }

/// Why a server cannot be added.
class ConnectionFailure implements Exception {
  const ConnectionFailure(this.problem, {this.minimumVersion});

  final ConnectionProblem problem;
  final String? minimumVersion; // for appTooOld

  @override
  String toString() =>
      'ConnectionFailure(${problem.name}${minimumVersion == null ? '' : ', $minimumVersion'})';
}

final _scheme = RegExp(r'^([a-zA-Z][a-zA-Z0-9+.-]*)://');
final _hostPort = RegExp(r'^(\[[0-9a-fA-F:.]+\]|[^\s/?#@:\[\]]+)(?::(\d{1,5}))?$');

/// What the user typed ("nas.local:8080", "https://files.example.com/") as a base URL with no path.
/// A scheme in the input wins over [https]. ConnectionFailure(invalidAddress) for anything that is
/// not host[:port] with an optional "/"; ConnectionFailure(httpNotAllowed) for http to a host that
/// is not local.
Uri parseServerAddress(String input, {required bool https}) {
  const invalid = ConnectionFailure(ConnectionProblem.invalidAddress);
  var text = input.trim();
  var scheme = https ? 'https' : 'http';
  final given = _scheme.firstMatch(text);
  if (given != null) {
    scheme = given[1]!.toLowerCase();
    text = text.substring(given.end);
  }
  if (text.endsWith('/')) {
    text = text.substring(0, text.length - 1);
  }
  final match = _hostPort.firstMatch(text);
  final port = match?[2] == null ? null : int.parse(match![2]!);
  if ((scheme != 'http' && scheme != 'https') ||
      match == null ||
      (port != null && (port < 1 || port > 65535))) {
    throw invalid;
  }
  final Uri uri;
  try {
    uri = Uri.parse('$scheme://${match[1]}');
  } on FormatException {
    throw invalid;
  }
  if (uri.host.isEmpty) {
    throw invalid;
  }
  if (scheme == 'http' && !isLocalAddress(uri.host)) {
    throw const ConnectionFailure(ConnectionProblem.httpNotAllowed);
  }
  return Uri(scheme: scheme, host: uri.host, port: port);
}

/// Numeric x.y.z comparison; anything after "-" or "+" is ignored.
bool versionAtLeast(String version, String minimum) {
  List<int> numbers(String v) =>
      v.split(RegExp('[-+]')).first.split('.').map((part) => int.tryParse(part) ?? 0).toList();
  final have = numbers(version);
  final need = numbers(minimum);
  for (var i = 0; i < max(have.length, need.length); i++) {
    final a = i < have.length ? have[i] : 0;
    final b = i < need.length ? need[i] : 0;
    if (a != b) {
      return a > b;
    }
  }
  return true;
}

/// GET /v1/server-info, then the version check. ConnectionFailure(unreachable | notSfm |
/// appTooOld): a network failure, a timeout or a server error is unreachable; any other answer
/// that is not the server-info of API v1 is notSfm.
Future<SfmServerInfo> probeServer(
  Uri baseUrl, {
  required String appVersion,
  HttpClientAdapter? adapter,
}) async {
  final ApiServerInfo info;
  try {
    info = await SfmApi.probe(baseUrl, adapter: adapter);
  } on SfmApiException catch (e) {
    throw ConnectionFailure(switch (e.kind) {
      SfmErrorKind.network ||
      SfmErrorKind.timeout ||
      SfmErrorKind.cancelled ||
      SfmErrorKind.rateLimited ||
      SfmErrorKind.unavailable ||
      SfmErrorKind.server => ConnectionProblem.unreachable,
      _ => ConnectionProblem.notSfm,
    });
  }
  if (!speaksApiV1(info)) {
    throw const ConnectionFailure(ConnectionProblem.notSfm);
  }
  if (!versionAtLeast(appVersion, info.minClientVersion)) {
    throw ConnectionFailure(ConnectionProblem.appTooOld, minimumVersion: info.minClientVersion);
  }
  return serverInfoFromApi(info);
}
