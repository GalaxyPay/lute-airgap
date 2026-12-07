#!/usr/bin/env bash
# Packs a signed system file and its signature (FILE.efi and FILE.efi.minisig,
# side by side) into the one update file that is published and that the
# device reads as it is (signer/internal/app/update.go):
#
#   os/pack-update.sh os/output/lute-airgap-stick-update-0.9.0.efi os/output/lute-airgap-stick-update-0.9.0.tar
#
# The tar holds just those two files, with fixed owners and times so the
# same inputs always give the same bytes.
set -euo pipefail
if [ $# -ne 2 ]; then
	echo "usage: $0 FILE.efi OUT.tar" >&2
	exit 2
fi
efi=$1
out=$2
for f in "$efi" "$efi.minisig"; do
	[ -f "$f" ] || {
		echo "pack-update.sh: $f is missing" >&2
		exit 1
	}
done
name=$(basename "$efi")
tar --format=ustar --owner=0 --group=0 --numeric-owner --mtime=@0 --mode=0644 \
	-C "$(dirname "$efi")" -cf "$out" "$name" "$name.minisig"
