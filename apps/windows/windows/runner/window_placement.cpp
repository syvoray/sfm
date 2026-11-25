// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

#include "window_placement.h"

namespace {

constexpr wchar_t kValueName[] = L"WindowPlacement";

// A saved size below this is refused: it is a mistake, not a choice.
constexpr LONG kMinimumWidth = 480;
constexpr LONG kMinimumHeight = 360;

}  // namespace

void SaveWindowPlacement(HWND window, const wchar_t* key) {
  WINDOWPLACEMENT placement = {};
  placement.length = static_cast<UINT>(sizeof(placement));
  if (!::GetWindowPlacement(window, &placement)) {
    return;
  }
  ::RegSetKeyValueW(HKEY_CURRENT_USER, key, kValueName, REG_BINARY, &placement,
                    static_cast<DWORD>(sizeof(placement)));
}

bool RestoreWindowPlacement(HWND window, const wchar_t* key) {
  WINDOWPLACEMENT placement = {};
  DWORD size = static_cast<DWORD>(sizeof(placement));
  if (::RegGetValueW(HKEY_CURRENT_USER, key, kValueName, RRF_RT_REG_BINARY, nullptr,
                     &placement, &size) != ERROR_SUCCESS ||
      size != sizeof(placement) || placement.length != sizeof(placement)) {
    return false;
  }
  const RECT& normal = placement.rcNormalPosition;
  if (normal.right - normal.left < kMinimumWidth ||
      normal.bottom - normal.top < kMinimumHeight) {
    return false;
  }
  const bool maximized = placement.showCmd == SW_SHOWMAXIMIZED;
  // Hidden until Flutter's first frame. Windows brings a position that fell outside every
  // monitor back onto one.
  placement.showCmd = SW_HIDE;
  placement.flags = 0;
  ::SetWindowPlacement(window, &placement);
  return maximized;
}
