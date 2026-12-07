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
# post-build refuses a release image whose signer trusts any key but the
# release keys, or trusts the test key. Keys are compared whole: the key
# line of each .pub file, not the id in its unsigned comment.
keyline() { grep -v '^untrusted comment:' "$1" | tr -d '\r' | grep . | tail -n 1; }
LUTE_AIRGAP_TEST_KEY=$(keyline "$SRC/os/test/release-test.pub")
LUTE_AIRGAP_ALLOWED_KEYS=""
for f in "$SRC"/release/*.pub; do
	[ -f "$f" ] && LUTE_AIRGAP_ALLOWED_KEYS="$LUTE_AIRGAP_ALLOWED_KEYS $(keyline "$f")"
done
export LUTE_AIRGAP_TEST_KEY LUTE_AIRGAP_ALLOWED_KEYS

make -C "$BR" O="$O" BR2_EXTERNAL="$BUILD/external" lute_airgap_x86_64_defconfig
make -C "$BR" O="$O"

name=lute-airgap
[ "$LUTE_AIRGAP_TEST" = "1" ] && name=lute-airgap-test
cp "$O/images/lute-airgap.img" "$OUT/$name.img"
# The system file alone: the release signs it as the update.
cp "$O/images/bzImage" "$OUT/$name.efi"
ls -l "$OUT/$name.img" "$O/images/bzImage"

# A release publishes the source of what the image holds beside it, as the
# GPL asks for the kernel and BusyBox: every package's license and source as
# Buildroot collects them, with the kernel and BusyBox configurations used.
# See THIRD_PARTY_NOTICES.md.
if [ "$LUTE_AIRGAP_TEST" != "1" ]; then
	make -C "$BR" O="$O" BR2_EXTERNAL="$BUILD/external" legal-info
	tar -C "$O" --sort=name --owner=0 --group=0 --numeric-owner \
		-cf "$OUT/lute-airgap-sources.tar" legal-info
	ls -l "$OUT/lute-airgap-sources.tar"
fi
