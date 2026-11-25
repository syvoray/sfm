// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

#ifndef RUNNER_WINDOW_STATE_H_
#define RUNNER_WINDOW_STATE_H_

#include <gtk/gtk.h>

typedef struct {
  gint width;
  gint height;
  gint x;
  gint y;
  gboolean has_position;
  gboolean maximized;
} SfmWindowState;

// <user config dir>/com.syvoray.sfm/window.ini; free with g_free.
gchar* sfm_window_state_path(void);

// FALSE, leaving |state| untouched, when the file is missing, unreadable or holds a size outside
// 480x360 .. 16384x16384.
gboolean sfm_window_state_load(const gchar* path, SfmWindowState* state);

// Writes |state| to |path|, creating its folder with mode 0700.
gboolean sfm_window_state_save(const gchar* path, const SfmWindowState* state);

// Applies the saved state before the window is shown and saves it again on delete-event.
void sfm_window_state_attach(GtkWindow* window);

#endif  // RUNNER_WINDOW_STATE_H_
