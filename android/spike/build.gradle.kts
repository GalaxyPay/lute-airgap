// The spike app: measurements and device-owner checks on a real phone
// before the real app is built. Build it with android/build.sh spike.
plugins {
    id("com.android.application") version "9.5.3"
}

android {
    namespace = "app.lute.airgap.spike"
    compileSdk = 36
    // The version in the build image, so Gradle downloads nothing.
    buildToolsVersion = "36.1.0"
    defaultConfig {
        applicationId = "app.lute.airgap.spike"
        minSdk = 26
        targetSdk = 36
        versionCode = (findProperty("versionCode") as String? ?: "1").toInt()
        versionName = findProperty("versionName") as String? ?: "0.0.1"
    }
    // The interop fixtures: a request written by Lute and its golden
    // signed form from the Go tests.
    sourceSets["main"].assets.srcDir("../../signer/internal/interop/testdata")
}

dependencies {
    implementation(files("../app/libs/signer.aar"))
}
