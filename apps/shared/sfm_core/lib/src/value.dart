// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// Value semantics for the immutable types of sfm_core: equality, hash and description over a
/// type's fields, with lists, sets and maps compared element by element and dates by instant (a
/// date in UTC equals the same moment in local time).
library;

bool fieldsEqual(Map<String, Object?> a, Map<String, Object?> b) => _equal(a, b);

int fieldsHash(Map<String, Object?> fields) => _hash(fields);

/// `Type(field: value, ...)`.
String describe(String type, Map<String, Object?> fields) =>
    '$type(${[for (final MapEntry(:key, :value) in fields.entries) '$key: $value'].join(', ')})';

bool _equal(Object? a, Object? b) {
  if (a is DateTime && b is DateTime) {
    return a.isAtSameMomentAs(b);
  }
  if (a is Map && b is Map) {
    return a.length == b.length &&
        a.entries.every((e) => b.containsKey(e.key) && _equal(e.value, b[e.key]));
  }
  if (a is List && b is List) {
    if (a.length != b.length) {
      return false;
    }
    for (var i = 0; i < a.length; i++) {
      if (!_equal(a[i], b[i])) {
        return false;
      }
    }
    return true;
  }
  if (a is Set && b is Set) {
    return a.length == b.length && a.every(b.contains);
  }
  return a == b;
}

// DateTime.hashCode depends on the instant only, as _equal does.
int _hash(Object? value) => switch (value) {
  Map() => Object.hashAllUnordered(value.entries.map((e) => Object.hash(e.key, _hash(e.value)))),
  List() => Object.hashAll(value.map(_hash)),
  Set() => Object.hashAllUnordered(value.map(_hash)),
  _ => value.hashCode,
};
