# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# The runner helpers with their tests, outside Flutter's build; none opens a window, so no
# display is needed:
#   cmake -S linux/test -B <build> && cmake --build <build> && ctest --test-dir <build>
cmake_minimum_required(VERSION 3.13)
project(sfm_native_tests LANGUAGES CXX)

find_package(PkgConfig REQUIRED)
pkg_check_modules(GTK REQUIRED IMPORTED_TARGET gtk+-3.0)

add_executable(native_tests
  "native_tests.cc"
  "../runner/dropped_uris.cc"
  "../runner/window_state.cc"
)
# As the runner: C++14, every warning an error.
target_compile_features(native_tests PRIVATE cxx_std_14)
target_compile_options(native_tests PRIVATE -Wall -Werror)
target_link_libraries(native_tests PRIVATE PkgConfig::GTK)

enable_testing()
add_test(NAME native_tests COMMAND native_tests)
