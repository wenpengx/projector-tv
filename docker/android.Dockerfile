# 打投影 App 用的构建环境：JDK 17 + 安卓 SDK + Gradle，另带 adb 用来装到投影上。
# 由 ./构建.sh 自动构建，一般不用手动用它。
ARG BASE=eclipse-temurin:17-jdk-jammy
FROM ${BASE}

ARG CMDLINE_TOOLS=11076708
ARG GRADLE_VERSION=8.10.2
ARG GRADLE_URL=https://services.gradle.org/distributions/gradle-8.10.2-bin.zip

ENV ANDROID_HOME=/opt/android-sdk \
    ANDROID_SDK_ROOT=/opt/android-sdk \
    GRADLE_USER_HOME=/root/.gradle
ENV PATH=$PATH:/opt/gradle/bin:/opt/android-sdk/cmdline-tools/latest/bin:/opt/android-sdk/platform-tools

RUN apt-get update -q \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends unzip curl git python3 \
 && rm -rf /var/lib/apt/lists/*

RUN curl -fsSL -o /tmp/tools.zip "https://dl.google.com/android/repository/commandlinetools-linux-${CMDLINE_TOOLS}_latest.zip" \
 && mkdir -p "$ANDROID_HOME/cmdline-tools" \
 && unzip -q /tmp/tools.zip -d "$ANDROID_HOME/cmdline-tools" \
 && mv "$ANDROID_HOME/cmdline-tools/cmdline-tools" "$ANDROID_HOME/cmdline-tools/latest" \
 && rm /tmp/tools.zip \
 && (yes | sdkmanager --licenses >/dev/null) \
 && sdkmanager --install "platforms;android-35" "build-tools;34.0.0" "platform-tools" >/dev/null

RUN curl -fsSL -o /tmp/gradle.zip "$GRADLE_URL" \
 && unzip -q /tmp/gradle.zip -d /opt \
 && mv "/opt/gradle-${GRADLE_VERSION}" /opt/gradle \
 && rm /tmp/gradle.zip

WORKDIR /src/android
