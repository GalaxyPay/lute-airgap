#!/usr/bin/env bash
# Builds the signer as one static binary: dist/lute-airgap-signer.
# Everything, including the Falcon C library, is compiled from source in the
# build container and linked statically against musl, so the binary needs
# nothing from the system it runs on.
#
# The release public keys are built in: an update must be signed by one of
# them. They come from release/*.pub, or from the files listed in
# $LUTE_AIRGAP_RELEASE_KEYS (the test image adds a test key this way).
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
version=${1:-$(cat "$here/VERSION")}

keyfiles=${LUTE_AIRGAP_RELEASE_KEYS:-$(ls "$(dirname "$here")"/release/*.pub 2>/dev/null || true)}
keys=""
for f in $keyfiles; do
	line=$(grep -v '^untrusted comment:' "$f" | tr -d '\r' | grep . | tail -n 1)
	keys=${keys:+$keys,}$line
done
if [ -z "$keys" ]; then
	echo "signer/build.sh: no release key found; this signer will refuse every update" >&2
fi

docker build -q -t lute-airgap-go "$here" >/dev/null
mkdir -p "$here/dist"
"$here/go.sh" build -trimpath -buildvcs=false \
	-tags falcon,netgo,osusergo \
	-ldflags "-s -w -buildid= -linkmode external -extldflags -static -X github.com/GalaxyPay/lute-airgap/signer/internal/app.Version=$version -X github.com/GalaxyPay/lute-airgap/signer/internal/release.embedded=$keys" \
	-o dist/lute-airgap-signer ./cmd/lute-airgap-signer

(cd "$here/dist" && sha256sum lute-airgap-signer | tee lute-airgap-signer.sha256)
