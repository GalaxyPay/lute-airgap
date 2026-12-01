#!/usr/bin/env bash
# Builds the Android app's Go core in the Android build container.
#
#   ./build.sh aar      signer/mobile as android/app/libs/signer.aar (arm64)
#   ./build.sh shell    a shell in the build container
#
# The release public keys are built in, as for the stick (signer/build.sh):
# from release/*.pub, or the files in $LUTE_AIRGAP_RELEASE_KEYS.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
repo=$(dirname "$here")
mode=${1:-aar}
version=${VERSION:-$(cat "$repo/signer/VERSION")}

keyfiles=${LUTE_AIRGAP_RELEASE_KEYS:-$(ls "$repo"/release/*.pub 2>/dev/null || true)}
keys=""
for f in $keyfiles; do
	line=$(grep -v '^untrusted comment:' "$f" | tr -d '\r' | grep . | tail -n 1)
	keys=${keys:+$keys,}$line
done
if [ -z "$keys" ]; then
	echo "android/build.sh: no release key found; this app will refuse every update" >&2
fi

export MSYS_NO_PATHCONV=1
host() { if command -v cygpath >/dev/null; then cygpath -m "$1"; else echo "$1"; fi; }

docker build -q -t lute-airgap-android "$(host "$here")" >/dev/null

# run [docker options] -- command...
run() {
	local opts=()
	while [ $# -gt 0 ] && [ "$1" != "--" ]; do
		opts+=("$1")
		shift
	done
	shift
	docker run --rm "${opts[@]}" \
		-v "$(host "$repo"):/repo" \
		-v lute-airgap-gomod:/go/pkg/mod \
		-v lute-airgap-android-gocache:/root/.cache/go-build \
		-v lute-airgap-gradle:/root/.gradle \
		-w /repo/signer \
		lute-airgap-android "$@"
}

case "$mode" in
aar)
	mkdir -p "$here/app/libs"
	# gomobile and gobind at the version signer/go.mod records as tools.
	run -- sh -c "
		set -e
		go install golang.org/x/mobile/cmd/gomobile golang.org/x/mobile/cmd/gobind
		gomobile bind -target=android/arm64 -androidapi 26 \
			-javapkg=app.lute.airgap \
			-tags falcon \
			-trimpath \
			-ldflags '-s -w -buildid= -X github.com/GalaxyPay/lute-airgap/signer/mobile.Version=$version -X github.com/GalaxyPay/lute-airgap/signer/internal/release.embedded=$keys' \
			-o /repo/android/app/libs/signer.aar \
			./mobile
	"
	echo "android/app/libs/signer.aar"
	;;
shell)
	run -it -- bash
	;;
*)
	echo "usage: $0 [aar|shell]" >&2
	exit 2
	;;
esac
