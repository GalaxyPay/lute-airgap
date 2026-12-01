#!/bin/sh
# Runs in the build container: prints an APK's versionName.
set -eu
/opt/android-sdk/build-tools/36.1.0/aapt2 dump badging "$1" | sed -n "s/.*versionName='\([^']*\)'.*/\1/p"
