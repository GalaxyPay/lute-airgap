#!/usr/bin/env bash
# Draws the documentation site's animated demo from the real screens, into
# docs/public/demo:
#
#   stick/   every frame of the stick's signer signing the demo request
#            (signer/internal/app/docs_test.go), as SVG
#   phone/   the phone app's screens for the same request, drawn by
#            Robolectric with a fake backend, so without the dev build's
#            banner (android/.../DemoScreensTest.kt), as PNG
#   lute/    Lute's screens for the same request, from the Lute source in
#            $LUTE (default ../lute beside this repository), as PNG
#   qr.json  the QR codes of the request and of the signed file
#
# The request is the interop fixture, signer/internal/interop/testdata/
# request.unsigned.json, signed by the interop test keys: TestNet, and no
# real key anywhere. Run it after changing the stick's or the app's
# signing screens, and commit what it draws. Lute's screens need Lute's
# source and are left as they are when it is not found.
#
#   docs/demo/build.sh            everything
#   docs/demo/build.sh stick      the QR codes and the stick's frames only
#                                 (likewise phone, lute)
#
# docs/demo/export.sh then records the animation as videos. Needs Docker
# and Python 3.
set -euo pipefail
repo=$(cd "$(dirname "$0")/../.." && pwd)
out=$repo/docs/public/demo
work=$repo/docs/demo/.work
only=${1:-all}
want() { [ "$only" = all ] || [ "$only" = "$1" ]; }

mkdir -p "$out" "$work"
# The containers write as root into folders this user owns, so whatever
# they leave can still be moved and removed here.
gowork=$repo/signer/.demo
rm -rf "$gowork"
mkdir -p "$gowork"
trap 'rm -rf "$gowork"' EXIT

# The answers the phone's Go core gives for the demo request, and its QR
# codes: the phone's screens and the animation both need them.
"$repo/signer/go.sh" test ./mobile -run '^TestDocsDemo$' -count=1 -args -docs-demo=/src/.demo >/dev/null
for f in accounts.json review.json request.json signed.json; do
	cp "$gowork/$f" "$work/$f"
done
"$repo/js/test.sh" node --experimental-transform-types --no-warnings scripts/demo-qr.ts /repo/docs/demo/.work
cp "$work/qr.json" "$out/qr.json"

if want stick; then
	"$repo/signer/go.sh" test ./internal/app -run '^TestDocsSignFrames$' -count=1 \
		-args -docs-sign-frames=/src/.demo/frames.json >/dev/null
	rm -rf "$out/stick"
	python3 "$repo/docs/demo/stick.py" "$gowork/frames.json" "$out/stick"
	echo "Drew docs/public/demo/stick."
fi

if want phone; then
	rm -rf "$work/phone"
	mkdir -p "$work/phone"
	cp "$work"/{accounts,review,request,signed,qr}.json "$repo/signer/VERSION" "$work/phone/"
	DEMO_DIR=/repo/docs/demo/.work/phone "$repo/android/build.sh" demo-screens
	rm -rf "$out/phone"
	mkdir -p "$out/phone"
	cp "$work/phone"/*.png "$work/phone/phone.json" "$out/phone/"
	echo "Drew docs/public/demo/phone."
fi

if want lute; then
	lute=${LUTE:-$(dirname "$repo")/lute}
	if [ ! -f "$lute/package.json" ] || [ ! -d "$lute/node_modules" ]; then
		echo "Lute's source (with node_modules) not found at $lute; set LUTE. Kept docs/public/demo/lute." >&2
	else
		rm -rf "$work/lute"
		mkdir -p "$work/lute"
		# Lute's dev server and Chromium, in the demo image. Vite's caches
		# go to memory, so Lute's folder is left as it was.
		"$repo/docs/demo/image.sh"
		docker run --rm --init --ipc=host \
			-v "$repo:/repo" -v "$lute:/lute" \
			--mount type=tmpfs,destination=/lute/node_modules/.vite \
			--mount type=tmpfs,destination=/lute/node_modules/.vite-temp \
			-e LUTE_URL=http://127.0.0.1:3031 \
			lute-airgap-demo sh -c '
				set -e
				cd /lute && node node_modules/vite/bin/vite.js --host 127.0.0.1 --port 3031 --strictPort >/tmp/vite.log 2>&1 &
				cp /repo/docs/demo/lute.mjs /pw/lute.mjs
				for i in $(seq 60); do wget -q -O /dev/null http://127.0.0.1:3031/ 2>/dev/null && break; sleep 1; done
				node /pw/lute.mjs /repo/docs/demo/.work /repo/docs/demo/.work/lute
			'
		rm -rf "$out/lute"
		mkdir -p "$out/lute"
		cp "$work/lute"/*.png "$work/lute/lute.json" "$out/lute/"
		echo "Drew docs/public/demo/lute."
	fi
fi
