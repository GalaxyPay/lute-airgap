#!/bin/bash
# Runs inside the build container. Use ./build.sh on the host instead.
set -euo pipefail

BR_VERSION=2026.02.3
BR_SHA256=5a59e7501b0b4ec52c41f4bfa79412320e0b37eae5f719605a258e8d0c6fc7fb

SRC=/src
BUILD=/build
OUT=/out
BR=$BUILD/buildroot-$BR_VERSION
O=$BUILD/output

mkdir -p "$BUILD/dl"
if [ ! -d "$BR" ]; then
	echo ">> Fetching Buildroot $BR_VERSION"
	wget -q -O "$BUILD/dl/buildroot.tar.xz" "https://buildroot.org/downloads/buildroot-$BR_VERSION.tar.xz"
	echo "$BR_SHA256  $BUILD/dl/buildroot.tar.xz" | sha256sum -c -
	tar -C "$BUILD" -xf "$BUILD/dl/buildroot.tar.xz"
fi

# Work from a copy inside the container: the source may sit on a filesystem
# without Unix permissions, and nothing here should write back into it.
rsync -a --delete "$SRC/os/external/" "$BUILD/external/"
chmod 0755 "$BUILD"/external/board/lute-airgap/*.sh \
	"$BUILD"/external/board/lute-airgap/rootfs-overlay/usr/bin/* \
	"$BUILD"/external/board/lute-airgap/rootfs-overlay/usr/sbin/*
cp "$SRC/signer/dist/lute-airgap-signer" "$BUILD/lute-airgap-signer"

export BR2_DL_DIR=$BUILD/dl
export LUTE_AIRGAP_SIGNER_BIN=$BUILD/lute-airgap-signer
export LUTE_AIRGAP_TEST=${LUTE_AIRGAP_TEST:-0}
# post-build refuses a release image whose signer trusts the test key.
export LUTE_AIRGAP_TEST_KEY_ID=$(sed -n 's/^untrusted comment: minisign public key //p' "$SRC/os/test/release-test.pub")

make -C "$BR" O="$O" BR2_EXTERNAL="$BUILD/external" lute_airgap_x86_64_defconfig
make -C "$BR" O="$O"

name=lute-airgap
[ "$LUTE_AIRGAP_TEST" = "1" ] && name=lute-airgap-test
cp "$O/images/lute-airgap.img" "$OUT/$name.img"
# The system file alone: the release signs it as the update.
cp "$O/images/bzImage" "$OUT/$name.efi"
(cd "$OUT" && sha256sum "$name.img" >"$name.img.sha256" && cat "$name.img.sha256")
ls -l "$OUT/$name.img" "$O/images/bzImage"
