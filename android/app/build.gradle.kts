plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
}

abstract class LicenseAssets : Sync() {
    @get:OutputDirectory abstract val outputDirectory: DirectoryProperty
}

androidComponents.onVariants { variant ->
    val licenses = tasks.register<LicenseAssets>("bundle${variant.name.replaceFirstChar { it.uppercase() }}Licenses") {
        from("../../LICENSE", "../../assets/NOTICE")
        into(outputDirectory)
    }
    variant.sources.assets?.addGeneratedSourceDirectory(licenses, LicenseAssets::outputDirectory)
}

android {
    namespace = "codes.noli.pagehound"
    compileSdk { version = release(37) { minorApiLevel = 2 } }
    defaultConfig {
        applicationId = "codes.noli.pagehound"
        buildConfigField("boolean", "FIXTURE", "false")
        minSdk = 26
        targetSdk = 37
        versionCode = 8
        versionName = "0.1"
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        ndk { abiFilters += listOf("arm64-v8a", "x86_64") }
    }
    buildTypes { debug { applicationIdSuffix = ".debug" } }
    sourceSets["main"].res.srcDir("../../assets/res")
    sourceSets["main"].assets.srcDir("../../assets/licenses")
    providers.gradleProperty("fixtureResources").orNull?.let { directory ->
        buildTypes.getByName("debug").buildConfigField("boolean", "FIXTURE", "true")
        sourceSets["debug"].manifest.srcFile("src/fixture/AndroidManifest.xml")
        sourceSets["debug"].res.srcDirs("src/fixture/res", directory)
    }
    buildFeatures { compose = true; buildConfig = true }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}
dependencies {
    implementation(files("mobile.aar"))
    implementation(platform("androidx.compose:compose-bom:2026.09.00"))
    implementation("androidx.activity:activity-compose:1.13.1")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.11.1")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.material:material-icons-core:1.7.8")
    implementation("androidx.media3:media3-session:1.11.2")
    implementation("androidx.media3:media3-exoplayer:1.11.2")
    implementation("com.squareup.okhttp3:okhttp:5.5.1")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.11.0")
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20250517")
    androidTestImplementation("androidx.test.ext:junit:1.3.0")
    androidTestImplementation("androidx.test:runner:1.7.0")
}
