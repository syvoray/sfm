// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

#include "dropped_uris.h"

namespace {

struct DropTarget {
  SfmDropCallback callback;
  gpointer user_data;
};

void drop_target_free(gpointer data, GClosure* closure) {
  g_free(data);
}

// GTK_DEST_DEFAULT_ALL makes GTK finish the drag once this handler returns: finishing it here
// too would finish the drop twice.
void on_drag_data_received(GtkWidget* widget, GdkDragContext* context, gint x, gint y,
                           GtkSelectionData* data, guint info, guint time,
                           gpointer user_data) {
  auto* target = static_cast<DropTarget*>(user_data);
  g_auto(GStrv) uris = gtk_selection_data_get_uris(data);
  g_auto(GStrv) paths = sfm_paths_from_uris(uris);
  if (paths[0] != nullptr) {
    target->callback(paths, target->user_data);
  }
}

}  // namespace

gchar** sfm_paths_from_uris(gchar** uris) {
  GPtrArray* paths = g_ptr_array_new();
  for (gchar** uri = uris; uri != nullptr && *uri != nullptr; ++uri) {
    g_autofree gchar* host = nullptr;
    gchar* path = g_filename_from_uri(*uri, &host, nullptr);
    if (path == nullptr) {
      continue;  // not a file:// URI
    }
    if (host != nullptr && host[0] != '\0' && g_strcmp0(host, "localhost") != 0) {
      g_free(path);  // a file on another machine
      continue;
    }
    // Dart reads the channel's strings as UTF-8: a path in another encoding would fail the whole
    // message, the other files with it, and Dart could not open that file anyway.
    if (!g_utf8_validate(path, -1, nullptr)) {
      g_free(path);
      continue;
    }
    g_ptr_array_add(paths, path);
  }
  g_ptr_array_add(paths, nullptr);
  return reinterpret_cast<gchar**>(g_ptr_array_free(paths, FALSE));
}

void sfm_accept_file_drops(GtkWidget* widget, SfmDropCallback callback, gpointer user_data) {
  gtk_drag_dest_set(widget, GTK_DEST_DEFAULT_ALL, nullptr, 0, GDK_ACTION_COPY);
  gtk_drag_dest_add_uri_targets(widget);
  DropTarget* target = g_new0(DropTarget, 1);
  target->callback = callback;
  target->user_data = user_data;
  g_signal_connect_data(widget, "drag-data-received", G_CALLBACK(on_drag_data_received), target,
                        drop_target_free, static_cast<GConnectFlags>(0));
}
