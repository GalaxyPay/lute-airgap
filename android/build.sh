#!/usr/bin/env bash
# Builds the Android app's parts in the Android build container.
#
#   ./build.sh app            the app, android/app/out/lute-airgap-<version>.apk
#   ./build.sh app-dev        a dev build for trying the UI: a separate app,
#                             app.lute.airgap.dev, that takes any passphrase
#                             and trusts the test release key.
#                             android/app/out/lute-airgap-dev-<version>.apk
#   VERSION=x.y.z ./build.sh dev-update
#                             a newer dev build as a signed update file:
#                             android/app/out/lute-airgap-android-update-x.y.z.tar
#   ./build.sh app-test       the app's UI tests, on the JVM with Robolectric
#   DEMO_DIR=/repo/... ./build.sh demo-screens
#                             the phone's screens for the docs' animated demo,
#                             into DEMO_DIR (a path in the container); run
#                             docs/demo/build.sh rather than this directly
#   ./build.sh release        the published app, unsigned and reproducible:
#                             android/app/out/lute-airgap-<version>-unsigned.apk
#   ./build.sh sign IN OUT    signs a release APK with the APK signing key, from
#                             $LUTE_AIRGAP_APK_KEY (base64 of the PKCS#12 file)
#                             and $LUTE_AIRGAP_APK_KEY_PASSWORD, and checks its
#                             certificate against release/lute-airgap-apk.sha256;
#                             in a container with no network and no access
#                             to the repository
#   ./build.sh verify-apk APK rebuilds a published APK from this source and
#                             checks it is the same app, signed with that key
#   ./build.sh apk-keygen OUT makes the APK signing key (PKCS#12) at OUT, outside
#                             the repository, and its release/lute-airgap-apk.sha256
#   ./build.sh aar            signer/mobile as android/app/libs/signer.aar (arm64)
#   ./build.sh gradle-verify  rewrites android/app/gradle/verification-metadata.xml,
#                             the SHA-256 of every plugin and library Gradle
#                             downloads, after a dependency changes; Gradle
#                             refuses any artifact whose hash is not listed
#   ./build.sh shell          a shell in the build container
#
# The release public keys are built in, as for the stick (signer/build.sh):
# from release/*.pub, or the files in $LUTE_AIRGAP_RELEASE_KEYS (not for
# a release, which takes release/*.pub only and never the test key). Dev
# builds trust only os/test/release-test.pub, whose secret half is in the
# repository, so their updates can be signed here.
set -euo pipefail
# Failures inside $(...) stop the script too.
shopt -s inherit_errexit
here=$(cd "$(dirname "$0")" && pwd)
repo=$(dirname "$here")
mode=${1:-aar}

keys_from() {
	local keys="" line f
	for f in "$@"; do
		line=$(grep -v '^untrusted comment:' "$f" | tr -d '\r' | grep . | tail -n 1)
		keys=${keys:+$keys,}$line
	done
	echo "$keys"
}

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
	# The caller's options come last, so they win over these defaults.
	docker run --rm \
		-v "$(host "$repo"):/repo" \
		-v lute-airgap-gomod:/go/pkg/mod \
		-v lute-airgap-android-gocache:/root/.cache/go-build \
		-v lute-airgap-gradle:/root/.gradle \
		-v lute-airgap-android-home:/root/.android \
		-w /repo/signer \
		"${opts[@]}" \
		lute-airgap-android "$@"
}

# aar VERSION KEYS [TAGS]: signer/mobile as android/app/libs/signer.aar,
# with extra Go build tags (dev) if given.
aar() {
	local version=$1 keys=$2 tags=falcon${3:+,$3}
	if [ -z "$keys" ]; then
		echo "android/build.sh: no release key found; this build will refuse every update" >&2
	fi
	mkdir -p "$here/app/libs"
	# gomobile and gobind at the version signer/go.mod records as tools.
	run -- sh -c "
		set -e
		go install golang.org/x/mobile/cmd/gomobile golang.org/x/mobile/cmd/gobind
		gomobile bind -target=android/arm64 -androidapi 26 \
			-javapkg=app.lute.airgap \
			-tags $tags \
			-trimpath \
			-ldflags '-s -w -buildid= -X github.com/GalaxyPay/lute-airgap/signer/mobile.version=$version -X github.com/GalaxyPay/lute-airgap/signer/internal/release.embedded=$keys' \
			-o /repo/android/app/libs/signer.aar \
			./mobile
	"
}

# appdev VERSION: the dev build at that version. It trusts only the test
# release key (os/test/release-test.pub), whose secret half is in the
# repository, so dev-update can sign its updates.
appdev() {
	local version=$1 code
	code=$(versioncode "$version")
	aar "$version" "$(keys_from "$repo/os/test/release-test.pub")" dev
	run -w /repo/android/app -- gradle --no-daemon -q assembleDebug \
		-PversionName="$version-dev" -PversionCode="$code" -Pdev=true
	mkdir -p "$here/app/out"
	cp "$here/app/build/outputs/apk/debug/app-debug.apk" "$here/app/out/lute-airgap-dev-$version.apk"
	echo "android/app/out/lute-airgap-dev-$version.apk"
}

