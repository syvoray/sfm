# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Runs configure_project.rb twice on the project `flutter create` 3.50.1 writes
# (fixtures/template.pbxproj) and checks the result, then checks that the committed
# Runner.xcodeproj is already what the script makes of it.
# Usage: ruby ios/tool/configure_project_test.rb
require 'fileutils'
require 'minitest/autorun'
require 'tmpdir'
require 'xcodeproj'

class ConfigureProjectTest < Minitest::Test
  SCRIPT = File.expand_path('configure_project.rb', __dir__)
  SOURCE = File.expand_path('../Runner.xcodeproj', __dir__)
  TEMPLATE = File.expand_path('fixtures/template.pbxproj', __dir__)

  def setup
    @dir = Dir.mktmpdir
    @copy = File.join(@dir, 'Runner.xcodeproj')
    FileUtils.mkdir_p(@copy)
    FileUtils.cp(TEMPLATE, File.join(@copy, 'project.pbxproj'))
    2.times { assert configure(@copy), 'configure_project.rb failed' }
    @project = Xcodeproj::Project.open(@copy)
  end

  def configure(path)
    system('ruby', SCRIPT, path, out: File::NULL)
  end

  def teardown
    FileUtils.rm_rf(@dir)
  end

  def target(name)
    @project.targets.find { |t| t.name == name } || flunk("no #{name} target")
  end

  def test_runner_uses_the_app_id_and_its_entitlements
    target('Runner').build_configurations.each do |c|
      assert_equal 'com.syvoray.sfm', c.build_settings['PRODUCT_BUNDLE_IDENTIFIER'], c.name
      assert_equal 'Runner/Runner.entitlements', c.build_settings['CODE_SIGN_ENTITLEMENTS'], c.name
    end
    target('RunnerTests').build_configurations.each do |c|
      assert_equal 'com.syvoray.sfm.RunnerTests', c.build_settings['PRODUCT_BUNDLE_IDENTIFIER'],
                   c.name
    end
  end

  def test_native_plugin_compiles_into_runner_once
    files = target('Runner').source_build_phase.files_references.map(&:path)
    assert_equal 1, files.count('SfmNativePlugin.swift')
  end

  def test_portuguese_is_a_known_region_and_strings_are_localized
    assert_includes @project.root_object.known_regions, 'pt-BR'
    strings = target('Runner').resources_build_phase.files_references.find do |r|
      r.display_name == 'InfoPlist.strings'
    end
    refute_nil strings
    assert_equal %w[en pt-BR], strings.files.map(&:name).sort
  end

  def test_the_committed_project_is_already_configured
    # Same name: the project's name, from its folder, is written into the file.
    committed = File.join(@dir, 'committed', 'Runner.xcodeproj')
    FileUtils.mkdir_p(File.dirname(committed))
    FileUtils.cp_r(SOURCE, committed)
    before = File.read(File.join(committed, 'project.pbxproj'))
    assert configure(committed), 'configure_project.rb failed'
    assert_equal before, File.read(File.join(committed, 'project.pbxproj'))
  end

  def test_share_extension_is_embedded_before_the_run_script_phase
    runner = target('Runner')
    extension = target('ShareExtension')
    assert_equal 'com.apple.product-type.app-extension', extension.product_type
    first = runner.build_phases.first
    assert_equal 'Embed Foundation Extensions', first.display_name
    assert_equal :plug_ins, first.symbol_dst_subfolder_spec
    assert_equal [extension.product_reference], first.files_references
    assert_equal 1, runner.dependencies.count { |d| d.target == extension }
  end

  def test_extension_settings_match_the_app_in_every_configuration
    runner = target('Runner')
    extension = target('ShareExtension')
    assert_equal runner.build_configurations.map(&:name).sort,
                 extension.build_configurations.map(&:name).sort
    extension.build_configurations.each do |c|
      s = c.build_settings
      assert_equal 'com.syvoray.sfm.ShareExtension', s['PRODUCT_BUNDLE_IDENTIFIER'], c.name
      assert_equal '15.0', s['IPHONEOS_DEPLOYMENT_TARGET'], c.name
      assert_equal 'ShareExtension/Info.plist', s['INFOPLIST_FILE'], c.name
      assert_equal 'ShareExtension/ShareExtension.entitlements', s['CODE_SIGN_ENTITLEMENTS'], c.name
      assert_equal 'ShareExtension.xcconfig', c.base_configuration_reference.path, c.name
      # UIApplication.open, reached through the responder chain, needs the full API; an archive
      # must not install the extension on its own.
      expected = {
        'PRODUCT_NAME' => '$(TARGET_NAME)', 'GENERATE_INFOPLIST_FILE' => 'NO',
        'SWIFT_VERSION' => '5.0', 'TARGETED_DEVICE_FAMILY' => '1,2', 'SKIP_INSTALL' => 'YES',
        'APPLICATION_EXTENSION_API_ONLY' => 'NO'
      }
      assert_equal expected, s.slice(*expected.keys), c.name
    end
  end

  def test_share_inbox_compiles_into_both_targets_once
    %w[Runner ShareExtension].each do |name|
      files = target(name).source_build_phase.files_references.map(&:path)
      assert_equal 1, files.count('ShareInbox.swift'), name
    end
  end

  def test_extension_compiles_its_controller_and_carries_its_messages
    extension = target('ShareExtension')
    assert_equal %w[ShareInbox.swift ShareViewController.swift],
                 extension.source_build_phase.files_references.map(&:path).sort
    messages = extension.resources_build_phase.files_references.find do |r|
      r.display_name == 'Localizable.strings'
    end
    refute_nil messages
    assert_equal %w[en pt-BR], messages.files.map(&:name).sort
  end
end
