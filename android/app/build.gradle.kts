// Jasette Android: the UI in Compose, the desktop's Go bridges as processes.
import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
}

// The version comes from Cargo.toml, like the desktop's.
val versionJasette: String = rootProject.file("../Cargo.toml").readLines()
    .first { it.startsWith("version = ") }
    .substringAfter('"').substringBefore('"')

// The build number: the number of git commits (git rev-list --count HEAD).
// It goes up with each commit, even when the Cargo.toml version doesn't change.
// Without git (sources without .git), 0.
val buildJasette: Int = try {
    providers.exec {
        commandLine("git", "-C", rootProject.file("..").path, "rev-list", "--count", "HEAD")
    }.standardOutput.asText.get().trim().toInt()
} catch (e: Exception) {
    0
}

// The versionCode must go up with each release, so that the in-app update
// (MiseAJour.kt, version.json) and Android see it as newer:
// 10,000 + the build number (112 commits → 10112). It exceeds the old
// versionCodes (1, then 1000 for 0.1.0), which therefore update. Going from 0.1.0
// to 1.0.0 doesn't change this calculation: the versionCode follows commits, not the version.
val codeJasette: Int = 10_000 + buildJasette

// The versionName stays readable: "1.0.0 (112)", the version and the build number.
val nomJasette: String = if (buildJasette > 0) "$versionJasette ($buildJasette)" else versionJasette

// The release signing key (also the Google Play upload key):
// ../signing/jasette-release.properties (storeFile, storePassword, keyAlias,
// keyPassword), never in git. Without this file, everything builds as before
// (debug), and a release APK comes out unsigned.
val fichierSignature = rootProject.file("../signing/jasette-release.properties")
val signature: Properties? = if (fichierSignature.isFile) {
    Properties().apply { fichierSignature.inputStream().use { load(it) } }
} else null

android {
    namespace = "ca.jasette.android"
    compileSdk = 37

    defaultConfig {
        applicationId = "ca.jasette"
        minSdk = 26
        targetSdk = 36
        versionCode = codeJasette
        versionName = nomJasette
        // The bridges are only compiled for arm64 (phones).
        ndk { abiFilters += "arm64-v8a" }
    }

    // Two distributions, same code, same applicationId (ca.jasette):
    // - « complet »: the website and GitHub APK, as before (the embedded Go
    //   bridges for standalone mode, phone SMS, in-app update by APK);
    // - « play »: Google Play. Native SMS only when chosen as default.
    //   The other bridges run on the user's Jasette server. No
    //   REQUEST_INSTALL_PACKAGES: Play handles updates. See play/RISQUES.md.
    flavorDimensions += "distribution"
    productFlavors {
        create("complet") {
            dimension = "distribution"
            buildConfigField("boolean", "PONTS", "true")
            buildConfigField("boolean", "MISE_A_JOUR_SITE", "true")
        }
        create("play") {
            dimension = "distribution"
            buildConfigField("boolean", "PONTS", "false")
            buildConfigField("boolean", "MISE_A_JOUR_SITE", "false")
        }
    }

    signingConfigs {
        if (signature != null) {
            create("release") {
                storeFile = fichierSignature.parentFile.resolve(signature.getProperty("storeFile"))
                storePassword = signature.getProperty("storePassword")
                keyAlias = signature.getProperty("keyAlias")
                keyPassword = signature.getProperty("keyPassword")
            }
        }
    }

    buildTypes {
        release {
            // R8 (minify) stays off, as for debug.
            isMinifyEnabled = false
            signingConfigs.findByName("release")?.let { signingConfig = it }
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    // Robolectric tests (NotifAutoTest): the app's resources, and the
    // Robolectric Maven repository (android-all) in ../.cache, never ~/.m2.
    testOptions {
        unitTests.isIncludeAndroidResources = true
        unitTests.all {
            // JASETTE_ROBOLECTRIC_M2: the same folder through a link without spaces
            // (CapturesSiteTest: the native graphics engine needs it).
            it.systemProperty("maven.repo.local", System.getenv("JASETTE_ROBOLECTRIC_M2")?.takeIf { it.isNotBlank() } ?: rootProject.file("../.cache/robolectric-m2").path)
            // Robolectric's native engine doesn't load under a path with spaces: the legacy engine is enough.
            it.systemProperty("robolectric.graphicsMode", "LEGACY")
            it.systemProperty("robolectric.sqliteMode", "LEGACY")
        }
    }

    sourceSets["main"].assets.srcDir(rootProject.file("../assets/appels"))
    sourceSets["main"].res.srcDir(rootProject.file("../assets/assistants"))
    sourceSets["test"].resources.srcDir(rootProject.file("../essais"))

    // The compiled Go bridges (build-ponts.sh): ../.cache/android-jni/arm64-v8a,
    // in « complet » only (the « play » variant embeds no bridge).
    sourceSets["complet"].jniLibs.directories.add(rootProject.file("../.cache/android-jni").path)

    // The bridges are executables: they must be extracted to disk
    // (nativeLibraryDir) so they can be launched.
    // In an App Bundle (Google Play), the same setting puts
    // android:extractNativeLibs="true" in the manifest and
    // uncompressNativeLibraries=false in BundleConfig.pb: the APKs Play
    // generates keep the .so files compressed, and the installer extracts them.
    packaging {
        jniLibs.useLegacyPackaging = true
    }
}

// Builds the Go bridges before the « complet » APK (Go's cache makes it fast when
// nothing changed). The « play » variant never compiles them.
val ponts = tasks.register<Exec>("ponts") {
    description = "Compile les ponts Go pour android/arm64."
    workingDir = rootProject.projectDir
    commandLine("bash", rootProject.file("build-ponts.sh").path)
}
tasks.matching { it.name.startsWith("preComplet") && it.name.endsWith("Build") }
    .configureEach { dependsOn(ponts) }

dependencies {
    implementation(platform("androidx.compose:compose-bom:2026.09.00"))
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.material:material-icons-core:1.7.8")
    implementation("androidx.activity:activity-compose:1.13.0")
    implementation("androidx.core:core-ktx:1.19.1")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.11.0")
    implementation("androidx.browser:browser:1.9.0")
    implementation("androidx.webkit:webkit:1.14.0")
    // MMS PDU codec and Telephony persistence only. Transport is Android's SmsManager.
    implementation("com.klinkerapps:android-smsmms:5.2.6") {
        exclude(group = "com.squareup.okhttp")
    }
    // Android Auto: the Jasette screen (Voiture.kt), messaging category.
    // Android Auto screen (Voiture.kt): website APK only, see src/complet.
    "completImplementation"("androidx.car.app:app:1.7.0")
    "completImplementation"("androidx.car.app:app-projected:1.7.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.11.0")
    // QR codes for WhatsApp and Signal pairing (zxing core: the encoder only, no camera).
    implementation("com.google.zxing:core:3.5.3")
    // Unit tests (JVM): VersionDispo (version.json, version comparison).
    // Real org.json: the one in android.jar is only a stub off-device.
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20250517")
    // Android Auto notifications (NotifAutoTest): a real Android on the JVM.
    testImplementation("org.robolectric:robolectric:4.18.1")
    // The blur behind the bars (Haze) and the liquid glass + button (haze-glass), Compose 1.12.
    implementation("dev.chrisbanes.haze:haze:2.1.0")
    implementation("dev.chrisbanes.haze:haze-blur:2.1.0")
    implementation("dev.chrisbanes.haze:haze-glass:2.1.0")
}
