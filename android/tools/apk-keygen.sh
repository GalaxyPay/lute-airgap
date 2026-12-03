#!/bin/sh
# Runs in the build container (build.sh apk-keygen): makes the APK signing
# key as a PKCS#12 file at KEY, asking for its password, and writes its
# certificate's SHA-256 (lower-case hex, as apksigner prints it) to FP.
# RSA 4096, valid for 100 years: Android requires every update to be
# signed with this same key, for good.
set -eu
key=$1 fp=$2
stty -echo
printf 'Password for the new key: '
read -r p1
printf '\nAgain: '
read -r p2
stty echo
echo
if [ "$p1" != "$p2" ]; then
	echo "apk-keygen.sh: the passwords differ" >&2
	exit 1
fi
if [ "${#p1}" -lt 12 ]; then
	echo "apk-keygen.sh: use at least 12 characters" >&2
	exit 1
fi
P=$p1
export P
keytool -genkeypair -keystore "$key" -storetype PKCS12 -storepass:env P -keypass:env P \
	-alias lute-airgap -keyalg RSA -keysize 4096 -validity 36500 -dname "CN=Lute Airgap"
keytool -exportcert -keystore "$key" -storepass:env P -alias lute-airgap | sha256sum | cut -d' ' -f1 >"$fp"
echo "made $key; certificate SHA-256 $(cat "$fp")"
