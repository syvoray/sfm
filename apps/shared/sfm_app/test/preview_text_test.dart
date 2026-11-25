// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_app/src/preview/text_preview.dart';

void main() {
  test('text goes in pieces of whole lines, and a long line is cut', () {
    expect(textPieces('ab\ncd\nef', size: 5), ['ab\ncd', 'ef']);
    expect(textPieces('abcdefg\nhi', size: 3), ['abc', 'def', 'g', 'hi']);
    expect(textPieces('a\n\nb', size: 10), ['a\n\nb']);
    expect(textPieces('ab\ncd', size: 4), ['ab', 'cd']); // the newline counts
    expect(textPieces('abcd', size: 3), ['abc', 'd']); // one past the size is cut
    expect(textPieces('', size: 10), isEmpty);
    expect(textPieces('x' * 10000).map((p) => p.length), [4096, 4096, 1808]);
  });
}
