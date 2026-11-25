# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Runs configure_project.rb twice on the project `flutter create` 3.50.1 writes
# (fixtures/template.pbxproj) and checks the result, then checks that the committed
# Runner.xcodeproj is already what the script makes of it.
# Usage: ruby macos/tool/configure_project_test.rb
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
    @runner = @project.targets.find { |t| t.name == 'Runner' }
  end

  def teardown
    FileUtils.rm_rf(@dir)
  end

  def configure(path)
    system('ruby', SCRIPT, path, out: File::NULL)
  end

  def test_native_sources_compile_into_runner_once
    paths = @runner.source_build_phase.files_references.map(&:path)
    %w[NativeBridge.swift DropWindow.swift AppMenu.swift SystemAccess.swift].each do |name|
      assert_equal 1, paths.count(name), name
    end
  end

  def test_strings_are_localized_in_english_and_portuguese
    assert_includes @project.root_object.known_regions, 'pt-BR'
    %w[Localizable.strings InfoPlist.strings].each do |name|
      variant = @runner.resources_build_phase.files_references.find { |r| r.display_name == name }
      refute_nil variant, name
      assert_equal %w[en pt-BR], variant.files.map(&:name).sort, name
    end
  end

  def test_runner_tests_have_their_own_id
    tests = @project.targets.find { |t| t.name == 'RunnerTests' }
    tests.build_configurations.each do |c|
      assert_equal 'com.syvoray.sfm.RunnerTests', c.build_settings['PRODUCT_BUNDLE_IDENTIFIER'],
                   c.name
    end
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
end
