// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

#ifndef RUNNER_DROPPED_URIS_H_
#define RUNNER_DROPPED_URIS_H_

#include <gtk/gtk.h>

// Receives the local paths of a drop: NULL-terminated, valid during the call, freed by the
// caller.
typedef void (*SfmDropCallback)(gchar** paths, gpointer user_data);

// Local paths of the file:// URIs; a host other than empty or localhost, or a path that is not
// UTF-8, is left out. Free with g_strfreev.
gchar** sfm_paths_from_uris(gchar** uris);

// Makes |widget| a drop target for files; |callback| receives their local paths.
void sfm_accept_file_drops(GtkWidget* widget, SfmDropCallback callback, gpointer user_data);

#endif  // RUNNER_DROPPED_URIS_H_
