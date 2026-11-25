// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

#ifndef RUNNER_DROPPED_FILES_H_
#define RUNNER_DROPPED_FILES_H_

#include <windows.h>

#include <shellapi.h>

#include <string>
#include <vector>

/// The UTF-8 paths carried by a WM_DROPFILES message; releases |drop|.
std::vector<std::string> DroppedFilePaths(HDROP drop);

#endif  // RUNNER_DROPPED_FILES_H_
