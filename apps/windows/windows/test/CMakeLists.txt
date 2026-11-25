# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# The runner helpers with their tests, outside Flutter's build:
#   cmake -S windows/test -B <build> && cmake --build <build> --config Release
#   ctest --test-dir <build> -C Release
cmake_minimum_required(VERSION 3.14)
project(runner_tests LANGUAGES CXX)

add_executable(runner_tests
  "runner_tests.cpp"
  "../runner/dropped_files.cpp"
  "../runner/shell_reveal.cpp"
  "../runner/utils.cpp"
  "../runner/window_placement.cpp"
  # utils.cpp, here for Utf8FromUtf16, includes the engine's flutter_windows.h.
  "stubs/flutter_windows_stub.cpp"
)
target_include_directories(runner_tests PRIVATE stubs)
target_compile_features(runner_tests PRIVATE cxx_std_17)
target_compile_options(runner_tests PRIVATE /W4 /wd4100 /EHsc)
target_compile_definitions(runner_tests PRIVATE NOMINMAX UNICODE _UNICODE)
target_link_libraries(runner_tests PRIVATE shell32 ole32 advapi32)

enable_testing()
add_test(NAME runner_tests COMMAND runner_tests)
