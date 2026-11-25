# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Sets manual distribution signing on the Release configurations of Runner and ShareExtension.
# Used by apps/tool/package-ios.sh on CI; the project changes it makes are never committed.
# Usage: ruby tool/sign_project.rb <team id> <app profile name> <extension profile name> [Runner.xcodeproj]
require 'xcodeproj'

team, app_profile, extension_profile, path = ARGV
abort('usage: sign_project.rb <team id> <app profile> <extension profile> [Runner.xcodeproj]') unless team && app_profile && extension_profile

project = Xcodeproj::Project.open(path || File.expand_path('../Runner.xcodeproj', __dir__))
{ 'Runner' => app_profile, 'ShareExtension' => extension_profile }.each do |name, profile|
  target = project.targets.find { |t| t.name == name } || abort("no #{name} target")
  target.build_configurations.select { |c| c.name == 'Release' }.each do |config|
    config.build_settings.merge!(
      'CODE_SIGN_STYLE' => 'Manual',
      'DEVELOPMENT_TEAM' => team,
      'CODE_SIGN_IDENTITY' => 'Apple Distribution',
      'PROVISIONING_PROFILE_SPECIFIER' => profile
    )
  end
end
project.save
