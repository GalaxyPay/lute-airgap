#!/bin/sh
# Runs in the build container (build.sh verify-apk): checks that PUBLISHED
# is signed with the key whose certificate SHA-256 is WANT, and holds
# exactly the zip entries of BUILT, an unsigned APK rebuilt from source, in
# the same order. v2 and v3 signatures sit outside the entries, so a signed
# APK and its unsigned build share them byte for byte.
set -eu
published=$1 built=$2 want=$3
apksigner=/opt/android-sdk/build-tools/36.1.0/apksigner
got=$("$apksigner" verify --print-certs "$published" | sed -n 's/^Signer #1 certificate SHA-256 digest: //p')
if [ "$got" != "$want" ]; then
	echo "compare-apk.sh: signed with another key: $got" >&2
	exit 1
fi
work=$(mktemp -d)
mkdir "$work/published" "$work/built"
unzip -Z1 "$published" >"$work/published.list"
unzip -Z1 "$built" >"$work/built.list"
diff "$work/published.list" "$work/built.list"
(cd "$work/published" && unzip -q "$published")
(cd "$work/built" && unzip -q "$built")
diff -r "$work/published" "$work/built"
echo "same entries as this source builds; signed with the release key"
