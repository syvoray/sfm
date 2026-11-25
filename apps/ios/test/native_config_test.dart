// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_platform/testing.dart';

void main() {
  final info = readPlist('ios/Runner/Info.plist');

  test('ios Info.plist allows local networking and explains the prompt', () {
    final ats = info['NSAppTransportSecurity']! as Map<String, Object?>;
    expect(ats['NSAllowsLocalNetworking'], isTrue);
    expect(ats.containsKey('NSAllowsArbitraryLoads'), isFalse);
    final domains = ats['NSExceptionDomains']! as Map<String, Object?>;
    for (final domain in ['lan', 'home.arpa', 'internal']) {
      expect(domains[domain], {
        'NSExceptionAllowsInsecureHTTPLoads': true,
        'NSIncludesSubdomains': true,
      }, reason: domain);
    }
    expect(info['NSLocalNetworkUsageDescription'], isNotEmpty);
  });

  test('the microphone prompt and the sfm URL scheme are declared', () {
    expect(info['NSMicrophoneUsageDescription'], isNotEmpty);
    final types = info['CFBundleURLTypes']! as List<Object?>;
    expect(types, [
      {
        'CFBundleURLName': 'com.syvoray.sfm',
        'CFBundleURLSchemes': ['sfm'],
      },
    ]);
    // sfm://share only wakes the app; Flutter must not turn it into a route.
    expect(info['FlutterDeepLinkingEnabled'], isFalse);
  });

  test('the app is called SFM and is localized in English and Portuguese', () {
    expect(info['CFBundleDisplayName'], 'SFM');
    expect(info['CFBundleLocalizations'], ['en', 'pt-BR']);
    final en = readStrings('ios/Runner/en.lproj/InfoPlist.strings');
    final pt = readStrings('ios/Runner/pt-BR.lproj/InfoPlist.strings');
    const keys = {'NSMicrophoneUsageDescription', 'NSLocalNetworkUsageDescription'};
    expect(en.keys.toSet(), keys);
    expect(pt.keys.toSet(), keys);
    for (final key in keys) {
      expect(pt[key], isNot(en[key]), reason: '$key must be translated');
    }
  });

  test('the app and its share extension share an app group', () {
    expect(readPlist('ios/Runner/Runner.entitlements'), {
      'com.apple.security.application-groups': ['group.com.syvoray.sfm'],
    });
  });

  test('the share extension accepts files, images, movies, text and links', () {
    final extension =
        readPlist('ios/ShareExtension/Info.plist')['NSExtension']! as Map<String, Object?>;
    expect(extension['NSExtensionPointIdentifier'], 'com.apple.share-services');
    expect(extension['NSExtensionPrincipalClass'], r'$(PRODUCT_MODULE_NAME).ShareViewController');
    expect(
      (extension['NSExtensionAttributes']! as Map<String, Object?>)['NSExtensionActivationRule'],
      {
        'NSExtensionActivationSupportsFileWithMaxCount': 50,
        'NSExtensionActivationSupportsImageWithMaxCount': 50,
        'NSExtensionActivationSupportsMovieWithMaxCount': 50,
        'NSExtensionActivationSupportsText': true,
        'NSExtensionActivationSupportsWebURLWithMaxCount': 1,
      },
    );
  });

  test('the extension shares the app group and carries the app version', () {
    expect(readPlist('ios/ShareExtension/ShareExtension.entitlements'), {
      'com.apple.security.application-groups': ['group.com.syvoray.sfm'],
    });
    final info = readPlist('ios/ShareExtension/Info.plist');
    expect(
      (info['CFBundleShortVersionString'], info['CFBundleVersion']),
      (r'$(FLUTTER_BUILD_NAME)', r'$(FLUTTER_BUILD_NUMBER)'),
    );
  });

  test('the extension messages are translated', () {
    final en = readStrings('ios/ShareExtension/en.lproj/Localizable.strings');
    final pt = readStrings('ios/ShareExtension/pt-BR.lproj/Localizable.strings');
    expect(en.keys.toSet(), {'share.saving', 'share.failed'});
    expect(pt.keys.toSet(), en.keys.toSet());
    expect(pt['share.saving'], isNot(en['share.saving']));
  });
}
