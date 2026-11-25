#include "flutter_window.h"

#include <flutter/standard_method_codec.h>

#include <optional>
#include <string>
#include <utility>
#include <variant>
#include <vector>

#include "dropped_files.h"
#include "flutter/generated_plugin_registrant.h"
#include "shell_reveal.h"
#include "window_placement.h"

FlutterWindow::FlutterWindow(const flutter::DartProject& project)
    : project_(project) {}

FlutterWindow::~FlutterWindow() {}

bool FlutterWindow::OnCreate() {
  if (!Win32Window::OnCreate()) {
    return false;
  }

  RECT frame = GetClientArea();

  // The size here must match the window dimensions to avoid unnecessary surface
  // creation / destruction in the startup path.
  flutter_controller_ = std::make_unique<flutter::FlutterViewController>(
      frame.right - frame.left, frame.bottom - frame.top, project_);
  // Ensure that basic setup of the controller was successful.
  if (!flutter_controller_->engine() || !flutter_controller_->view()) {
    return false;
  }
  RegisterPlugins(flutter_controller_->engine());

  channel_ = std::make_unique<flutter::MethodChannel<flutter::EncodableValue>>(
      flutter_controller_->engine()->messenger(), "com.syvoray.sfm/native",
      &flutter::StandardMethodCodec::GetInstance());
  channel_->SetMethodCallHandler(
      [](const flutter::MethodCall<flutter::EncodableValue>& call,
         std::unique_ptr<flutter::MethodResult<flutter::EncodableValue>> result) {
        if (call.method_name() != "reveal") {
          result->NotImplemented();
          return;
        }
        const std::string* path = nullptr;
        if (const auto* arguments = std::get_if<flutter::EncodableMap>(call.arguments())) {
          const auto entry = arguments->find(flutter::EncodableValue("path"));
          if (entry != arguments->end()) {
            path = std::get_if<std::string>(&entry->second);
          }
        }
        if (path == nullptr) {
          result->Error("bad_arguments", "reveal needs a path");
          return;
        }
        result->Success(flutter::EncodableValue(RevealInExplorer(Utf16FromUtf8(*path))));
      });
  // Files dragged from Explorer arrive as WM_DROPFILES (see MessageHandler).
  DragAcceptFiles(GetHandle(), TRUE);

  SetChildContent(flutter_controller_->view()->GetNativeWindow());

  // Shown on the first frame, maximized if it was when the app last closed.
  flutter_controller_->engine()->SetNextFrameCallback([&]() {
    ::ShowWindow(GetHandle(), show_maximized_ ? SW_SHOWMAXIMIZED : SW_SHOWNORMAL);
  });

  // Flutter can complete the first frame before the "show window" callback is
  // registered. The following call ensures a frame is pending to ensure the
  // window is shown. It is a no-op if the first frame hasn't completed yet.
  flutter_controller_->ForceRedraw();

  return true;
}

void FlutterWindow::OnDestroy() {
  channel_ = nullptr;
  if (flutter_controller_) {
    flutter_controller_ = nullptr;
  }

  Win32Window::OnDestroy();
}

LRESULT
FlutterWindow::MessageHandler(HWND hwnd, UINT const message,
                              WPARAM const wparam,
                              LPARAM const lparam) noexcept {
  // Give Flutter, including plugins, an opportunity to handle window messages.
  if (flutter_controller_) {
    std::optional<LRESULT> result =
        flutter_controller_->HandleTopLevelWindowProc(hwnd, message, wparam,
                                                      lparam);
    if (result) {
      return *result;
    }
  }

  switch (message) {
    case WM_FONTCHANGE:
      flutter_controller_->engine()->ReloadSystemFonts();
      break;
    case WM_DROPFILES: {
      std::vector<std::string> paths = DroppedFilePaths(reinterpret_cast<HDROP>(wparam));
      if (!paths.empty() && channel_) {
        flutter::EncodableList list;
        for (auto& path : paths) {
          list.emplace_back(std::move(path));
        }
        channel_->InvokeMethod(
            "filesDropped",
            std::make_unique<flutter::EncodableValue>(flutter::EncodableMap{
                {flutter::EncodableValue("paths"), flutter::EncodableValue(std::move(list))}}));
      }
      return 0;
    }
    case WM_CLOSE:
      SaveWindowPlacement(hwnd);
      break;
  }

  return Win32Window::MessageHandler(hwnd, message, wparam, lparam);
}
