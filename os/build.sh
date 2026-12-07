#!/usr/bin/env bash
# Builds the bootable image in Docker.
#
#   ./build.sh          release image  -> os/output/lute-airgap.img
#   ./build.sh test     test image, then boots it in QEMU and drives the signer
#   ./build.sh shell    a shell in the build container
#
# On Windows, run from Git Bash or WSL. The build lives in a Docker volume
# (lute-airgap-build), so later builds only redo what changed.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo=$(dirname "$here")
mode=${1:-release}

# The release keys built into the signer. A release image trusts only
# release/*.pub; the test image also trusts os/test/release-test.pub, whose
# secret half is in the repository, so the boot test can sign an update.
release_keys=$(ls "$repo"/release/*.pub 2>/dev/null || true)
case "$mode" in
release)
	if [ -z "$release_keys" ]; then
		echo "build.sh: no release key in release/. Create one first (see README, Releasing)." >&2
		exit 1
	fi
	echo ">> Building the signer"
	LUTE_AIRGAP_RELEASE_KEYS=$release_keys bash "$repo/signer/build.sh"
	;;
test)
	echo ">> Building the signer (also trusting the test key)"
	LUTE_AIRGAP_RELEASE_KEYS="$repo/os/test/release-test.pub $release_keys" bash "$repo/signer/build.sh"
	;;
esac

# Git Bash would otherwise rewrite the container-side paths; host paths are
# converted explicitly instead.
export MSYS_NO_PATHCONV=1
host() { if command -v cygpath >/dev/null; then cygpath -m "$1"; else echo "$1"; fi; }

docker build -t lute-airgap-build "$(host "$here")"
mkdir -p "$here/output"
# The container builds as uid 1000, which on a Linux host (a GitHub runner is
# uid 1001) need not own this directory.
chmod a+rwx "$here/output"

run=(docker run --rm
	-v "$(host "$repo"):/src:ro"
	-v "$(host "$here/output"):/out"
	-v lute-airgap-build:/build)
# The boot test uses KVM when it can open /dev/kvm. The device keeps its
# host group (kvm), so add that group: uid 1000 is not in it, and the ACL
# that lets the desktop user in does not reach the container.
[ -e /dev/kvm ] && run+=(--device /dev/kvm --group-add "$(stat -c %g /dev/kvm)")

case "$mode" in
release)
	"${run[@]}" lute-airgap-build bash /src/os/container-build.sh
	;;
test)
	"${run[@]}" -e LUTE_AIRGAP_TEST=1 lute-airgap-build bash /src/os/container-build.sh
	# An update for the boot test to install: this same system with a few
	# bytes added, so the installed file can be told from the old one,
	# signed as version 99.0.0 with the test key and packed as a release
	# packs it.
	update=$here/output/test-update
	rm -rf "$update" && mkdir -p "$update"
	cp "$here/output/lute-airgap-test.efi" "$update/lute-airgap-stick-update-99.0.0.efi"
	printf 'lute-airgap boot test update\n' >>"$update/lute-airgap-stick-update-99.0.0.efi"
	(cd "$repo" && bash signer/release-tool.sh sign -key-file os/test/release-test.key \
		-kind lute-airgap-stick-update -version 99.0.0 os/output/test-update/lute-airgap-stick-update-99.0.0.efi)
	bash "$here/pack-update.sh" "$update/lute-airgap-stick-update-99.0.0.efi" "$update/lute-airgap-stick-update-99.0.0.tar"
	"${run[@]}" lute-airgap-build python3 /src/os/test/boot_test.py /out/lute-airgap-test.img /out/test-update/lute-airgap-stick-update-99.0.0.tar
	;;
shell)
	"${run[@]}" -it lute-airgap-build bash
	;;
*)
	echo "usage: $0 [release|test|shell]" >&2
	exit 2
	;;
esac
