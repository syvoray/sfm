// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

#include "window_state.h"

namespace {

constexpr gchar kAppId[] = "com.syvoray.sfm";
constexpr gchar kGroup[] = "window";
constexpr gint kMinimumWidth = 480;
constexpr gint kMinimumHeight = 360;
constexpr gint kMaximumSide = 16384;
constexpr gint kDefaultWidth = 1280;
constexpr gint kDefaultHeight = 720;

// Wayland does not let a client choose where its window goes: positions are X11 only.
gboolean is_x11() {
  GdkDisplay* display = gdk_display_get_default();
  return display != nullptr && g_strcmp0(G_OBJECT_TYPE_NAME(display), "GdkX11Display") == 0;
}

gboolean read_integer(GKeyFile* file, const gchar* key, gint* value) {
  g_autoptr(GError) error = nullptr;
  const gint read = g_key_file_get_integer(file, kGroup, key, &error);
  if (error != nullptr) {
    return FALSE;
  }
  *value = read;
  return TRUE;
}

// Saves the window's state when it is about to close; FALSE lets it close.
gboolean on_delete(GtkWidget* widget, GdkEvent* event, gpointer user_data) {
  GtkWindow* window = GTK_WINDOW(widget);
  g_autofree gchar* path = sfm_window_state_path();
  SfmWindowState state = {kDefaultWidth, kDefaultHeight, 0, 0, FALSE, FALSE};
  if (gtk_window_is_maximized(window)) {
    // GTK 3 does not tell the size before maximizing: keep the one saved last time.
    sfm_window_state_load(path, &state);
    state.maximized = TRUE;
  } else {
    gtk_window_get_size(window, &state.width, &state.height);
    if (is_x11()) {
      gtk_window_get_position(window, &state.x, &state.y);
      state.has_position = TRUE;
    }
  }
  sfm_window_state_save(path, &state);
  return FALSE;
}

}  // namespace

gchar* sfm_window_state_path(void) {
  return g_build_filename(g_get_user_config_dir(), kAppId, "window.ini", nullptr);
}

gboolean sfm_window_state_load(const gchar* path, SfmWindowState* state) {
  g_autoptr(GKeyFile) file = g_key_file_new();
  if (!g_key_file_load_from_file(file, path, G_KEY_FILE_NONE, nullptr)) {
    return FALSE;
  }
  SfmWindowState loaded = {};
  if (!read_integer(file, "width", &loaded.width) ||
      !read_integer(file, "height", &loaded.height) || loaded.width < kMinimumWidth ||
      loaded.height < kMinimumHeight || loaded.width > kMaximumSide ||
      loaded.height > kMaximumSide) {
    return FALSE;
  }
  loaded.has_position =
      read_integer(file, "x", &loaded.x) && read_integer(file, "y", &loaded.y);
  if (!loaded.has_position) {
    loaded.x = 0;
    loaded.y = 0;
  }
  g_autoptr(GError) error = nullptr;
  loaded.maximized = g_key_file_get_boolean(file, kGroup, "maximized", &error);
  if (error != nullptr) {
    loaded.maximized = FALSE;
  }
  *state = loaded;
  return TRUE;
}

gboolean sfm_window_state_save(const gchar* path, const SfmWindowState* state) {
  g_autofree gchar* folder = g_path_get_dirname(path);
  if (g_mkdir_with_parents(folder, 0700) != 0) {
    return FALSE;
  }
  g_autoptr(GKeyFile) file = g_key_file_new();
  g_key_file_set_integer(file, kGroup, "width", state->width);
  g_key_file_set_integer(file, kGroup, "height", state->height);
  g_key_file_set_boolean(file, kGroup, "maximized", state->maximized);
  if (state->has_position) {
    g_key_file_set_integer(file, kGroup, "x", state->x);
    g_key_file_set_integer(file, kGroup, "y", state->y);
  }
  return g_key_file_save_to_file(file, path, nullptr);
}

void sfm_window_state_attach(GtkWindow* window) {
  g_autofree gchar* path = sfm_window_state_path();
  SfmWindowState state = {};
  if (sfm_window_state_load(path, &state)) {
    gtk_window_set_default_size(window, state.width, state.height);
    if (state.has_position && is_x11()) {
      gtk_window_move(window, state.x, state.y);
    }
    if (state.maximized) {
      gtk_window_maximize(window);
    }
  }
  g_signal_connect(window, "delete-event", G_CALLBACK(on_delete), nullptr);
}
