// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
//
// Stands in for the engine's flutter_windows.h in the runner tests: utils.cpp, built into them
// for Utf8FromUtf16, calls FlutterDesktopResyncOutputStreams from CreateAndAttachConsole.

#ifndef SFM_TEST_FLUTTER_WINDOWS_H_
#define SFM_TEST_FLUTTER_WINDOWS_H_

extern "C" void FlutterDesktopResyncOutputStreams();

#endif  // SFM_TEST_FLUTTER_WINDOWS_H_
