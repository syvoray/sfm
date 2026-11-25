// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

#ifndef RUNNER_WINDOW_PLACEMENT_H_
#define RUNNER_WINDOW_PLACEMENT_H_

#include <windows.h>

/// The key, under HKEY_CURRENT_USER, that keeps the main window's placement.
constexpr wchar_t kWindowPlacementKey[] = L"Software\\Syvoray\\SFM";

/// Saves the size, position and maximized state of |window| under |key|.
void SaveWindowPlacement(HWND window, const wchar_t* key = kWindowPlacementKey);

/// Moves and sizes the still hidden |window|; true when it must be shown maximized.
bool RestoreWindowPlacement(HWND window, const wchar_t* key = kWindowPlacementKey);

#endif  // RUNNER_WINDOW_PLACEMENT_H_
