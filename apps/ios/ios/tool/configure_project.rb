# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Configures ios/Runner.xcodeproj for SFM: bundle ids, entitlements, pt-BR, the native plugin,
# the shared ShareInbox source and the ShareExtension target. Safe to run any number of times.
# Usage: ruby tool/configure_project.rb [path/to/Runner.xcodeproj]
require 'xcodeproj'

APP_ID = 'com.syvoray.sfm'
EXTENSION = 'ShareExtension'
DEPLOYMENT_TARGET = '15.0'

project_path = ARGV[0] || File.expand_path('../Runner.xcodeproj', __dir__)
project = Xcodeproj::Project.open(project_path)
runner = project.targets.find { |t| t.name == 'Runner' } || abort('no Runner target')
tests = project.targets.find { |t| t.name == 'RunnerTests' }

def group_at(parent, name)
  parent.children.find { |c| c.display_name == name && c.isa == 'PBXGroup' } ||
    parent.new_group(name, name)
end

def file_in(group, name)
  group.files.find { |f| f.path == name } || group.new_reference(name)
end

def variant_group(project, parent, name, regions)
  variant = parent.children.find { |c| c.isa == 'PBXVariantGroup' && c.name == name } ||
            parent.new_variant_group(name)
  regions.each do |region|
    path = "#{region}.lproj/#{name}"
    next if variant.files.any? { |f| f.path == path }
    ref = variant.new_reference(path)
    ref.name = region
    ref.last_known_file_type = 'text.plist.strings'
  end
  variant
end

def add_once(phase, ref)
  phase.add_file_reference(ref, true)
end

project.root_object.known_regions = (project.root_object.known_regions + ['pt-BR']).uniq

runner.build_configurations.each do |config|
  config.build_settings['PRODUCT_BUNDLE_IDENTIFIER'] = APP_ID
  config.build_settings['CODE_SIGN_ENTITLEMENTS'] = 'Runner/Runner.entitlements'
end
tests&.build_configurations&.each do |config|
  config.build_settings['PRODUCT_BUNDLE_IDENTIFIER'] = "#{APP_ID}.RunnerTests"
end

main = project.main_group
runner_group = main['Runner'] || abort('no Runner group')
add_once(runner.source_build_phase, file_in(runner_group, 'SfmNativePlugin.swift'))
strings = variant_group(project, runner_group, 'InfoPlist.strings', %w[en pt-BR])
add_once(runner.resources_build_phase, strings)

shared = group_at(main, 'Shared')
inbox = file_in(shared, 'ShareInbox.swift')
add_once(runner.source_build_phase, inbox)

extension = project.targets.find { |t| t.name == EXTENSION } ||
            project.new_target(:app_extension, EXTENSION, :ios, DEPLOYMENT_TARGET)
ext_group = group_at(main, EXTENSION)
add_once(extension.source_build_phase, file_in(ext_group, 'ShareViewController.swift'))
add_once(extension.source_build_phase, inbox)
messages = variant_group(project, ext_group, 'Localizable.strings', %w[en pt-BR])
add_once(extension.resources_build_phase, messages)
xcconfig = file_in(ext_group, 'ShareExtension.xcconfig')

# Every configuration of the project, Profile included: xcodeproj 1.28.1's new_target makes them
# all, and a target an older version made may lack one.
project.build_configurations.map(&:name).each do |name|
  config = extension.build_configurations.find { |c| c.name == name } ||
           extension.add_build_configuration(name, name == 'Debug' ? :debug : :release)
  config.base_configuration_reference = xcconfig
  config.build_settings.merge!(
    'PRODUCT_NAME' => '$(TARGET_NAME)',
    'PRODUCT_BUNDLE_IDENTIFIER' => "#{APP_ID}.#{EXTENSION}",
    'INFOPLIST_FILE' => "#{EXTENSION}/Info.plist",
    'GENERATE_INFOPLIST_FILE' => 'NO',
    'CODE_SIGN_ENTITLEMENTS' => "#{EXTENSION}/#{EXTENSION}.entitlements",
    'IPHONEOS_DEPLOYMENT_TARGET' => DEPLOYMENT_TARGET,
    'SWIFT_VERSION' => '5.0',
    'TARGETED_DEVICE_FAMILY' => '1,2',
    'SKIP_INSTALL' => 'YES',
    # The extension opens the app through the responder chain (UIApplication.open), which
    # does not compile under the extension-only API check.
    'APPLICATION_EXTENSION_API_ONLY' => 'NO'
  )
end

runner.add_dependency(extension) unless runner.dependencies.any? { |d| d.target == extension }
embed = runner.copy_files_build_phases.find { |p| p.name == 'Embed Foundation Extensions' } ||
        runner.new_copy_files_build_phase('Embed Foundation Extensions')
embed.symbol_dst_subfolder_spec = :plug_ins
unless embed.files_references.include?(extension.product_reference)
  build_file = embed.add_file_reference(extension.product_reference, true)
  build_file.settings = { 'ATTRIBUTES' => ['RemoveHeadersOnCopy'] }
end
# Flutter's guide: the embed phase must come before the "Run Script" phase, or Xcode reports
# a dependency cycle between Runner and the extension.
runner.build_phases.delete(embed)
runner.build_phases.insert(0, embed)

project.save
puts "configured #{project_path}"
