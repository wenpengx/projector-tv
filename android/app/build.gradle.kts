plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.serialization")
}

val serverUrl: String = providers.gradleProperty("tvServerUrl").get()
val serverPin: String = providers.gradleProperty("tvServerPin").get()

android {
    namespace = "com.wenpengx.tv"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.wenpengx.tv"
        minSdk = 21 // 安卓 5.0 起都能装（老投影多是 5.1 / 6.0 / 7.1 / 9）
        targetSdk = 34
        versionCode = 6
        versionName = "0.5.0"
        buildConfigField("String", "SERVER_URL", "\"$serverUrl\"")
        buildConfigField("String", "SERVER_PIN", "\"$serverPin\"")
        buildConfigField("boolean", "DEMO", "false")
        vectorDrawables.useSupportLibrary = true
    }

    signingConfigs {
        // 固定签名：以后的版本可以直接覆盖安装。自己打包时建议替换成自己的 keystore。
        create("fixed") {
            storeFile = file("release.keystore")
            storePassword = "projector-tv"
            keyAlias = "tv"
            keyPassword = "projector-tv"
        }
    }

    buildTypes {
        getByName("release") {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            signingConfig = signingConfigs.getByName("fixed")
        }
        // 演示版：用打包进去的真实接口数据，不连服务器，CI 模拟器截图用
        create("demo") {
            initWith(getByName("debug"))
            applicationIdSuffix = ".demo"
            buildConfigField("boolean", "DEMO", "true")
            signingConfig = signingConfigs.getByName("fixed")
            matchingFallbacks += listOf("debug")
        }
    }

    buildFeatures {
        buildConfig = true
        viewBinding = true
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions {
        jvmTarget = "17"
    }
    // 只查「用了老安卓没有的接口」这一类问题，查到就让构建失败，免得装到老投影上闪退
    lint {
        checkOnly += setOf("NewApi", "InlinedApi")
        abortOnError = true
        checkReleaseBuilds = false
    }
    packaging {
        resources.excludes += setOf("META-INF/*.kotlin_module", "META-INF/DEPENDENCIES", "META-INF/LICENSE*", "META-INF/NOTICE*")
    }
}

dependencies {
    implementation("androidx.core:core-ktx:1.13.1")
    implementation("androidx.appcompat:appcompat:1.7.0")
    implementation("androidx.fragment:fragment-ktx:1.8.5")
    implementation("androidx.recyclerview:recyclerview:1.3.2")
    implementation("androidx.leanback:leanback:1.0.0")
    implementation("androidx.lifecycle:lifecycle-runtime-ktx:2.8.7")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")
    implementation("org.jetbrains.kotlinx:kotlinx-serialization-json:1.7.3")
    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    implementation("com.github.bumptech.glide:glide:4.16.0")
    implementation("com.github.bumptech.glide:okhttp3-integration:4.16.0")
    implementation("androidx.media3:media3-exoplayer:1.4.1")
    implementation("androidx.media3:media3-exoplayer-hls:1.4.1")
    implementation("androidx.media3:media3-datasource-okhttp:1.4.1")
    implementation("androidx.media3:media3-ui:1.4.1")

    testImplementation("junit:junit:4.13.2")
}
