// The Lute Airgap Android app. Build it with android/build.sh app; the Go
// core comes from android/build.sh aar, as libs/signer.aar.
plugins {
    id("com.android.application") version "9.5.3"
    id("org.jetbrains.kotlin.plugin.compose") version "2.4.21"
}

android {
    namespace = "app.lute.airgap"
    compileSdk = 36
    // The version in the build image, so Gradle downloads nothing.
    buildToolsVersion = "36.1.0"
    defaultConfig {
        applicationId = "app.lute.airgap"
        minSdk = 26
        targetSdk = 36
        versionCode = (findProperty("versionCode") as String? ?: "1").toInt()
        versionName = findProperty("versionName") as String? ?: "dev"
        // The dev build (build.sh app-dev) is a separate app, so it can never
        // open or replace the real one's keys.
        val dev = findProperty("dev") == "true"
        if (dev) applicationIdSuffix = ".dev"
        manifestPlaceholders["appLabel"] = if (dev) "Lute Airgap (dev)" else "Lute Airgap"
        manifestPlaceholders["appIcon"] = if (dev) "@mipmap/ic_launcher_dev" else "@mipmap/ic_launcher"
    }
    buildTypes {
        // The published build (build.sh release). Left unsigned here: it is
        // signed afterwards (build.sh sign), so anyone can rebuild the
        // unsigned APK from source and compare (build.sh verify-apk).
        release {
            isMinifyEnabled = false
            signingConfig = null
            // Nothing that depends on where or how it was built.
            vcsInfo.include = false
        }
    }
    // Google's encrypted list of dependencies, otherwise put in the signing
    // block: not needed, and not checkable.
    dependenciesInfo {
        includeInApk = false
        includeInBundle = false
    }
    buildFeatures {
        compose = true
    }
    testOptions {
        unitTests.isIncludeAndroidResources = true
    }
}

// 2026.06.01 is the last BOM whose Compose still compiles against API 36,
// the platform in the build image; Compose 1.12 needs API 37.
val composeBom = "androidx.compose:compose-bom:2026.06.01"
val camerax = "1.6.2"

dependencies {
    implementation(files("libs/signer.aar"))
    implementation(platform(composeBom))
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.activity:activity-compose:1.13.0")
    implementation("androidx.camera:camera-camera2:$camerax")
    implementation("androidx.camera:camera-lifecycle:$camerax")
    implementation("androidx.camera:camera-view:$camerax")
    implementation("com.google.zxing:core:3.5.4")

    testImplementation("junit:junit:4.13.2")
    testImplementation("org.robolectric:robolectric:4.18.1")
    testImplementation(platform(composeBom))
    testImplementation("androidx.compose.ui:ui-test-junit4")
    debugImplementation("androidx.compose.ui:ui-test-manifest")
}
