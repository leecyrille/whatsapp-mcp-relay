import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

// One version for the whole app, in version.txt as MAJOR.MINOR.PATCH. The version code is made from it, so
// every release is newer than the one before and the self-updater can compare them.
val versionText = rootProject.file("version.txt").readText().trim()
val versionParts = versionText.split(".").map { it.toInt() }
val versionNumber = versionParts[0] * 1_000_000 + versionParts[1] * 1_000 + versionParts[2]

// Private, never committed: a properties file with storeFile, storePassword, keyAlias and keyPassword.
// Pass its path with -PsigningProps=... ; without it the release build is unsigned.
val signingProps = (findProperty("signingProps") as String?)?.let { path ->
    Properties().apply { file(path).inputStream().use { load(it) } }
}

android {
    namespace = "app.warelay.dash"
    compileSdk = 35

    defaultConfig {
        applicationId = "app.warelay.dash"
        minSdk = 29
        targetSdk = 35
        versionCode = versionNumber
        versionName = versionText
        // The relay's address, such as https://d.example.com, baked in by the build on the home PC so the
        // first run needn't ask. Empty means ask.
        buildConfigField("String", "RELAY_URL", "\"${(findProperty("relayUrl") as String?) ?: ""}\"")
    }

    signingConfigs {
        if (signingProps != null) {
            create("release") {
                storeFile = file(signingProps.getProperty("storeFile"))
                storePassword = signingProps.getProperty("storePassword")
                keyAlias = signingProps.getProperty("keyAlias")
                keyPassword = signingProps.getProperty("keyPassword")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            if (signingProps != null) signingConfig = signingConfigs.getByName("release")
        }
    }

    buildFeatures {
        buildConfig = true
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions {
        jvmTarget = "17"
    }
}

// The dashboard screens are the same web build the desktop app uses (npm run build:dash in ../app).
val copyDashWeb by tasks.registering(Copy::class) {
    from(rootProject.file("../app/dist-dash"))
    into(layout.projectDirectory.dir("src/main/assets/dash"))
}
tasks.named("preBuild") { dependsOn(copyDashWeb) }

dependencies {
    implementation("androidx.core:core-ktx:1.13.1")
}
