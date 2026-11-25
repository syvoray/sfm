#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Checks what the app workflows promise: every platform is built and smoke-tested on its runner,
# and pull requests never see signing secrets.
set -euo pipefail

root="$(cd "$(dirname "$0")/../../.." && pwd)"
ruby -ryaml - "$root/.github/workflows" <<'RUBY'
dir = ARGV[0]
failures = []
check = ->(ok, message) { failures << message unless ok }
steps_text = ->(job) { (job['steps'] || []).map { |s| [s['run'], s.dig('with', 'script')].compact.join("\n") }.join("\n") }

apps = YAML.safe_load(File.read(File.join(dir, 'apps.yml')), aliases: false)
jobs = apps['jobs'] || {}
{ 'platform-tests' => 'ubuntu-24.04', 'android-smoke' => 'ubuntu-24.04', 'ios' => 'macos-26',
  'macos' => 'macos-26', 'windows' => 'windows-2025', 'linux' => 'ubuntu-24.04' }.each do |name, runner|
  check.(jobs.dig(name, 'runs-on') == runner, "apps.yml: job #{name} must run on #{runner}")
end
{ 'android-smoke' => 'android', 'ios' => 'ios', 'macos' => 'macos', 'windows' => 'windows', 'linux' => 'linux' }.each do |job, platform|
  check.(steps_text.(jobs[job] || {}).match?(/launch-smoke\.sh #{platform}(\s|$)/), "apps.yml: job #{job} must run launch-smoke.sh #{platform}")
end
check.(steps_text.(jobs['android-smoke'] || {}).include?('android-share-smoke.sh'), 'apps.yml: android-smoke must run android-share-smoke.sh')
check.(steps_text.(jobs['android-smoke'] || {}).include?('tool/test-share-store.sh'), 'apps.yml: android-smoke must run the share store tests')
%w[BYPASS_PERMISSION_IOSADDTOPHOTOLIBRARY BYPASS_PERMISSION_IOSCHANGEPHOTOLIBRARY].each do |name|
  check.(jobs.dig('ios', 'env', name) == '1', "apps.yml: job ios must set #{name}=1")
end
# audioplayers (sfm_app, P08) compiles against GStreamer on Linux.
check.(steps_text.(jobs['linux'] || {}).include?('libgstreamer-plugins-base1.0-dev'), 'apps.yml: job linux must install the GStreamer headers')
# launch-smoke.sh runs the Linux app on a virtual display with a session bus of its own.
%w[xvfb dbus].each do |package|
  check.(steps_text.(jobs['linux'] || {}).match?(/\s#{package}(\s|$)/), "apps.yml: job linux must install #{package}")
end
check.(!File.read(File.join(dir, 'apps.yml')).include?('secrets.'), 'apps.yml: pull request builds must not use secrets')

release_path = File.join(dir, 'apps-release.yml')
text = File.read(release_path)
release = YAML.safe_load(text, aliases: false)
rjobs = release['jobs'] || {}
# YAML 1.1 reads the key "on" as true.
trigger = release['on'] || release[true]
check.(trigger == { 'push' => { 'tags' => ['v[0-9]+.[0-9]+.[0-9]+', 'v[0-9]+.[0-9]+.[0-9]+-*'] } }, 'apps-release.yml: must run on the same version tags as the server release (P11)')
check.(release['permissions'] == { 'contents' => 'read' }, 'apps-release.yml: default permission must be contents: read')
%w[android ios macos windows linux].each do |platform|
  check.(steps_text.(rjobs[platform] || {}).include?("package-#{platform}.sh"), "apps-release.yml: job #{platform} must run package-#{platform}.sh")
  check.(rjobs.dig(platform, 'permissions').nil?, "apps-release.yml: job #{platform} must not widen permissions")
end
check.(steps_text.(rjobs['linux'] || {}).include?('libgstreamer-plugins-base1.0-dev'), 'apps-release.yml: job linux must install the GStreamer headers')
attach = rjobs['attach'] || {}
check.(attach['needs'].to_a.sort == %w[android ios linux macos windows], 'apps-release.yml: attach must wait for every platform')
check.(attach['permissions'] == { 'contents' => 'write' }, 'apps-release.yml: only attach may write')
check.(steps_text.(attach).include?('attach-release.sh'), 'apps-release.yml: attach must run attach-release.sh')
check.(!text.match?(/gh\s+release\s+create\b/), 'apps-release.yml: the release is created by the server workflow, never here')
allowed = %w[SFM_ANDROID_KEYSTORE_BASE64 SFM_ANDROID_KEYSTORE_PASSWORD SFM_ANDROID_KEY_ALIAS SFM_ANDROID_KEY_PASSWORD
             SFM_IOS_CERTIFICATE_P12_BASE64 SFM_IOS_CERTIFICATE_PASSWORD SFM_IOS_PROFILE_BASE64
             SFM_IOS_SHARE_PROFILE_BASE64 SFM_APPLE_TEAM_ID SFM_MACOS_CERTIFICATE_P12_BASE64
             SFM_MACOS_CERTIFICATE_PASSWORD SFM_MACOS_SIGN_IDENTITY SFM_APPLE_NOTARY_KEY_BASE64
             SFM_APPLE_NOTARY_KEY_ID SFM_APPLE_NOTARY_ISSUER_ID SFM_WINDOWS_CERTIFICATE_PFX_BASE64
             SFM_WINDOWS_CERTIFICATE_PASSWORD SFM_WINDOWS_PUBLISHER]
text.scan(/secrets\.([A-Za-z0-9_]+)/).flatten.uniq.each do |name|
  check.(allowed.include?(name), "apps-release.yml: secret #{name} is not documented in docs/apps/distribution.md")
end
rjobs.each do |name, job|
  (job['steps'] || []).each do |step|
    check.(!step['run'].to_s.include?('secrets.'), "apps-release.yml: job #{name} must pass secrets through env, not inline in run")
  end
end

if failures.empty?
  puts 'PASS'
else
  failures.each { |f| warn "FAIL: #{f}" }
  exit 1
end
RUBY
