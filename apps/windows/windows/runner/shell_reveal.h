// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

#ifndef RUNNER_SHELL_REVEAL_H_
#define RUNNER_SHELL_REVEAL_H_

#include <string>

/// |utf8| in UTF-16; empty when it is not valid UTF-8.
std::wstring Utf16FromUtf8(const std::string& utf8);

/// Opens Explorer with the file selected; false when the path does not exist.
bool RevealInExplorer(const std::wstring& path);

#endif  // RUNNER_SHELL_REVEAL_H_
