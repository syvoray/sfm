// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// The fake SFM server the tests of the apps use: the same API in memory or on a socket.
library;

export 'src/testing/fake_accounts.dart' show FakeAccount;
export 'src/testing/fake_ai.dart' show fakeAiPresets, fakeDiscoverable;
export 'src/testing/fake_ask.dart' show FakeAskScript;
export 'src/testing/fake_files.dart' show FakeNode, onePixelPng;
export 'src/testing/fake_insights.dart' show fakeTaxonomy;
export 'src/testing/fake_notes.dart' show FakeNote;
export 'src/testing/fake_search.dart' show FakeChunk, fakeIndexReady;
export 'src/testing/fake_server.dart' show FakeCaller, FakeRequest, FakeResponse, SfmFakeServer;
