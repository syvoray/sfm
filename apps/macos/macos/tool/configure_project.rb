# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Configures macos/Runner.xcodeproj for SFM: native sources, localized strings and pt-BR.
# The bundle id and product name live in Runner/Configs/AppInfo.xcconfig.
# Safe to run any number of times. Usage: ruby tool/configure_project.rb [path/to/Runner.xcodeproj]
require 'xcodeproj'

SOURCES = %w[NativeBridge.swift DropWindow.swift AppMenu.swift SystemAccess.swift].freeze
STRINGS = %w[Localizable.strings InfoPlist.strings].freeze

project_path = ARGV[0] || File.expand_path('../Runner.xcodeproj', __dir__)
project = Xcodeproj::Project.open(project_path)
runner = project.targets.find { |t| t.name == 'Runner' } || abort('no Runner target')
tests = project.targets.find { |t| t.name == 'RunnerTests' }
group = project.main_group['Runner'] || abort('no Runner group')

project.root_object.known_regions = (project.root_object.known_regions + ['pt-BR']).uniq

SOURCES.each do |name|
  ref = group.files.find { |f| f.path == name } || group.new_reference(name)
  runner.source_build_phase.add_file_reference(ref, true)
end

STRINGS.each do |name|
  variant = group.children.find { |c| c.isa == 'PBXVariantGroup' && c.name == name } ||
            group.new_variant_group(name)
  %w[en pt-BR].each do |region|
    path = "#{region}.lproj/#{name}"
    next if variant.files.any? { |f| f.path == path }
    ref = variant.new_reference(path)
    ref.name = region
    ref.last_known_file_type = 'text.plist.strings'
  end
  runner.resources_build_phase.add_file_reference(variant, true)
end

tests&.build_configurations&.each do |config|
  config.build_settings['PRODUCT_BUNDLE_IDENTIFIER'] = 'com.syvoray.sfm.RunnerTests'
end

project.save
puts "configured #{project_path}"
