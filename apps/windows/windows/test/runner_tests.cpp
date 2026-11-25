// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
//
// Tests for the runner helpers. Built and run by apps/tool/native-tests.sh on Windows.

#include <windows.h>

#include <shlobj.h>

#include <cstdio>
#include <string>
#include <vector>

#include "../runner/dropped_files.h"
#include "../runner/shell_reveal.h"
#include "../runner/window_placement.h"

static int failures = 0;
#define EXPECT(cond)                                                    \
  do {                                                                  \
    if (!(cond)) {                                                      \
      std::printf("FAIL line %d: %s\n", __LINE__, #cond);               \
      ++failures;                                                       \
    }                                                                   \
  } while (0)

// A WM_DROPFILES payload as Explorer builds it: DROPFILES, then wide paths, then an empty one.
static HDROP MakeDrop(const std::vector<std::wstring>& paths) {
  size_t chars = 1;
  for (const auto& path : paths) chars += path.size() + 1;
  HGLOBAL memory = ::GlobalAlloc(GHND, sizeof(DROPFILES) + chars * sizeof(wchar_t));
  auto* drop = static_cast<DROPFILES*>(::GlobalLock(memory));
  drop->pFiles = sizeof(DROPFILES);
  drop->fWide = TRUE;
  auto* cursor = reinterpret_cast<wchar_t*>(reinterpret_cast<BYTE*>(drop) + sizeof(DROPFILES));
  for (const auto& path : paths) {
    for (wchar_t c : path) *cursor++ = c;
    *cursor++ = L'\0';
  }
  *cursor = L'\0';
  ::GlobalUnlock(memory);
  return static_cast<HDROP>(memory);
}

static HWND HiddenWindow() {
  return ::CreateWindowExW(0, L"STATIC", L"sfm-test", WS_OVERLAPPEDWINDOW, 100, 100, 800, 600,
                           nullptr, nullptr, ::GetModuleHandleW(nullptr), nullptr);
}

static void TestDroppedPathsAreUtf8() {
  auto paths =
      DroppedFilePaths(MakeDrop({L"C:\\Docs\\Relat\u00f3rio final.pdf", L"C:\\Docs\\Fotos"}));
  EXPECT(paths.size() == 2);
  EXPECT(paths[0] == "C:\\Docs\\Relat\xc3\xb3rio final.pdf");
  EXPECT(paths[1] == "C:\\Docs\\Fotos");
}

static void TestPlacementRoundTrip() {
  const std::wstring key =
      L"Software\\Syvoray\\SFM-test-" + std::to_wstring(::GetCurrentProcessId());
  HWND first = HiddenWindow();
  ::SetWindowPos(first, nullptr, 120, 140, 1024, 700, SWP_NOZORDER | SWP_NOACTIVATE);
  SaveWindowPlacement(first, key.c_str());
  HWND second = HiddenWindow();
  EXPECT(!RestoreWindowPlacement(second, key.c_str()));  // not maximized
  RECT rect;
  ::GetWindowRect(second, &rect);
  EXPECT(rect.right - rect.left == 1024 && rect.bottom - rect.top == 700);
  EXPECT(!::IsWindowVisible(second));  // stays hidden until Flutter's first frame
  ::DestroyWindow(first);
  ::DestroyWindow(second);
  ::RegDeleteTreeW(HKEY_CURRENT_USER, key.c_str());
}

static void TestTinyOrMissingPlacementIsIgnored() {
  const std::wstring key =
      L"Software\\Syvoray\\SFM-test-tiny-" + std::to_wstring(::GetCurrentProcessId());
  HWND window = HiddenWindow();
  EXPECT(!RestoreWindowPlacement(window, key.c_str()));  // nothing stored
  ::SetWindowPos(window, nullptr, 0, 0, 100, 80, SWP_NOZORDER | SWP_NOACTIVATE);
  SaveWindowPlacement(window, key.c_str());
  ::SetWindowPos(window, nullptr, 0, 0, 900, 600, SWP_NOZORDER | SWP_NOACTIVATE);
  RestoreWindowPlacement(window, key.c_str());
  RECT rect;
  ::GetWindowRect(window, &rect);
  EXPECT(rect.right - rect.left == 900);  // a 100x80 placement is refused
  ::DestroyWindow(window);
  ::RegDeleteTreeW(HKEY_CURRENT_USER, key.c_str());
}

static void TestRevealRefusesMissingFile() {
  EXPECT(!RevealInExplorer(L"C:\\nonexistent-sfm\\x.pdf"));
  EXPECT(Utf16FromUtf8("Relat\xc3\xb3rio") == L"Relat\u00f3rio");
}

int main() {
  ::CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);
  TestDroppedPathsAreUtf8();
  TestPlacementRoundTrip();
  TestTinyOrMissingPlacementIsIgnored();
  TestRevealRefusesMissingFile();
  ::CoUninitialize();
  if (failures > 0) {
    std::printf("FAILED: %d expectation(s)\n", failures);
    return 1;
  }
  std::printf("PASS\n");
  return 0;
}
