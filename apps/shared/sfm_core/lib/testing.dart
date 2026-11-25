// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// Fakes of sfm_core for the tests of the apps.
library;

export 'src/testing/fake_platform_services.dart'
    show FakeBackgroundTransfers, FakePlatformServices, fakeCapabilities;
export 'src/testing/fake_voice.dart' show FakeVoicePlayer, FakeVoiceRecorder;
export 'src/testing/memory_local_cache.dart' show MemoryLocalCache;
