#!/bin/sh
# Runs in the build container (build.sh sign): signs IN as OUT with the APK
# signing key from $LUTE_AIRGAP_APK_KEY (base64 of the PKCS#12 file) and
# $LUTE_AIRGAP_APK_KEY_PASSWORD, and checks the certificate against WANT
# (lower-case hex SHA-256) when given. v2 and v3 signatures only: they
# leave the zip entries as built, so the APK can be compared with a rebuild.
# An APK signed with any other key is removed, so it cannot be published
# by a later step that missed the failure.
set -eu
in=$1 out=$2 want=${3:-}
apksigner=/opt/android-sdk/build-tools/36.1.0/apksigner
# Only the key file is private. The signed APK must stay readable: the
# container runs as root, and the steps after this one (packing the update)
# run on the host as another user.
key=$(umask 077 && mktemp)
trap 'rm -f "$key"' EXIT
printf %s "$LUTE_AIRGAP_APK_KEY" | base64 -d >"$key"
"$apksigner" sign --ks "$key" --ks-pass env:LUTE_AIRGAP_APK_KEY_PASSWORD \
	--v1-signing-enabled false --v2-signing-enabled true --v3-signing-enabled true --v4-signing-enabled false \
	--out "$out" "$in"
got=$("$apksigner" verify --print-certs "$out" | sed -n 's/^Signer #1 certificate SHA-256 digest: //p')
echo "signed $out; certificate SHA-256 $got"
if [ -n "$want" ] && [ "$got" != "$want" ]; then
	echo "sign-apk.sh: that is not the key in release/lute-airgap-apk.sha256" >&2
	rm -f "$out"
	exit 1
fi
