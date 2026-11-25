// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
//
// Tests for the runner helpers that need no display. Run by apps/tool/native-tests.sh on Linux.

#include <glib/gstdio.h>

#include "../runner/dropped_uris.h"
#include "../runner/window_state.h"

static void test_paths_from_uris_keeps_local_files_only() {
  const gchar* uris[] = {"file:///home/ana/My%20Docs/a.pdf",
                         "https://example.org/x",
                         "file://localhost/tmp/b.txt",
                         "file://otherhost/tmp/c.txt",
                         "file:///tmp/pasta/",
                         nullptr};
  g_auto(GStrv) paths = sfm_paths_from_uris(const_cast<gchar**>(uris));
  g_assert_cmpuint(g_strv_length(paths), ==, 3);
  g_assert_cmpstr(paths[0], ==, "/home/ana/My Docs/a.pdf");
  g_assert_cmpstr(paths[1], ==, "/tmp/b.txt");
  g_assert_cmpstr(paths[2], ==, "/tmp/pasta/");
}

// %E9 is an e with an acute accent in Latin-1, %C3%A9 the same in UTF-8: only the second reaches
// Dart, and the drop goes on.
static void test_paths_from_uris_skips_paths_that_are_not_utf8() {
  const gchar* uris[] = {"file:///home/ana/caf%E9.txt", "file:///home/ana/caf%C3%A9.txt", nullptr};
  g_auto(GStrv) paths = sfm_paths_from_uris(const_cast<gchar**>(uris));
  g_assert_cmpuint(g_strv_length(paths), ==, 1);
  g_assert_cmpstr(paths[0], ==, "/home/ana/caf\xc3\xa9.txt");
}

static void test_paths_from_uris_accepts_null() {
  g_auto(GStrv) paths = sfm_paths_from_uris(nullptr);
  g_assert_nonnull(paths);
  g_assert_cmpuint(g_strv_length(paths), ==, 0);
}

static void test_window_state_round_trip() {
  g_autofree gchar* dir = g_dir_make_tmp("sfm-window-XXXXXX", nullptr);
  g_autofree gchar* path = g_build_filename(dir, "nested", "window.ini", nullptr);
  SfmWindowState saved = {1024, 700, 40, 60, TRUE, TRUE};
  g_assert_true(sfm_window_state_save(path, &saved));
  SfmWindowState loaded = {};
  g_assert_true(sfm_window_state_load(path, &loaded));
  g_assert_cmpint(loaded.width, ==, 1024);
  g_assert_cmpint(loaded.height, ==, 700);
  g_assert_cmpint(loaded.x, ==, 40);
  g_assert_cmpint(loaded.y, ==, 60);
  g_assert_true(loaded.has_position);
  g_assert_true(loaded.maximized);
}

static void test_window_state_without_position() {
  g_autofree gchar* dir = g_dir_make_tmp("sfm-window-XXXXXX", nullptr);
  g_autofree gchar* path = g_build_filename(dir, "window.ini", nullptr);
  SfmWindowState saved = {900, 600, 0, 0, FALSE, FALSE};
  g_assert_true(sfm_window_state_save(path, &saved));
  SfmWindowState loaded = {};
  g_assert_true(sfm_window_state_load(path, &loaded));
  g_assert_false(loaded.has_position);
  g_assert_false(loaded.maximized);
}

static void test_window_state_rejects_missing_and_absurd() {
  g_autofree gchar* dir = g_dir_make_tmp("sfm-window-XXXXXX", nullptr);
  g_autofree gchar* path = g_build_filename(dir, "window.ini", nullptr);
  SfmWindowState state = {1, 2, 3, 4, TRUE, TRUE};
  g_assert_false(sfm_window_state_load(path, &state));
  g_assert_cmpint(state.width, ==, 1);  // untouched
  SfmWindowState tiny = {10, 10, 0, 0, FALSE, FALSE};
  g_assert_true(sfm_window_state_save(path, &tiny));
  g_assert_false(sfm_window_state_load(path, &state));
  SfmWindowState huge = {40000, 800, 0, 0, FALSE, FALSE};
  g_assert_true(sfm_window_state_save(path, &huge));
  g_assert_false(sfm_window_state_load(path, &state));
  g_assert_true(g_file_set_contents(path, "not an ini file", -1, nullptr));
  g_assert_false(sfm_window_state_load(path, &state));
}

static void test_window_state_path_is_under_the_app_id() {
  g_autofree gchar* path = sfm_window_state_path();
  g_assert_true(g_str_has_suffix(path, "/com.syvoray.sfm/window.ini"));
}

int main(int argc, char** argv) {
  g_test_init(&argc, &argv, nullptr);
  g_test_add_func("/drop/local-files-only", test_paths_from_uris_keeps_local_files_only);
  g_test_add_func("/drop/not-utf8", test_paths_from_uris_skips_paths_that_are_not_utf8);
  g_test_add_func("/drop/null", test_paths_from_uris_accepts_null);
  g_test_add_func("/window/round-trip", test_window_state_round_trip);
  g_test_add_func("/window/without-position", test_window_state_without_position);
  g_test_add_func("/window/rejects", test_window_state_rejects_missing_and_absurd);
  g_test_add_func("/window/path", test_window_state_path_is_under_the_app_id);
  return g_test_run();
}
