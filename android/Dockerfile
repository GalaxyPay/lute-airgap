# Toolchain for the Android app: Go (the same version as signer/Dockerfile),
# the Android SDK and NDK for gomobile and its cgo build of the Falcon C
# library, and a JDK and Gradle for the app. Debian rather than Alpine: the
# NDK needs glibc.
#
# What is pinned, and how: the base image by digest; the command-line
# tools and Gradle by a SHA-256 written here; the SDK packages by version
# only (sdkmanager checks them against Google's repository listing, not
# against anything in this repository); the JDK and unzip not at all (apt,
# from Debian, signed by Debian). The app's own plugins and libraries are
# checked by Gradle against android/app/gradle/verification-metadata.xml.
# gomobile and gobind are not installed here; android/build.sh installs
# them at the version signer/go.mod records, checked against go.sum.
FROM golang:1.27.4-trixie@sha256:430985542100b871e108ccc00e8dcc5eef08ca14ee5825e98ebf563d8ffec4ee

RUN apt-get update \
	&& apt-get install -y --no-install-recommends openjdk-21-jdk-headless unzip \
	&& rm -rf /var/lib/apt/lists/*

ENV ANDROID_HOME=/opt/android-sdk
ENV ANDROID_NDK_VERSION=29.0.14206865
ENV ANDROID_NDK_HOME=$ANDROID_HOME/ndk/$ANDROID_NDK_VERSION
ENV PATH=$PATH:$ANDROID_HOME/cmdline-tools/latest/bin

# Only used to install the packages below.
ARG CLT_BUILD=13114758
ARG CLT_SHA256=7ec965280a073311c339e571cd5de778b9975026cfcbe79f2b1cdcb1e15317ee
RUN curl -fsSLo /tmp/clt.zip "https://dl.google.com/android/repository/commandlinetools-linux-${CLT_BUILD}_latest.zip" \
	&& echo "${CLT_SHA256}  /tmp/clt.zip" | sha256sum -c - \
	&& mkdir -p "$ANDROID_HOME/cmdline-tools" \
	&& unzip -q /tmp/clt.zip -d "$ANDROID_HOME/cmdline-tools" \
	&& mv "$ANDROID_HOME/cmdline-tools/cmdline-tools" "$ANDROID_HOME/cmdline-tools/latest" \
	&& rm /tmp/clt.zip

RUN yes | sdkmanager --licenses >/dev/null \
	&& sdkmanager --install \
		"platforms;android-36" \
		"build-tools;36.1.0" \
		"ndk;${ANDROID_NDK_VERSION}" \
		"platform-tools" \
	&& rm -rf /root/.android/cache

# Gradle itself, rather than a wrapper in each project.
ARG GRADLE_VERSION=9.9.3
ARG GRADLE_SHA256=4f2135b741f272acc88c168a52202a0a63fceee0cd61ee753da79694cd2b1e4b
RUN curl -fsSLo /tmp/gradle.zip "https://services.gradle.org/distributions/gradle-${GRADLE_VERSION}-bin.zip" \
	&& echo "${GRADLE_SHA256}  /tmp/gradle.zip" | sha256sum -c - \
	&& unzip -q /tmp/gradle.zip -d /opt \
	&& mv "/opt/gradle-${GRADLE_VERSION}" /opt/gradle \
	&& rm /tmp/gradle.zip
ENV PATH=$PATH:/opt/gradle/bin

WORKDIR /src
