# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Usage: ruby ios/tool/sign_project_test.rb
require 'fileutils'
require 'minitest/autorun'
require 'tmpdir'
require 'xcodeproj'

class SignProjectTest < Minitest::Test
  CONFIGURE = File.expand_path('configure_project.rb', __dir__)
  SCRIPT = File.expand_path('sign_project.rb', __dir__)
  SOURCE = File.expand_path('../Runner.xcodeproj', __dir__)

  def test_release_of_both_targets_gets_manual_distribution_signing
    Dir.mktmpdir do |dir|
      copy = File.join(dir, 'Runner.xcodeproj')
      FileUtils.cp_r(SOURCE, copy)
      assert system('ruby', CONFIGURE, copy, out: File::NULL)
      assert system('ruby', SCRIPT, 'ABCDE12345', 'SFM App Store', 'SFM Share App Store', copy, out: File::NULL)
      project = Xcodeproj::Project.open(copy)
      { 'Runner' => 'SFM App Store', 'ShareExtension' => 'SFM Share App Store' }.each do |name, profile|
        target = project.targets.find { |t| t.name == name }
        release = target.build_configurations.find { |c| c.name == 'Release' }.build_settings
        assert_equal 'Manual', release['CODE_SIGN_STYLE'], name
        assert_equal 'ABCDE12345', release['DEVELOPMENT_TEAM'], name
        assert_equal profile, release['PROVISIONING_PROFILE_SPECIFIER'], name
        debug = target.build_configurations.find { |c| c.name == 'Debug' }.build_settings
        assert_nil debug['PROVISIONING_PROFILE_SPECIFIER'], "#{name} Debug stays unsigned"
      end
    end
  end

  def test_missing_arguments_abort
    Dir.mktmpdir do |dir|
      # A copy of the script beside a copy of the project: a script that goes on anyway changes
      # the copy, never the committed project.
      FileUtils.mkdir_p(File.join(dir, 'tool'))
      FileUtils.cp(SCRIPT, File.join(dir, 'tool'))
      FileUtils.cp_r(SOURCE, File.join(dir, 'Runner.xcodeproj'))
      script = File.join(dir, 'tool', 'sign_project.rb')
      refute system('ruby', script, 'ABCDE12345', out: File::NULL, err: File::NULL)
    end
  end
end