# Where the build tools are in the image.
apksigner=/opt/android-sdk/build-tools/36.1.0/apksigner
aapt2=/opt/android-sdk/build-tools/36.1.0/aapt2

# release VERSION: the unsigned release APK, from a clean build, in
# android/app/out. The same source gives the same bytes.
release() {
	local version=$1 keyfiles keys test code
	code=$(versioncode "$version")
	# A release trusts exactly release/*.pub, as the stick's image build
	# requires (post-build.sh): no override, never the test key, whose
	# secret half is in the repository, and never no key at all, which
	# would make an app that can never be updated.
	if [ -n "${LUTE_AIRGAP_RELEASE_KEYS:-}" ]; then
		echo "build.sh: a release trusts release/*.pub only; unset LUTE_AIRGAP_RELEASE_KEYS" >&2
		exit 1
	fi
	keyfiles=$(ls "$repo"/release/*.pub 2>/dev/null || true)
	# shellcheck disable=SC2086
	keys=$(keys_from $keyfiles)
	test=$(keys_from "$repo/os/test/release-test.pub")
	if [ -z "$keys" ] || [ -z "$test" ]; then
		echo "build.sh: no release key in release/ (see README, Releasing)" >&2
		exit 1
	fi
	case ",$keys," in *",$test,"*)
		echo "build.sh: release/ holds the test key; refusing to build a release" >&2
		exit 1
		;;
	esac
	aar "$version" "$keys"
	run -w /repo/android/app -- gradle --no-daemon -q clean assembleRelease \
		-PversionName="$version" -PversionCode="$code"
	mkdir -p "$here/app/out"
	cp "$here/app/build/outputs/apk/release/app-release-unsigned.apk" "$here/app/out/lute-airgap-$version-unsigned.apk"
	echo "android/app/out/lute-airgap-$version-unsigned.apk"
}

# repopath FILE: FILE as a path inside the repository, for the container.
repopath() {
	local abs
	abs=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
	case "$abs" in
	"$repo"/*) echo "/repo/${abs#"$repo"/}" ;;
	*)
		echo "build.sh: $1 must be inside the repository" >&2
		exit 2
		;;
	esac
}

# versioncode 1.2.3 -> 10203: Android needs it to rise with every release.
versioncode() {
	local IFS=.
	# shellcheck disable=SC2086
	set -- $1
	# Minor and patch get two digits each; 0.100.0 would collide with 1.0.0.
	if [ "${2:-0}" -ge 100 ] || [ "${3:-0}" -ge 100 ]; then
		echo "build.sh: minor and patch must stay below 100 for the version code" >&2
		exit 1
	fi
	echo $((${1:-0} * 10000 + ${2:-0} * 100 + ${3:-0}))
}

case "$mode" in
app)
	version=${VERSION:-$(cat "$repo/signer/VERSION")}
	code=$(versioncode "$version")
	keyfiles=${LUTE_AIRGAP_RELEASE_KEYS:-$(ls "$repo"/release/*.pub 2>/dev/null || true)}
	# shellcheck disable=SC2086
	aar "$version" "$(keys_from $keyfiles)"
	run -w /repo/android/app -- gradle --no-daemon -q assembleDebug \
		-PversionName="$version" -PversionCode="$code"
	mkdir -p "$here/app/out"
	cp "$here/app/build/outputs/apk/debug/app-debug.apk" "$here/app/out/lute-airgap-$version.apk"
	echo "android/app/out/lute-airgap-$version.apk"
	;;
app-dev)
	appdev "${VERSION:-$(cat "$repo/signer/VERSION")}"
	;;
dev-update)
	# A newer dev build, signed with the test release key and packed as the
	# update file the dev app reads from a stick. VERSION must be higher
	# than the installed one's.
	version=${VERSION:?set VERSION, higher than the installed dev build}
	apk=$(appdev "$version" | tail -n 1)
	out=$here/app/out
	cp "$repo/$apk" "$out/lute-airgap-android-$version.apk"
	(cd "$repo" && signer/release-tool.sh sign -key-file os/test/release-test.key \
		-kind lute-airgap-android -version "$version" "android/app/out/lute-airgap-android-$version.apk")
	"$repo/os/pack-update.sh" "$out/lute-airgap-android-$version.apk" "$out/lute-airgap-android-update-$version.tar"
	echo "android/app/out/lute-airgap-android-update-$version.tar"
	;;
release)
	release "${VERSION:-$(cat "$repo/signer/VERSION")}"
	;;
sign)
	[ $# -eq 3 ] || { echo "usage: $0 sign IN.apk OUT.apk" >&2; exit 2; }
	: "${LUTE_AIRGAP_APK_KEY:?set LUTE_AIRGAP_APK_KEY to the base64 of the PKCS#12 key}"
	: "${LUTE_AIRGAP_APK_KEY_PASSWORD:?set LUTE_AIRGAP_APK_KEY_PASSWORD}"
	[ -f "$2" ] || { echo "build.sh: $2 is missing" >&2; exit 1; }
	indir=$(cd "$(dirname "$2")" && pwd)
	outdir=$(cd "$(dirname "$3")" && pwd)
	want=$(tr -d ' \r\n' <"$repo/release/lute-airgap-apk.sha256" 2>/dev/null || true)
	# The one container that holds the APK key gets no network and none of
	# the repository: only the script, the APK to read and the directory
	# to write the signed one in. Whatever is in the image (the JDK and
	# apksigner are not pinned by a hash here) can then neither send the
	# key anywhere nor change what the later release steps run.
	docker run --rm --network none \
		-v "$(host "$here/tools/sign-apk.sh"):/sign-apk.sh:ro" \
		-v "$(host "$indir"):/in:ro" \
		-v "$(host "$outdir"):/out" \
		-e LUTE_AIRGAP_APK_KEY -e LUTE_AIRGAP_APK_KEY_PASSWORD \
		lute-airgap-android sh /sign-apk.sh "/in/$(basename "$2")" "/out/$(basename "$3")" "$want"
	;;
verify-apk)
	[ $# -eq 2 ] || { echo "usage: $0 verify-apk PUBLISHED.apk" >&2; exit 2; }
	apk=$(repopath "$2")
	version=$(run -- sh /repo/android/tools/apk-version.sh "$apk" | tr -d '\r\n')
	[ -n "$version" ] || { echo "build.sh: could not read the version of $2" >&2; exit 1; }
	built=$(release "$version" | tail -n 1)
	want=$(tr -d ' \r\n' <"$repo/release/lute-airgap-apk.sha256")
	run -- sh /repo/android/tools/compare-apk.sh "$apk" "/repo/$built" "$want"
	;;
apk-keygen)
	[ $# -eq 2 ] || { echo "usage: $0 apk-keygen OUT.p12 (outside the repository)" >&2; exit 2; }
	[ ! -e "$2" ] || { echo "build.sh: $2 exists" >&2; exit 1; }
	dir=$(cd "$(dirname "$2")" && pwd)
	name=$(basename "$2")
	case "$dir/" in "$repo"/*) echo "build.sh: keep the key outside the repository" >&2; exit 2 ;; esac
	run -it -v "$(host "$dir"):/keydir" -- sh /repo/android/tools/apk-keygen.sh "/keydir/$name" /repo/release/lute-airgap-apk.sha256
	echo "wrote release/lute-airgap-apk.sha256: $(cat "$repo/release/lute-airgap-apk.sha256")"
	echo "Commit it, and set the release secrets (README, Releasing)."
	;;
app-test)
	# Rebuilt every time, so the tests compile against the current Go API.
	aar dev ""
	run -w /repo/android/app -- gradle --no-daemon -q testDebugUnitTest
	echo "app tests passed"
	;;
demo-screens)
	: "${DEMO_DIR:?set DEMO_DIR}"
	aar dev ""
	run -w /repo/android/app -e DEMO_DIR -- \
		gradle --no-daemon -q testDebugUnitTest --tests app.lute.airgap.DemoScreensTest --rerun
	;;
aar)
	keyfiles=${LUTE_AIRGAP_RELEASE_KEYS:-$(ls "$repo"/release/*.pub 2>/dev/null || true)}
	# shellcheck disable=SC2086
	aar "${VERSION:-$(cat "$repo/signer/VERSION")}" "$(keys_from $keyfiles)"
	echo "android/app/libs/signer.aar"
	;;
gradle-verify)
	# Every task a build runs, so every artifact any of them resolves is
	# listed, from an empty Gradle home: with a warm cache Gradle leaves out
	# metadata it already holds (BOMs, parent POMs), which a fresh machine
	# such as CI then downloads and refuses. Review the diff before
	# committing it: a hash that changed for a version that did not is a
	# substituted artifact.
	aar dev ""
	# Removed in the container, which wrote it, as root.
	run -w /repo/android/app -- sh -c 'rm -f gradle/verification-metadata.xml && home=$(mktemp -d) && gradle --no-daemon -q --gradle-user-home "$home" \
		--write-verification-metadata sha256 clean assembleDebug assembleRelease testDebugUnitTest'
	echo "android/app/gradle/verification-metadata.xml"
	;;
shell)
	run -it -- bash
	;;
*)
	echo "usage: $0 [app|app-dev|dev-update|release|sign|verify-apk|apk-keygen|app-test|demo-screens|aar|gradle-verify|shell]" >&2
	exit 2
	;;
esac
