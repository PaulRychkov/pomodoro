import java.io.FileInputStream
import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

val keystorePropsFile = rootProject.file("keystore.properties")
val keystoreProps = Properties().apply {
    if (keystorePropsFile.exists()) FileInputStream(keystorePropsFile).use { load(it) }
}

val versionPropsFile = rootProject.file("version.properties")
val versionProps = Properties().apply {
    if (versionPropsFile.exists()) FileInputStream(versionPropsFile).use { load(it) }
}
val syncPropsFile = rootProject.file("sync.properties")
val syncProps = Properties().apply {
    if (syncPropsFile.exists()) FileInputStream(syncPropsFile).use { load(it) }
}
val buildNumber = (versionProps.getProperty("build") ?: "1").trim().toInt()
val datedVersionCodeCeiling = 26072921

android {
    namespace = "dev.rychkov.pomodoro"
    compileSdk = 36

    defaultConfig {
        applicationId = "dev.rychkov.pomodoro"
        minSdk = 26
        targetSdk = 36
        versionCode = datedVersionCodeCeiling + buildNumber
        versionName = "1.0.$buildNumber"
        buildConfigField("String", "SYNC_URL", "\"${syncProps.getProperty("url", "")}\"")
        buildConfigField("String", "SYNC_TOKEN", "\"${syncProps.getProperty("token", "")}\"")
    }

    signingConfigs {
        if (keystorePropsFile.exists()) {
            create("release") {
                storeFile = file(keystoreProps.getProperty("storeFile"))
                storePassword = keystoreProps.getProperty("storePassword")
                keyAlias = keystoreProps.getProperty("keyAlias")
                keyPassword = keystoreProps.getProperty("keyPassword")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            if (keystorePropsFile.exists()) {
                signingConfig = signingConfigs.getByName("release")
            }
        }
    }

    buildFeatures {
        buildConfig = true
    }

    packaging {
        jniLibs.useLegacyPackaging = true
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    kotlinOptions {
        jvmTarget = "17"
    }
}

dependencies {
    implementation(fileTree("libs") { include("*.aar") })
}
