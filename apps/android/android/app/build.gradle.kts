// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

plugins {
    id("com.android.application")
    // The Flutter Gradle Plugin must be applied after the Android and Kotlin Gradle plugins.
    id("dev.flutter.flutter-gradle-plugin")
}

android {
    namespace = "com.syvoray.sfm"
    // flutter_local_notifications 23 and androidx.core 1.19 compile against API 37, above the
    // default of Flutter 3.50.1 (36).
    compileSdk = maxOf(flutter.compileSdkVersion, 37)
    ndkVersion = flutter.ndkVersion

    compileOptions {
        // flutter_local_notifications uses java.time APIs on every Android version.
        isCoreLibraryDesugaringEnabled = true
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    defaultConfig {
        applicationId = "com.syvoray.sfm"
        // You can update the following values to match your application needs.
        // For more information, see: https://flutter.dev/to/review-gradle-config.
        minSdk = flutter.minSdkVersion
        targetSdk = flutter.targetSdkVersion
        // Uses the version code from pubspec.yaml. When using split APKs, 1000 * ABI_VERSION
        // is added automatically by Flutter. (https://developer.android.com/studio/build/configure-apk-splits#configure-APK-versions)
        // You can force using the value of versionCode by specifying the `-P force-version-code-ignoring-abi=true`
        // flag during build.
        versionCode = flutter.versionCode
        versionName = flutter.versionName
    }

    // Release signing comes only from the environment (CI secrets, see apps/tool/signing-env.sh).
    // Without it the release build is signed with the debug key, as in the Flutter template.
    val releaseKeystore = System.getenv("SFM_ANDROID_KEYSTORE_PATH")
    signingConfigs {
        if (releaseKeystore != null) {
            create("release") {
                storeFile = file(releaseKeystore)
                storePassword = System.getenv("SFM_ANDROID_KEYSTORE_PASSWORD")
                keyAlias = System.getenv("SFM_ANDROID_KEY_ALIAS")
                keyPassword = System.getenv("SFM_ANDROID_KEY_PASSWORD")
            }
        }
    }

    lint {
        // AGP 9.3.1's lint calls List.removeLast (Java 21) while it parses the Javadoc of plugin
        // sources such as file_selector_android, and crashes on JDK 17, which builds the app here
        // and on CI. A release build therefore skips lintVital.
        checkReleaseBuilds = false
    }

    buildTypes {
        release {
            val signing = if (releaseKeystore != null) "release" else "debug"
            signingConfig = signingConfigs.getByName(signing)
        }
    }
}

kotlin {
    compilerOptions {
        jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17
    }
}

dependencies {
    // The version flutter_local_notifications 23.0.3 builds with.
    coreLibraryDesugaring("com.android.tools:desugar_jdk_libs:2.1.4")
}

flutter {
    source = "../.."
}
