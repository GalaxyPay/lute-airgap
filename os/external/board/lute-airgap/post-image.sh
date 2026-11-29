#!/bin/sh
# Assembles the stick image: an EFI system partition holding the kernel
# (which is the whole OS) and an empty ext4 partition for the keystore.
set -eu

BOARD_DIR=$(cd "$(dirname "$0")" && pwd)
# Buildroot runs this from its top directory, where its helpers live.
GENIMAGE="$(pwd)/support/scripts/genimage.sh"
cd "$BINARIES_DIR"

# Fixed identifiers keep the image reproducible. Every stick sharing them is
# harmless: the partition is found by label, and holds nothing until first use.
rm -f keys.ext4
"$HOST_DIR/sbin/mke2fs" -q -F -t ext4 -L LUTEKEYS -m 0 \
	-U 6c757465-6b65-7973-0000-000000000001 \
	-E hash_seed=6c757465-6b65-7973-0000-000000000002,root_owner=0:0 \
	keys.ext4 32M

exec "$GENIMAGE" -c "$BOARD_DIR/genimage.cfg"
